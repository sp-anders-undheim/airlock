// Package server exposes the Core's internal API to the gateways (JSON over HTTP, WebSocket for terminals),
// authenticated with a shared secret read from a file.
package server

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"airlock/internal/api"
	"airlock/internal/core/app"
	"airlock/internal/core/auth"
	"airlock/internal/core/scim"
	"airlock/internal/core/settings"
	"airlock/internal/logx"
	"airlock/internal/ws"
)

// Server is the Core API.
type Server struct {
	App    *app.App
	Secret string
	Log    *slog.Logger
}

type ctxActor struct{}

func actorFrom(r *http.Request) *app.Actor { return r.Context().Value(ctxActor{}).(*app.Actor) }

// Handler builds the routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.App.DB.PingContext(ctx); err != nil {
			http.Error(w, "db down", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok\n")
	})

	// gateway-level endpoints (shared secret, no acting user)
	mux.Handle("POST /v1/auth/password", s.gw(s.authPassword))
	mux.Handle("POST /v1/auth/publickey", s.gw(s.authPublicKey))
	mux.Handle("POST /v1/auth/result", s.gw(s.authResult))
	mux.Handle("POST /v1/web/login", s.gw(s.webLogin))
	mux.Handle("GET /v1/web/login-info", s.gw(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.App.LoginInfo()) }))
	// OIDC redirect flow (B3): the web gateway relays the browser; tokens and the client secret stay here.
	mux.Handle("POST /v1/oidc/start", s.gw(s.oidcStart))
	mux.Handle("POST /v1/oidc/callback", s.gw(s.oidcCallback))
	// limited request-access sessions (B4): only their own request and sign-out
	mux.Handle("GET /v1/access/me", s.requester(s.accessState))
	mux.Handle("POST /v1/access/me", s.requester(s.accessSubmit))
	mux.Handle("POST /v1/access/logout", s.requester(s.accessLogout))

	// user endpoints
	u := func(pattern string, h func(http.ResponseWriter, *http.Request)) { mux.Handle(pattern, s.user(h, "")) }
	u("GET /v1/me", s.me)
	u("GET /v1/sessions", s.listSessions)
	u("POST /v1/sessions", s.createSession)
	u("GET /v1/sessions/{n}", s.getSession)
	u("POST /v1/sessions/{n}/stop", s.sessionAction)
	u("POST /v1/sessions/{n}/restart", s.sessionAction)
	u("POST /v1/sessions/{n}/recreate", s.sessionAction)
	u("POST /v1/sessions/{n}/remove", s.sessionAction)
	u("DELETE /v1/sessions/{n}", s.sessionAction)
	u("POST /v1/sessions/{n}/rename", s.sessionAction)
	u("POST /v1/sessions/{n}/seen", s.sessionAction)
	u("GET /v1/sessions/{n}/attach", s.attach)
	u("POST /v1/notices/seen", s.noticesSeen)
	u("GET /v1/catalogue", s.catalogue)
	u("PUT /v1/favourites/{image}", s.favourite)
	u("DELETE /v1/favourites/{image}", s.favourite)
	u("GET /v1/prefs", s.getPrefs)
	u("PUT /v1/prefs", s.putPrefs)
	u("GET /v1/keys", s.listKeys)
	u("POST /v1/keys", s.addKey)
	u("DELETE /v1/keys/{id}", s.deleteKey)
	u("POST /v1/web/reauth", s.webReauth)
	u("POST /v1/web/logout", s.webLogout)

	// admin endpoints
	ad := func(pattern, perm string, h func(http.ResponseWriter, *http.Request)) {
		mux.Handle(pattern, s.user(h, perm))
	}
	ad("GET /v1/admin/info", "admin:", s.adminInfo)
	ad("GET /v1/admin/users", "admin:users", s.adminUsers)
	ad("POST /v1/admin/users", "admin:users", s.adminCreateUser)
	ad("GET /v1/admin/access-requests", "admin:users", s.adminAccessRequests)
	ad("GET /v1/admin/access-requests/counts", "admin:", s.adminAccessCounts)
	ad("POST /v1/admin/access-requests/{id}/approve", "admin:users", s.adminAccessDecide)
	ad("POST /v1/admin/access-requests/{id}/reject", "admin:users", s.adminAccessDecide)
	ad("GET /v1/admin/providers/check", "admin:", s.adminProviderCheck)
	ad("GET /v1/admin/provisioning", "admin:", s.adminProvisioning)
	ad("POST /v1/admin/provisioning/ldap-sync", "admin:users", s.adminLDAPSync)

	// SCIM 2.0 (relayed by the web gateway from /scim/v2; the IdP's bearer token is checked here)
	sc := func(pattern string, h func(http.ResponseWriter, *http.Request)) { mux.Handle(pattern, s.scim(h)) }
	sc("GET /v1/scim/ServiceProviderConfig", func(w http.ResponseWriter, r *http.Request) {
		writeSCIM(w, 200, scim.ServiceProviderConfig(s.App.SCIMBase()))
	})
	sc("GET /v1/scim/ResourceTypes", func(w http.ResponseWriter, r *http.Request) {
		rt := scim.ResourceTypes(s.App.SCIMBase())
		writeSCIM(w, 200, scim.ListResponse(rt, len(rt), 1))
	})
	sc("GET /v1/scim/Schemas", func(w http.ResponseWriter, r *http.Request) {
		sch := scim.Schemas()
		writeSCIM(w, 200, scim.ListResponse(sch, len(sch), 1))
	})
	sc("GET /v1/scim/Users", func(w http.ResponseWriter, r *http.Request) {
		s.scimOut(w, 200)(s.App.SCIMListUsers(r.Context(), r.URL.Query()))
	})
	sc("POST /v1/scim/Users", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) { return s.App.SCIMCreateUser(r.Context(), b) }, 201))
	sc("GET /v1/scim/Users/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.scimOut(w, 200)(s.App.SCIMGetUser(r.Context(), r.PathValue("id")))
	})
	sc("PUT /v1/scim/Users/{id}", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) {
		return s.App.SCIMReplaceUser(r.Context(), r.PathValue("id"), b)
	}, 200))
	sc("PATCH /v1/scim/Users/{id}", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) {
		return s.App.SCIMPatchUser(r.Context(), r.PathValue("id"), b)
	}, 200))
	sc("DELETE /v1/scim/Users/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.scimNoContent(w, s.App.SCIMDeleteUser(r.Context(), r.PathValue("id")))
	})
	sc("GET /v1/scim/Groups", func(w http.ResponseWriter, r *http.Request) {
		s.scimOut(w, 200)(s.App.SCIMListGroups(r.Context(), r.URL.Query()))
	})
	sc("POST /v1/scim/Groups", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) { return s.App.SCIMCreateGroup(r.Context(), b) }, 201))
	sc("GET /v1/scim/Groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.scimOut(w, 200)(s.App.SCIMGetGroup(r.Context(), r.PathValue("id"), r.URL.Query()))
	})
	sc("PUT /v1/scim/Groups/{id}", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) {
		return s.App.SCIMReplaceGroup(r.Context(), r.PathValue("id"), b)
	}, 200))
	sc("PATCH /v1/scim/Groups/{id}", s.scimBody(func(r *http.Request, b []byte) (map[string]any, error) {
		return s.App.SCIMPatchGroup(r.Context(), r.PathValue("id"), b)
	}, 200))
	sc("DELETE /v1/scim/Groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.scimNoContent(w, s.App.SCIMDeleteGroup(r.Context(), r.PathValue("id")))
	})
	ad("PATCH /v1/admin/users/{u}", "admin:users", s.adminUpdateUser)
	ad("DELETE /v1/admin/users/{u}", "admin:users", s.adminDeleteUser)
	ad("GET /v1/admin/roles", "admin:", s.adminRoles)
	ad("PUT /v1/admin/roles/{name}", "admin:users", s.adminSaveRole)
	ad("DELETE /v1/admin/roles/{name}", "admin:users", s.adminDeleteRole)
	ad("GET /v1/admin/settings", "admin:", s.adminSettings)
	ad("PUT /v1/admin/settings/{key}", "admin:", s.adminSetSetting)
	ad("DELETE /v1/admin/settings/{key}", "admin:", s.adminSetSetting)
	ad("GET /v1/admin/images", "admin:images", s.adminImages)
	ad("POST /v1/admin/images", "admin:images", s.adminSaveImage)
	ad("PUT /v1/admin/images/{name}", "admin:images", s.adminSaveImage)
	ad("DELETE /v1/admin/images/{name}", "admin:images", s.adminDeleteImage)
	ad("PUT /v1/admin/images/{name}/tags/{tag}", "admin:images", s.adminSaveTag)
	ad("DELETE /v1/admin/images/{name}/tags/{tag}", "admin:images", s.adminDeleteTag)
	ad("POST /v1/admin/images/check", "admin:images", s.adminCheckImages)
	// Stage C3/C4 (work item 07): detection, rules, discovered tags.
	ad("GET /v1/admin/images/{name}", "admin:images", s.adminImage)
	ad("POST /v1/admin/images/detect", "admin:images", s.adminDetect)
	ad("POST /v1/admin/images/{name}/check", "admin:images", s.adminCheckImage)
	ad("GET /v1/admin/images/{name}/rules", "admin:images", s.adminImageRules)
	ad("PUT /v1/admin/images/{name}/rules", "admin:images", s.adminSaveImageRules)
	ad("POST /v1/admin/images/{name}/rules/dry-run", "admin:images", s.adminDryRunRules)
	ad("POST /v1/admin/images/{name}/tags/{tag}/approve", "admin:images", s.adminTagAction)
	ad("POST /v1/admin/images/{name}/tags/{tag}/ignore", "admin:images", s.adminTagAction)
	ad("GET /v1/admin/discovered", "admin:images", s.adminInbox)
	ad("POST /v1/admin/discovered/bulk", "admin:images", s.adminBulkTags)
	ad("GET /v1/admin/catalogue/activity", "admin:images", s.adminCatalogueActivity)
	ad("GET /v1/admin/registries/{key}/rule-defaults", "admin:images", s.adminRuleDefaults)
	ad("PUT /v1/admin/registries/{key}/rule-defaults", "admin:images", s.adminSaveRuleDefaults)
	ad("GET /v1/admin/registries", "admin:images", s.adminRegistries)
	ad("POST /v1/admin/registries", "admin:images", s.adminSaveRegistry)
	ad("GET /v1/admin/registries/{key}", "admin:images", s.adminRegistry)
	ad("PUT /v1/admin/registries/{key}", "admin:images", s.adminSaveRegistry)
	ad("DELETE /v1/admin/registries/{key}", "admin:images", s.adminDeleteRegistry)
	ad("POST /v1/admin/registries/{key}/test", "admin:images", s.adminTestRegistry)
	ad("GET /v1/admin/registries/{key}/catalog", "admin:images", s.adminRegistryCatalog)
	ad("GET /v1/admin/stats", "admin:stats", s.adminStats)
	ad("GET /v1/admin/audit", "admin:stats", s.adminAudit)
	ad("POST /v1/admin/sessions/{u}/{n}/stop", "admin:users", s.adminStopSession)
	return logx.Middleware(s.logRequests(mux))
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		lvl := slog.LevelDebug
		if sw.status >= 500 && sw.status != http.StatusServiceUnavailable {
			lvl = slog.LevelError
		} else if sw.status == http.StatusServiceUnavailable || sw.status == statusClientClosed {
			lvl = slog.LevelWarn
		} else if r.Method != http.MethodGet && !strings.HasPrefix(r.URL.Path, "/v1/auth/") {
			lvl = slog.LevelInfo
		}
		logx.L(r.Context()).Log(r.Context(), lvl, "request", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"ms", time.Since(start).Milliseconds(), "user", r.Header.Get(api.HeaderUser), "channel", r.Header.Get(api.HeaderChannel))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int) { w.status = c; w.ResponseWriter.WriteHeader(c) }

// Hijack lets WebSocket upgrades pass through the logging wrapper.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.status = http.StatusSwitchingProtocols
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (s *Server) authorized(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(tok), []byte(s.Secret)) == 1
}

func (s *Server) gw(h func(http.ResponseWriter, *http.Request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeErr(w, &app.Error{Status: http.StatusUnauthorized, Code: "bad_secret", Msg: "unauthorized"})
			return
		}
		h(w, r)
	})
}

func (s *Server) user(h func(http.ResponseWriter, *http.Request), perm string) http.Handler {
	return s.gw(func(w http.ResponseWriter, r *http.Request) {
		var act *app.Actor
		var err error
		if tok := r.Header.Get(api.HeaderWebToken); tok != "" {
			act, err = s.App.ResolveWebToken(r.Context(), tok)
		} else if u := r.Header.Get(api.HeaderUser); u != "" {
			act, err = s.App.ResolveUser(r.Context(), u)
		} else {
			err = &app.Error{Status: http.StatusUnauthorized, Code: "no_actor", Msg: "no acting user"}
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		act.Channel = r.Header.Get(api.HeaderChannel)
		act.IP = r.Header.Get(api.HeaderClientIP)
		act.Client = r.Header.Get(api.HeaderClient)
		if act.WebToken != "" {
			act.Channel = "web"
		}
		if perm != "" && !hasPerm(act.ID, perm) {
			writeErr(w, &app.Error{Status: http.StatusForbidden, Code: "forbidden", Msg: "you don't have permission for this"})
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxActor{}, act)))
	})
}

type ctxRequester struct{}

// requester authenticates a limited request-access session (never a user).
func (s *Server) requester(h func(http.ResponseWriter, *http.Request, *app.RequestActor)) http.Handler {
	return s.gw(func(w http.ResponseWriter, r *http.Request) {
		ra, err := s.App.ResolveRequestToken(r.Context(), r.Header.Get(api.HeaderRequestToken))
		if err != nil {
			writeErr(w, err)
			return
		}
		ra.IP, ra.Client = r.Header.Get(api.HeaderClientIP), r.Header.Get(api.HeaderClient)
		h(w, r, ra)
	})
}

// hasPerm checks a permission; a trailing ":" means "any permission with this prefix".
func hasPerm(id *api.Identity, perm string) bool {
	if strings.HasSuffix(perm, ":") {
		for _, p := range id.Permissions {
			if strings.HasPrefix(p, perm) {
				return true
			}
		}
		return false
	}
	return id.Has(perm)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// statusClientClosed is nginx's "client closed request": the caller went away before the answer.
const statusClientClosed = 499

func writeErr(w http.ResponseWriter, err error) {
	e := app.AsError(err)
	switch {
	case errors.Is(err, context.Canceled):
		e = &app.Error{Status: statusClientClosed, Code: "client_closed", Msg: "request cancelled"}
		slog.Default().Warn("request cancelled by the client")
	case e.Code == "provider_unavailable":
		slog.Default().Warn("auth provider unavailable", "error", err.Error())
	case e.Status >= 500:
		slog.Default().Error("internal error", "error", err.Error())
	}
	writeJSON(w, e.Status, api.Error{Error: e.Msg, Code: e.Code, Details: e.Details})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return &app.Error{Status: http.StatusBadRequest, Code: "bad_json", Msg: "bad request body"}
	}
	return nil
}

func num(r *http.Request) (int, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		return 0, &app.Error{Status: http.StatusBadRequest, Code: "bad_number", Msg: "bad session number"}
	}
	return n, nil
}

// --- auth

func (s *Server) authPassword(w http.ResponseWriter, r *http.Request) {
	var req api.AuthPasswordRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	id, err := s.App.AuthPassword(r.Context(), req.Username, req.Password, r.Header.Get(api.HeaderChannel), r.Header.Get(api.HeaderClientIP))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, id)
}

func (s *Server) authPublicKey(w http.ResponseWriter, r *http.Request) {
	var req api.AuthKeyRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	id, err := s.App.AuthPublicKey(r.Context(), req.Username, req.Key)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, id)
}

func (s *Server) authResult(w http.ResponseWriter, r *http.Request) {
	var ev api.LoginEvent
	if err := readJSON(r, &ev); err != nil {
		writeErr(w, err)
		return
	}
	s.App.LoginResult(r.Context(), ev, r.Header.Get(api.HeaderChannel), r.Header.Get(api.HeaderClientIP), r.Header.Get(api.HeaderClient))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) webLogin(w http.ResponseWriter, r *http.Request) {
	var req api.AuthPasswordRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	res, err := s.App.WebLogin(r.Context(), strings.TrimSpace(req.Username), req.Password, r.Header.Get(api.HeaderClientIP), r.Header.Get(api.HeaderClient))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) {
	var in app.OIDCStartRequest
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	var act *app.Actor
	if tok := r.Header.Get(api.HeaderWebToken); tok != "" {
		a, err := s.App.ResolveWebToken(r.Context(), tok)
		if err != nil {
			writeErr(w, err)
			return
		}
		act = a
	}
	u, err := s.App.OIDCStart(r.Context(), in, act)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"authorize_url": u})
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	var cb auth.Callback
	if err := readJSON(r, &cb); err != nil {
		writeErr(w, err)
		return
	}
	res, err := s.App.OIDCCallback(r.Context(), cb, r.Header.Get(api.HeaderClientIP), r.Header.Get(api.HeaderClient))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) accessState(w http.ResponseWriter, r *http.Request, ra *app.RequestActor) {
	st, err := s.App.AccessState(r.Context(), ra)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) accessSubmit(w http.ResponseWriter, r *http.Request, ra *app.RequestActor) {
	var in api.AccessRequestInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	st, err := s.App.SubmitAccessRequest(r.Context(), ra, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) accessLogout(w http.ResponseWriter, r *http.Request, ra *app.RequestActor) {
	if err := s.App.EndRequestSession(r.Context(), ra); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) webReauth(w http.ResponseWriter, r *http.Request) {
	var req api.AuthPasswordRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	act := actorFrom(r)
	if act.WebToken == "" {
		writeErr(w, &app.Error{Status: 400, Code: "not_web", Msg: "only for web sessions"})
		return
	}
	if err := s.App.WebReauth(r.Context(), act, req.Password); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) webLogout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		All bool `json:"all"`
	}
	_ = readJSON(r, &req)
	logoutURL, err := s.App.WebLogout(r.Context(), actorFrom(r), req.All)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logout_url": logoutURL})
}

// --- user

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	o, err := s.App.Overview(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, o)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.ListSessions(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req api.CreateSessionRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	sess, err := s.App.CreateSession(r.Context(), actorFrom(r), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	n, err := num(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	sess, err := s.App.GetSession(r.Context(), actorFrom(r), n)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, sess)
}

func (s *Server) sessionAction(w http.ResponseWriter, r *http.Request) {
	n, err := num(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	act := actorFrom(r)
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if r.Method == http.MethodDelete {
		action = "remove"
	}
	switch action {
	case "stop":
		err = s.App.StopSession(r.Context(), act, n)
	case "remove":
		err = s.App.RemoveSession(r.Context(), act, n)
	case "seen":
		err = s.App.NoticeSeen(r.Context(), act, n)
	case "rename":
		var req api.RenameRequest
		if err = readJSON(r, &req); err == nil {
			err = s.App.RenameSession(r.Context(), act, n, req.Name)
		}
	case "restart", "recreate":
		var req api.ActionRequest
		if err = readJSON(r, &req); err == nil {
			var sess *api.Session
			sess, err = s.App.Relaunch(r.Context(), act, n, req.UseNewer, req.Tag, action == "restart")
			if err == nil {
				writeJSON(w, 200, sess)
				return
			}
		}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) attach(w http.ResponseWriter, r *http.Request) {
	n, err := num(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	act := actorFrom(r)
	row, err := s.App.PrepareAttach(r.Context(), act, n)
	if err != nil {
		writeErr(w, err)
		return
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	conn, err := ws.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.App.RunAttach(context.WithoutCancel(r.Context()), act, row, cols, rows, conn)
}

func (s *Server) noticesSeen(w http.ResponseWriter, r *http.Request) {
	if err := s.App.NoticeSeen(r.Context(), actorFrom(r), 0); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) catalogue(w http.ResponseWriter, r *http.Request) {
	c, err := s.App.Catalogue(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	if c == nil {
		c = []api.CatalogueImage{}
	}
	writeJSON(w, 200, c)
}

func (s *Server) favourite(w http.ResponseWriter, r *http.Request) {
	if err := s.App.SetFavourite(r.Context(), actorFrom(r), r.PathValue("image"), r.Method == http.MethodPut); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getPrefs(w http.ResponseWriter, r *http.Request) {
	p, err := s.App.Prefs(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) putPrefs(w http.ResponseWriter, r *http.Request) {
	var in api.Prefs
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.App.UpdatePrefs(r.Context(), actorFrom(r), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	k, err := s.App.ListKeys(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, k)
}

func (s *Server) addKey(w http.ResponseWriter, r *http.Request) {
	var req api.AddKeyRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	k, err := s.App.AddKey(r.Context(), actorFrom(r), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, k)
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, &app.Error{Status: 400, Code: "bad_id", Msg: "bad key id"})
		return
	}
	if err := s.App.DeleteKey(r.Context(), actorFrom(r), id); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- admin

func (s *Server) adminInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.App.Config()
	info := map[string]any{"permissions": app.AllPermissions, "runtime": s.App.RT.Name(), "pool": s.App.Pool,
		"storage": s.App.Storage.Name(), "hard_quota": s.App.Storage.HardQuota(), "version": app.Version,
		"settings": settings.Defs(), "quota_fields": settings.QuotaFields}
	if cfg != nil {
		var prefixes []string
		for _, r := range cfg.Registry.Registries {
			if r.AllowCustomOn() {
				prefixes = append(prefixes, r.Endpoint.RefPrefix())
			}
		}
		info["registry_prefixes"] = prefixes
	}
	info["registry_ui_managed"] = s.App.RegistryUI
	providers, err := s.App.Providers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	info["providers"] = providers
	writeJSON(w, 200, info)
}

func (s *Server) adminAccessRequests(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminAccessRequests(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminAccessCounts(w http.ResponseWriter, r *http.Request) {
	c, err := s.App.AdminAccessCounts(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, c)
}

func (s *Server) adminAccessDecide(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, &app.Error{Status: 400, Code: "bad_id", Msg: "bad request id"})
		return
	}
	var in struct {
		Roles []string `json:"roles"`
		Note  string   `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/approve") {
		err = s.App.AdminApproveRequest(r.Context(), actorFrom(r), id, in.Roles)
	} else {
		err = s.App.AdminRejectRequest(r.Context(), actorFrom(r), id, in.Note)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminProviderCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	writeJSON(w, 200, s.App.ProviderCheck(ctx))
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminListUsers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	var in app.AdminUserInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.App.AdminCreateUser(r.Context(), actorFrom(r), in); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	var in app.AdminUserInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.App.AdminUpdateUser(r.Context(), actorFrom(r), r.PathValue("u"), in); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	if err := s.App.AdminDeleteUser(r.Context(), actorFrom(r), r.PathValue("u")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminRoles(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminListRoles(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminSaveRole(w http.ResponseWriter, r *http.Request) {
	var in app.AdminRole
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	in.Name = r.PathValue("name")
	if err := s.App.AdminSaveRole(r.Context(), actorFrom(r), in); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminDeleteRole(w http.ResponseWriter, r *http.Request) {
	if err := s.App.AdminDeleteRole(r.Context(), actorFrom(r), r.PathValue("name")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminSettings(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

// settingPerm maps a setting key to the permission needed to change it.
func settingPerm(key string) string {
	switch {
	case strings.HasPrefix(key, "quota."):
		return "admin:quotas"
	case strings.HasPrefix(key, "keys."), strings.HasPrefix(key, "auth."), strings.HasPrefix(key, "scim."):
		return "admin:users"
	}
	return "admin:settings"
}

func (s *Server) adminSetSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	act := actorFrom(r)
	if !act.ID.Has(settingPerm(key)) {
		writeErr(w, &app.Error{Status: 403, Code: "forbidden", Msg: "you don't have permission for this setting"})
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = s.App.AdminClearSetting(r.Context(), act, key)
	} else {
		var body struct {
			Value json.RawMessage `json:"value"`
		}
		if err = readJSON(r, &body); err == nil {
			err = s.App.AdminSetSetting(r.Context(), act, key, body.Value)
		}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminImages(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminListImages(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminSaveImage(w http.ResponseWriter, r *http.Request) {
	var in app.AdminImage
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	create := r.Method == http.MethodPost
	if !create {
		in.Name = r.PathValue("name")
	}
	im, err := s.App.AdminSaveImage(r.Context(), actorFrom(r), in, create)
	if err != nil {
		writeErr(w, err)
		return
	}
	st := http.StatusOK
	if create {
		st = http.StatusCreated
	}
	writeJSON(w, st, im)
}

func (s *Server) adminRegistries(w http.ResponseWriter, r *http.Request) {
	l, err := s.App.AdminListRegistries(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminRegistry(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminGetRegistry(r.Context(), r.PathValue("key"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminSaveRegistry(w http.ResponseWriter, r *http.Request) {
	var in app.RegistryInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	create := r.Method == http.MethodPost
	if !create {
		in.Key = r.PathValue("key")
	}
	v, err := s.App.AdminSaveRegistry(r.Context(), actorFrom(r), in, create)
	if err != nil {
		writeErr(w, err)
		return
	}
	st := http.StatusOK
	if create {
		st = http.StatusCreated
	}
	writeJSON(w, st, v)
}

func (s *Server) adminDeleteRegistry(w http.ResponseWriter, r *http.Request) {
	if err := s.App.AdminDeleteRegistry(r.Context(), actorFrom(r), r.PathValue("key")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminTestRegistry(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminTestRegistry(r.Context(), actorFrom(r), r.PathValue("key"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminRegistryCatalog(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminRegistryCatalog(r.Context(), r.PathValue("key"), r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminDeleteImage(w http.ResponseWriter, r *http.Request) {
	if err := s.App.AdminDeleteImage(r.Context(), actorFrom(r), r.PathValue("name")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminSaveTag(w http.ResponseWriter, r *http.Request) {
	var in app.AdminTag
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	in.Tag = r.PathValue("tag")
	if err := s.App.AdminSaveTag(r.Context(), actorFrom(r), r.PathValue("name"), in); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminDeleteTag(w http.ResponseWriter, r *http.Request) {
	if err := s.App.AdminDeleteTag(r.Context(), actorFrom(r), r.PathValue("name"), r.PathValue("tag")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminCheckImages runs discovery, the digest check and the EOL cleanup for all images: in the background, or
// synchronously with ?wait=1 (returns the discovery results).
func (s *Server) adminCheckImages(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("wait") == "1" {
		writeJSON(w, 200, s.App.CheckImagesNow(r.Context()))
		return
	}
	go s.App.CheckImagesNow(context.WithoutCancel(r.Context()))
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) adminImage(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminGetImage(r.Context(), r.PathValue("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminDetect(w http.ResponseWriter, r *http.Request) {
	var in app.DetectRequest
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	v, err := s.App.AdminDetect(r.Context(), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminCheckImage(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminCheckImage(r.Context(), actorFrom(r), r.PathValue("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminImageRules(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminImageRules(r.Context(), r.PathValue("name"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminSaveImageRules(w http.ResponseWriter, r *http.Request) {
	var in app.RulesInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	v, err := s.App.AdminSaveImageRules(r.Context(), actorFrom(r), r.PathValue("name"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminDryRunRules(w http.ResponseWriter, r *http.Request) {
	var in app.RulesInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	v, err := s.App.AdminDryRunRules(r.Context(), r.PathValue("name"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminTagAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tracked bool `json:"tracked"`
	}
	if r.ContentLength > 0 {
		if err := readJSON(r, &in); err != nil {
			writeErr(w, err)
			return
		}
	}
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if err := s.App.AdminTagAction(r.Context(), actorFrom(r), r.PathValue("name"), r.PathValue("tag"), action, in.Tracked); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminInbox(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminInbox(r.Context(), r.URL.Query().Get("registry"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminBulkTags(w http.ResponseWriter, r *http.Request) {
	var in app.BulkTagRequest
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	v, err := s.App.AdminBulkTags(r.Context(), actorFrom(r), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminCatalogueActivity(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	v, err := s.App.AdminCatalogueActivity(r.Context(), days)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminRuleDefaults(w http.ResponseWriter, r *http.Request) {
	v, err := s.App.AdminRuleDefaults(r.Context(), r.PathValue("key"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminSaveRuleDefaults(w http.ResponseWriter, r *http.Request) {
	var in app.RulesInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	v, err := s.App.AdminSaveRuleDefaults(r.Context(), actorFrom(r), r.PathValue("key"), in.Rules)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) adminStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.App.AdminStats(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	l, err := s.App.AdminAudit(r.Context(), limit, r.URL.Query().Get("type"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) adminStopSession(w http.ResponseWriter, r *http.Request) {
	n, err := num(r)
	if err == nil {
		err = s.App.AdminStopSession(r.Context(), actorFrom(r), r.PathValue("u"), n)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
