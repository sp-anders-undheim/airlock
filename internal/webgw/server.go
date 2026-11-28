// Package webgw is the web gateway: it serves the embedded web UI, handles browser login, proxies /api/* to the
// Core and bridges browser terminal WebSockets to the Core. It holds no session state: login tokens are stored by
// the Core.
package webgw

import (
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"airlock/internal/api"
	"airlock/internal/coreclient"
	"airlock/internal/logx"
	"airlock/internal/ws"
)

//go:embed static
var staticFS embed.FS

// CookieName is the login cookie.
const CookieName = "airlock_session"

// Server is the web gateway.
type Server struct {
	Core         *coreclient.Client
	Log          *slog.Logger
	SecureCookie bool
}

var pages = map[string]string{
	"/":          "home.html",
	"/workspace": "workspace.html",
	"/settings":  "settings.html",
	"/catalogue": "catalogue.html",
	"/help":      "help.html",
	"/admin":     "admin.html",
}

// Handler builds the routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFS, "static")
	files := http.FileServerFS(sub)
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(files)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { s.page(w, r, sub, "login.html") })
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	for path, f := range pages {
		pattern := "GET " + path
		if path == "/" {
			pattern = "GET /{$}"
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if _, err := r.Cookie(CookieName); err != nil {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			s.page(w, r, sub, f)
		})
	}
	mux.HandleFunc("/api/", s.proxy)
	mux.HandleFunc("GET /ws/attach/{n}", s.attach)
	return logx.Middleware(securityHeaders(mux))
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("X-Frame-Options", "DENY")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) page(w http.ResponseWriter, r *http.Request, sub fs.FS, name string) {
	b, err := fs.ReadFile(sub, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// BrowserName turns a User-Agent into a short browser name for takeover messages.
func BrowserName(ua string) string {
	switch {
	case strings.Contains(ua, "Edg/"):
		return "Edge"
	case strings.Contains(ua, "Firefox/"):
		return "Firefox"
	case strings.Contains(ua, "Chrome/"):
		return "Chrome"
	case strings.Contains(ua, "Safari/"):
		return "Safari"
	case ua == "":
		return "browser"
	}
	if len(ua) > 40 {
		ua = ua[:40]
	}
	return ua
}

func (s *Server) actor(r *http.Request) coreclient.Actor {
	a := coreclient.Actor{Channel: "web", IP: clientIP(r), Client: BrowserName(r.UserAgent())}
	if c, err := r.Cookie(CookieName); err == nil {
		a.WebToken = c.Value
	}
	return a
}

func (s *Server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: value, Path: "/", HttpOnly: true, Secure: s.SecureCookie,
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req api.AuthPasswordRequest
	isJSON := strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	if isJSON {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req)
	} else {
		_ = r.ParseForm()
		req.Username, req.Password = r.PostFormValue("username"), r.PostFormValue("password")
	}
	var res api.WebLoginResponse
	err := s.Core.Do(r.Context(), coreclient.Actor{Channel: "web", IP: clientIP(r), Client: BrowserName(r.UserAgent())},
		http.MethodPost, "/v1/web/login", req, &res)
	if err != nil {
		msg := "Wrong username or password."
		if coreclient.Status(err) == 0 || coreclient.Status(err) >= 500 {
			msg = "Airlock is not reachable right now. Try again in a moment."
		}
		if isJSON {
			writeJSON(w, http.StatusUnauthorized, api.Error{Error: msg, Code: "invalid_credentials"})
			return
		}
		http.Redirect(w, r, "/login?error="+url.QueryEscape(msg)+"&user="+url.QueryEscape(req.Username), http.StatusSeeOther)
		return
	}
	s.setCookie(w, res.Token, 12*3600)
	if isJSON {
		writeJSON(w, 200, res.Identity)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Airlock-CSRF") == "" && r.Header.Get("Origin") != "" && !ws.SameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	a := s.actor(r)
	if a.WebToken != "" {
		_ = s.Core.Do(r.Context(), a, http.MethodPost, "/v1/web/logout", map[string]bool{"all": r.URL.Query().Get("all") == "1"}, nil)
	}
	s.setCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// allowed lists the Core API prefixes the browser may reach through /api.
var allowed = []string{"me", "sessions", "notices/", "catalogue", "favourites/", "prefs", "keys", "web/reauth", "web/logout", "admin/"}

func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/")
	ok := false
	for _, p := range allowed {
		if rest == strings.TrimSuffix(p, "/") || strings.HasPrefix(rest, p) {
			ok = true
			break
		}
	}
	if !ok || strings.Contains(rest, "..") || strings.HasSuffix(rest, "/attach") {
		writeJSON(w, http.StatusNotFound, api.Error{Error: "not found", Code: "not_found"})
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Airlock-CSRF") != "1" {
		writeJSON(w, http.StatusForbidden, api.Error{Error: "missing CSRF header", Code: "csrf"})
		return
	}
	a := s.actor(r)
	if a.WebToken == "" {
		writeJSON(w, http.StatusUnauthorized, api.Error{Error: "not logged in", Code: "not_logged_in"})
		return
	}
	path := "/v1/" + rest
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Body != nil && r.Method != http.MethodGet {
		body = io.LimitReader(r.Body, 1<<20)
	}
	resp, err := s.Core.Raw(r.Context(), a, r.Method, path, body, nil)
	if err != nil {
		logx.L(r.Context()).Error("core unreachable", "error", err.Error())
		writeJSON(w, http.StatusBadGateway, api.Error{Error: "Airlock core is not reachable", Code: "core_unreachable"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		s.setCookie(w, "", -1)
	}
	for _, h := range []string{"Content-Type", "Cache-Control", logx.HeaderRequestID} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// attach bridges the browser's WebSocket to the Core's attach stream, frame by frame.
func (s *Server) attach(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		http.Error(w, "bad session", http.StatusBadRequest)
		return
	}
	a := s.actor(r)
	if a.WebToken == "" {
		http.Error(w, "not logged in", http.StatusUnauthorized)
		return
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	browser, err := ws.Upgrade(w, r, ws.SameOrigin)
	if err != nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	core, err := s.Core.Attach(ctx, a, n, cols, rows)
	if err != nil {
		b, _ := json.Marshal(api.Control{Type: "error", Text: err.Error()})
		_ = browser.WriteText(string(b))
		_ = browser.CloseWithCode(ws.CloseNormal, "attach failed")
		return
	}
	Bridge(browser, core)
}

// Bridge copies messages both ways until either side closes. It pings the browser to keep proxies happy.
func Bridge(a, b *ws.Conn) {
	var once sync.Once
	done := make(chan struct{})
	stop := func() { once.Do(func() { close(done); a.Close(); b.Close() }) }
	pipe := func(src, dst *ws.Conn) {
		defer stop()
		for {
			op, p, err := src.ReadMessage()
			if err != nil {
				return
			}
			if err := dst.WriteMessage(op, p); err != nil {
				return
			}
		}
	}
	go pipe(a, b)
	go pipe(b, a)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			_ = a.Ping()
		}
	}
}
