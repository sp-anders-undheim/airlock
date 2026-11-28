package auth

import (
	"context"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"airlock/internal/core/config"
)

// OIDC is the OpenID Connect provider for the web (stage B3): authorization code flow with PKCE, state and nonce,
// discovery, a JWKS cache refreshed on unknown key IDs, and ID token verification. Standard library only. The
// client secret and every token stay in the Core; the web gateway only relays the browser's code and state.
type OIDC struct {
	cfg  *config.OIDCConfig
	http *http.Client
	Log  *slog.Logger
	now  func() time.Time

	mu         sync.Mutex
	disc       *oidcDiscovery
	discAt     time.Time
	keys       map[string]crypto.PublicKey
	keysAt     time.Time
	keysTried  time.Time
	discMaxAge time.Duration
}

var _ External = (*OIDC)(nil)

type oidcDiscovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	JWKSURI               string   `json:"jwks_uri"`
	EndSessionEndpoint    string   `json:"end_session_endpoint"`
	Algs                  []string `json:"id_token_signing_alg_values_supported"`
}

// jwksMinRefresh rate-limits JWKS refreshes triggered by unknown key IDs.
const jwksMinRefresh = 10 * time.Second

// NewOIDC builds the provider. Discovery happens lazily, so the Core starts even when the IdP is down.
func NewOIDC(cfg *config.OIDCConfig, log *slog.Logger) (*OIDC, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("auth.oidc.ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("auth.oidc.ca_file: no PEM certificates in %s", cfg.CAFile)
		}
		tc.RootCAs = pool
	}
	if _, err := os.Stat(cfg.ClientSecretFile); err != nil {
		return nil, fmt.Errorf("auth.oidc.client_secret_file: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tc
	client := &http.Client{Timeout: cfg.TimeoutDur, Transport: tr,
		// Never follow redirects with the client secret attached.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &OIDC{cfg: cfg, http: client, Log: log, now: time.Now, discMaxAge: time.Hour}, nil
}

func (o *OIDC) Name() string        { return ProviderOIDC }
func (o *OIDC) DisplayName() string { return o.cfg.DisplayName }
func (o *OIDC) Capabilities() Capabilities {
	return Capabilities{WebRedirect: true, PublicKey: true}
}

// Config returns the provider's configuration (only file paths, no secrets).
func (o *OIDC) Config() *config.OIDCConfig { return o.cfg }

func (o *OIDC) unavailable(reason string, err error) error {
	o.Log.Warn("oidc unavailable", "reason", reason, "error", fmt.Sprint(err))
	return fail(ErrUnavailable, ProviderOIDC, reason)
}

func (o *OIDC) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return body, nil
}

// discovery returns the (cached) discovery document.
func (o *OIDC) discovery(ctx context.Context) (*oidcDiscovery, error) {
	o.mu.Lock()
	d, at := o.disc, o.discAt
	o.mu.Unlock()
	if d != nil && o.now().Sub(at) < o.discMaxAge {
		return d, nil
	}
	body, err := o.get(ctx, o.cfg.DiscoveryURL)
	if err != nil {
		if d != nil {
			return d, nil // keep the old document while the IdP is briefly unreachable
		}
		return nil, o.unavailable("discovery", err)
	}
	var nd oidcDiscovery
	if err := json.Unmarshal(body, &nd); err != nil {
		return nil, o.unavailable("discovery", err)
	}
	if strings.TrimRight(nd.Issuer, "/") != o.cfg.Issuer {
		return nil, o.unavailable("discovery_issuer_mismatch", fmt.Errorf("discovery issuer %q != configured %q", nd.Issuer, o.cfg.Issuer))
	}
	if nd.AuthorizationEndpoint == "" || nd.TokenEndpoint == "" || nd.JWKSURI == "" {
		return nil, o.unavailable("discovery", errors.New("discovery document lacks endpoints"))
	}
	o.mu.Lock()
	o.disc, o.discAt = &nd, o.now()
	o.mu.Unlock()
	return &nd, nil
}

// key returns the signing key for kid, refreshing the JWKS once (rate-limited) when the key is unknown.
func (o *OIDC) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	find := func() crypto.PublicKey {
		o.mu.Lock()
		defer o.mu.Unlock()
		if k, ok := o.keys[kid]; ok {
			return k
		}
		if kid == "" && len(o.keys) == 1 {
			for _, k := range o.keys {
				return k
			}
		}
		return nil
	}
	if k := find(); k != nil {
		return k, nil
	}
	o.mu.Lock()
	tooSoon := o.keys != nil && o.now().Sub(o.keysTried) < jwksMinRefresh
	if !tooSoon {
		o.keysTried = o.now()
	}
	o.mu.Unlock()
	if tooSoon {
		return nil, fmt.Errorf("unknown key %q", kid)
	}
	d, err := o.discovery(ctx)
	if err != nil {
		return nil, err
	}
	body, err := o.get(ctx, d.JWKSURI)
	if err != nil {
		return nil, o.unavailable("jwks", err)
	}
	keys, err := parseJWKS(body)
	if err != nil {
		return nil, o.unavailable("jwks", err)
	}
	o.mu.Lock()
	o.keys, o.keysAt = keys, o.now()
	o.mu.Unlock()
	if k := find(); k != nil {
		return k, nil
	}
	return nil, fmt.Errorf("unknown key %q", kid)
}

// AuthURL builds the authorization request (code flow, PKCE S256). A step-up forces a fresh login at the IdP.
func (o *OIDC) AuthURL(ctx context.Context, state, nonce, challenge string, stepup bool) (string, error) {
	d, err := o.discovery(ctx)
	if err != nil {
		return "", err
	}
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {o.cfg.ClientID},
		"redirect_uri":          {o.cfg.RedirectURL},
		"scope":                 {strings.Join(o.cfg.Scopes, " ")},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	if stepup {
		q.Set("prompt", "login")
		q.Set("max_age", "0")
	}
	sep := "?"
	if strings.Contains(d.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return d.AuthorizationEndpoint + sep + q.Encode(), nil
}

// EndSessionURL builds the RP-initiated logout URL (OpenID Connect RP-Initiated Logout 1.0) for an ID token, or ""
// when the IdP publishes no end_session_endpoint or discovery fails (the sign-out then stays local).
func (o *OIDC) EndSessionURL(ctx context.Context, idTokenHint, postLogout string) string {
	d, err := o.discovery(ctx)
	if err != nil || d.EndSessionEndpoint == "" {
		return ""
	}
	q := url.Values{"id_token_hint": {idTokenHint}, "client_id": {o.cfg.ClientID}}
	if postLogout != "" {
		q.Set("post_logout_redirect_uri", postLogout)
	}
	sep := "?"
	if strings.Contains(d.EndSessionEndpoint, "?") {
		sep = "&"
	}
	return d.EndSessionEndpoint + sep + q.Encode()
}

// Exchange trades the authorization code for the ID token (client_secret_basic, PKCE verifier).
func (o *OIDC) Exchange(ctx context.Context, code, verifier string) (string, error) {
	d, err := o.discovery(ctx)
	if err != nil {
		return "", err
	}
	secret, err := os.ReadFile(o.cfg.ClientSecretFile)
	if err != nil {
		return "", o.unavailable("client_secret_file", err)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {o.cfg.RedirectURL},
		"code_verifier": {verifier}, "client_id": {o.cfg.ClientID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	// RFC 6749 §2.3.1: the client ID and secret are form-encoded before they go into Basic auth.
	req.SetBasicAuth(url.QueryEscape(o.cfg.ClientID), url.QueryEscape(strings.TrimSpace(string(secret))))
	resp, err := o.http.Do(req)
	if err != nil {
		return "", o.unavailable("token_endpoint", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 500 {
		return "", o.unavailable("token_endpoint", errors.New(resp.Status))
	}
	var tr struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode != http.StatusOK || tr.IDToken == "" {
		o.Log.Warn("oidc token exchange refused", "status", resp.StatusCode, "error", tr.Error)
		return "", fail(ErrInvalid, ProviderOIDC, "token_exchange_failed")
	}
	return tr.IDToken, nil
}

// VerifyIDToken checks the signature and claims of an ID token and maps it to an identity. A non-zero
// minAuthTime requires auth_time at or after it (step-up, Q44).
func (o *OIDC) VerifyIDToken(ctx context.Context, raw, nonce string, minAuthTime time.Time) (*ExternalIdentity, error) {
	invalid := func(err error) error {
		o.Log.Warn("oidc id token rejected", "error", err.Error())
		reason := "token_invalid"
		if errors.Is(err, errAuthTime) {
			reason = "auth_time"
		}
		return fail(ErrInvalid, ProviderOIDC, reason)
	}
	hdr, payload, input, sig, err := splitJWS(raw)
	if err != nil {
		return nil, invalid(err)
	}
	switch hdr.Alg {
	case "RS256", "RS384", "RS512", "ES256", "ES384":
	default:
		return nil, invalid(fmt.Errorf("algorithm %q not allowed", hdr.Alg))
	}
	key, err := o.key(ctx, hdr.Kid)
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			return nil, err
		}
		return nil, invalid(err)
	}
	if err := verifySig(hdr.Alg, key, input, sig); err != nil {
		return nil, invalid(err)
	}
	c, err := parseClaims(payload)
	if err != nil {
		return nil, invalid(err)
	}
	if err := checkClaims(c, o.cfg.Issuer, o.cfg.ClientID, nonce, o.now(), minAuthTime); err != nil {
		return nil, invalid(err)
	}
	rawName := c.str(o.cfg.UsernameClaim)
	id := &ExternalIdentity{Provider: ProviderOIDC, Username: o.cfg.UsernameMapping.Map(rawName), RawUsername: rawName,
		DisplayName: c.str("name"), Email: c.str("email"), Claims: c, IDToken: raw}
	if v, ok := c["email_verified"].(bool); ok {
		id.EmailVerified = &v
	}
	if id.Username == "" {
		return nil, invalid(fmt.Errorf("claim %q missing", o.cfg.UsernameClaim))
	}
	return id, nil
}

// Check fetches discovery and the JWKS (admin "Sign-in providers" status).
func (o *OIDC) Check(ctx context.Context) Reachability {
	start := o.now()
	r := Reachability{CheckedAt: start.UTC(), Server: o.cfg.DiscoveryURL}
	o.mu.Lock()
	o.disc = nil // always re-read for the check
	o.mu.Unlock()
	d, err := o.discovery(ctx)
	if err != nil {
		r.Error = "discovery failed (" + Reason(err) + ")"
		return r
	}
	body, err := o.get(ctx, d.JWKSURI)
	if err != nil {
		r.Error = "JWKS unreachable"
		return r
	}
	keys, err := parseJWKS(body)
	if err != nil || len(keys) == 0 {
		r.Error = "JWKS has no usable signing keys"
		return r
	}
	o.mu.Lock()
	o.keys, o.keysAt = keys, o.now()
	o.mu.Unlock()
	r.OK = true
	r.Millis = o.now().Sub(start).Milliseconds()
	return r
}
