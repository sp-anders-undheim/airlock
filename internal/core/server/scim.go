package server

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"airlock/internal/api"
	"airlock/internal/core/app"
	"airlock/internal/core/scim"
)

// SCIM handlers (B7). Answers use application/scim+json and the SCIM error format (RFC 7644 §3.12).

// maxSCIMBody bounds a SCIM request body.
const maxSCIMBody = 1 << 20

// scim wraps a SCIM handler: the gateway must be authorised (shared secret) and the IdP's bearer token valid.
func (s *Server) scim(h func(http.ResponseWriter, *http.Request)) http.Handler {
	return s.gw(func(w http.ResponseWriter, r *http.Request) {
		if err := s.App.SCIMAuth(r.Context(), r.Header.Get(api.HeaderSCIMToken), r.Header.Get(api.HeaderClientIP), r.Header.Get(api.HeaderClient)); err != nil {
			writeSCIMErr(w, err)
			return
		}
		h(w, r)
	})
}

func writeSCIM(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", scim.ContentType)
	if m, ok := v.(map[string]any); ok && status == http.StatusCreated {
		if meta, ok := m["meta"].(map[string]any); ok {
			if loc, ok := meta["location"].(string); ok {
				w.Header().Set("Location", loc)
			}
		}
	}
	writeSCIMJSON(w, status, v)
}

// writeSCIMJSON is writeJSON with the SCIM media type (writeJSON would overwrite it with application/json).
func writeSCIMJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", scim.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeSCIMErr(w http.ResponseWriter, err error) {
	var se *scim.Error
	if !errors.As(err, &se) {
		e := app.AsError(err)
		if e.Status >= 500 {
			slog.Default().Error("scim internal error", "error", err.Error())
		}
		se = &scim.Error{Status: e.Status, Detail: e.Msg}
	}
	if se.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="airlock-scim"`)
	}
	w.Header().Set("Content-Type", scim.ContentType)
	writeSCIMJSON(w, se.Status, se.Body())
}

func (s *Server) scimOut(w http.ResponseWriter, status int) func(map[string]any, error) {
	return func(v map[string]any, err error) {
		if err != nil {
			writeSCIMErr(w, err)
			return
		}
		writeSCIM(w, status, v)
	}
}

func (s *Server) scimNoContent(w http.ResponseWriter, err error) {
	if err != nil {
		writeSCIMErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) scimBody(h func(*http.Request, []byte) (map[string]any, error), status int) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxSCIMBody+1))
		if err != nil {
			writeSCIMErr(w, scim.Errorf(http.StatusBadRequest, "invalidSyntax", "unreadable body"))
			return
		}
		if len(b) > maxSCIMBody {
			writeSCIMErr(w, scim.Errorf(http.StatusRequestEntityTooLarge, "", "the body is larger than %s bytes", strconv.Itoa(maxSCIMBody)))
			return
		}
		s.scimOut(w, status)(h(r, b))
	}
}

func (s *Server) adminProvisioning(w http.ResponseWriter, r *http.Request) {
	p, err := s.App.Provisioning(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) adminLDAPSync(w http.ResponseWriter, r *http.Request) {
	run, err := s.App.DirectorySyncNow(r.Context(), actorFrom(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}
