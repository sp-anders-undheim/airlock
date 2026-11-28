package webgw

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/url"

	"airlock/internal/coreclient"
	"airlock/internal/localpath"
	"airlock/internal/logx"
)

// OIDC redirect endpoints (B3). The gateway only relays: it binds the flow to the browser with a cookie, sends
// the browser to the IdP and hands state + code back to the Core. The Core holds the client secret, the PKCE
// verifier and every token (Arch §1).

// OIDCCookie binds a pending OIDC flow to this browser (SameSite=Lax: the callback is a cross-site navigation).
const OIDCCookie = "airlock_oidc"

func (s *Server) loginInfo(w http.ResponseWriter, r *http.Request) {
	var info map[string]any
	if err := s.Core.Do(r.Context(), coreclient.Actor{Channel: "web", IP: clientIP(r)}, http.MethodGet, "/v1/web/login-info", nil, &info); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Airlock is not reachable right now."})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, info)
}

func (s *Server) setOIDCCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: OIDCCookie, Value: value, Path: "/login/oidc", HttpOnly: true, Secure: s.SecureCookie,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}

func loginRedirect(w http.ResponseWriter, r *http.Request, msg string, warn bool) {
	q := url.Values{"error": {msg}, "src": {"sso"}}
	if warn {
		q.Set("level", "warn")
	}
	http.Redirect(w, r, "/login?"+q.Encode(), http.StatusSeeOther)
}

// oidcStart: GET /login/oidc/start?purpose=login|stepup&return=/settings#sshkeys-new
func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) {
	purpose := r.URL.Query().Get("purpose")
	if purpose == "" {
		purpose = "login"
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	binding := base64.RawURLEncoding.EncodeToString(b)
	a := coreclient.Actor{Channel: "web", IP: clientIP(r), Client: BrowserName(r.UserAgent())}
	if purpose == "stepup" {
		a.WebToken = s.actor(r).WebToken
	}
	var out struct {
		AuthorizeURL string `json:"authorize_url"`
	}
	err := s.Core.Do(r.Context(), a, http.MethodPost, "/v1/oidc/start",
		map[string]string{"purpose": purpose, "return_to": r.URL.Query().Get("return"), "binding": binding}, &out)
	if err != nil {
		msg, warn := loginMessage(err)
		if purpose == "stepup" && coreclient.Code(err) == "stepup_not_allowed" {
			msg = err.Error() // "Sign in first."
		}
		if coreclient.Code(err) == "" || coreclient.Status(err) >= 500 && coreclient.Code(err) != "provider_unavailable" {
			logx.L(r.Context()).Error("oidc start", "error", err.Error())
		}
		if purpose == "stepup" {
			s.oidcDone(w, "stepup", false, msg, r.URL.Query().Get("return"))
			return
		}
		loginRedirect(w, r, msg, warn)
		return
	}
	s.setOIDCCookie(w, binding, 600)
	http.Redirect(w, r, out.AuthorizeURL, http.StatusFound)
}

// oidcCallback: GET /login/oidc/callback?code=…&state=… (or ?error=…)
func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	binding := ""
	if c, err := r.Cookie(OIDCCookie); err == nil {
		binding = c.Value
	}
	s.setOIDCCookie(w, "", -1)
	var res struct {
		Kind     string `json:"kind"`
		Token    string `json:"token"`
		ReturnTo string `json:"return_to"`
	}
	a := coreclient.Actor{Channel: "web", IP: clientIP(r), Client: BrowserName(r.UserAgent())}
	err := s.Core.Do(r.Context(), a, http.MethodPost, "/v1/oidc/callback",
		map[string]string{"state": q.Get("state"), "code": q.Get("code"), "error": q.Get("error"), "binding": binding}, &res)
	if err != nil {
		msg, warn := loginMessage(err)
		if coreclient.Code(err) == "oidc_failed" {
			msg, warn = err.Error(), false
		}
		var ae *coreclient.APIError
		purpose, ret := "login", ""
		if errors.As(err, &ae) {
			purpose, _ = ae.Body.Details["purpose"].(string)
			ret, _ = ae.Body.Details["return_to"].(string)
		}
		if purpose == "stepup" {
			s.oidcDone(w, "stepup", false, msg, ret)
			return
		}
		loginRedirect(w, r, msg, warn)
		return
	}
	switch res.Kind {
	case "session":
		s.setNamedCookie(w, RequestCookie, "", -1)
		s.setCookie(w, res.Token, 12*3600)
		s.oidcDone(w, "login", true, "", "/")
	case "request":
		s.setCookie(w, "", -1)
		s.setNamedCookie(w, RequestCookie, res.Token, 1800)
		s.oidcDone(w, "login", true, "", "/request")
	default: // stepup
		s.oidcDone(w, "stepup", true, "", res.ReturnTo)
	}
}

var doneTmpl = template.Must(template.New("done").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Airlock</title>
<link rel="stylesheet" href="/static/css/airlock.css">
<meta http-equiv="refresh" content="3;url={{.Next}}">
</head>
<body data-mode="{{.Mode}}" data-ok="{{.OK}}" data-next="{{.Next}}" data-msg="{{.Msg}}">
<div class="login"><div class="acard"><div class="sub">{{.Text}}</div></div></div>
<script src="/static/js/oidc-done.js"></script>
</body></html>`))

// oidcDone answers the callback with a same-origin page that continues the navigation. A redirect would not do:
// the callback arrives cross-site, and the SameSite=Strict session cookie is only sent on a same-site navigation.
// For a step-up in a popup the page tells the opener and closes itself.
func (s *Server) oidcDone(w http.ResponseWriter, mode string, ok bool, msg, next string) {
	def := "/"
	if mode == "stepup" {
		def = "/settings#sshkeys"
	}
	// The return path comes from the browser (and back through the Core): never let it leave this origin.
	next = localpath.Or(next, def)
	text := msg
	if ok {
		text = "Signing you in…"
	}
	renderDone(w, mode, ok, msg, text, next)
}

func renderDone(w http.ResponseWriter, mode string, ok bool, msg, text, next string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = doneTmpl.Execute(w, map[string]any{"Mode": mode, "OK": ok, "Msg": msg, "Text": text, "Next": next})
}
