package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"airlock/internal/core/config"
)

// fakeIssuer is an OIDC provider on httptest: discovery, JWKS (rotatable), and a token endpoint that checks the
// client secret and PKCE and returns whatever ID token the test prepared.
type fakeIssuer struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	jwks   []map[string]string
	token  func(nonce string) string // builds the ID token for the pending flow
	codes  map[string]string         // code -> PKCE challenge
	nonces map[string]string         // code -> nonce
	issuer string
	hits   map[string]int
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	f := &fakeIssuer{t: t, codes: map[string]string{}, nonces: map[string]string{}, hits: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		f.count("discovery")
		json.NewEncoder(w).Encode(map[string]any{"issuer": f.issuer, "authorization_endpoint": f.srv.URL + "/authorize",
			"token_endpoint": f.srv.URL + "/token", "jwks_uri": f.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256", "ES256"}})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		f.count("jwks")
		f.mu.Lock()
		defer f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"keys": f.jwks})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		id, _ = url.QueryUnescape(id) // RFC 6749 §2.3.1
		secret, _ = url.QueryUnescape(secret)
		r.ParseForm()
		code := r.PostForm.Get("code")
		f.mu.Lock()
		challenge, nonce := f.codes[code], f.nonces[code]
		delete(f.codes, code)
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		switch {
		case !ok || id != "airlock" || secret != "s3cret/+&":
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"invalid_client"}`)
		case challenge == "" || b64.EncodeToString(sum[:]) != challenge:
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"invalid_grant"}`)
		default:
			json.NewEncoder(w).Encode(map[string]string{"id_token": f.token(nonce), "token_type": "Bearer"})
		}
	})
	f.srv = httptest.NewServer(mux)
	f.issuer = f.srv.URL
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIssuer) count(k string) { f.mu.Lock(); f.hits[k]++; f.mu.Unlock() }

// authorize plays the IdP: it accepts the authorization URL and returns a code bound to its PKCE challenge.
func (f *fakeIssuer) authorize(t *testing.T, authURL string) (state, code string, q url.Values) {
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q = u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("client_id") != "airlock" {
		t.Fatalf("authorization request: %v", q)
	}
	code = randomString()
	f.mu.Lock()
	f.codes[code], f.nonces[code] = q.Get("code_challenge"), q.Get("nonce")
	f.mu.Unlock()
	return q.Get("state"), code, q
}

type signer struct {
	kid string
	alg string
	key crypto.Signer
}

func (s signer) jwk() map[string]string {
	switch k := s.key.Public().(type) {
	case *rsa.PublicKey:
		return map[string]string{"kty": "RSA", "kid": s.kid, "use": "sig", "n": b64.EncodeToString(k.N.Bytes()), "e": b64.EncodeToString(big.NewInt(int64(k.E)).Bytes())}
	case *ecdsa.PublicKey:
		return map[string]string{"kty": "EC", "kid": s.kid, "crv": "P-256", "x": b64.EncodeToString(k.X.FillBytes(make([]byte, 32))),
			"y": b64.EncodeToString(k.Y.FillBytes(make([]byte, 32)))}
	}
	return nil
}

func (s signer) sign(t *testing.T, claims map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": s.alg, "kid": s.kid, "typ": "JWT"})
	p, _ := json.Marshal(claims)
	input := b64.EncodeToString(h) + "." + b64.EncodeToString(p)
	d := sha256.Sum256([]byte(input))
	var sig []byte
	switch k := s.key.(type) {
	case *rsa.PrivateKey:
		sig, _ = rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, d[:])
	case *ecdsa.PrivateKey:
		r, ss, err := ecdsa.Sign(rand.Reader, k, d[:])
		if err != nil {
			t.Fatal(err)
		}
		sig = append(r.FillBytes(make([]byte, 32)), ss.FillBytes(make([]byte, 32))...)
	}
	return input + "." + b64.EncodeToString(sig)
}

type memFlows struct {
	mu    sync.Mutex
	flows map[string]Flow
}

func (m *memFlows) Save(_ context.Context, f Flow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.flows == nil {
		m.flows = map[string]Flow{}
	}
	m.flows[f.StateHash] = f
	return nil
}

func (m *memFlows) Take(_ context.Context, h string) (*Flow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flows[h]
	if !ok {
		return nil, nil
	}
	delete(m.flows, h)
	return &f, nil
}

func newTestOIDC(t *testing.T, f *fakeIssuer) *OIDC {
	t.Helper()
	sec := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(sec, []byte("s3cret/+&\n"), 0o600)
	c := &config.OIDCConfig{DisplayName: "Entra ID", Issuer: f.issuer, ClientID: "airlock", ClientSecretFile: sec,
		RedirectURL: "https://airlock.test/login/oidc/callback", Insecure: true}
	if err := (&config.AuthConfig{OIDC: c}).Validate(); err != nil {
		t.Fatal(err)
	}
	o, err := NewOIDC(c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOIDCFlow(t *testing.T) {
	ctx := context.Background()
	f := newFakeIssuer(t)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rs := signer{kid: "r1", alg: "RS256", key: rk}
	es := signer{kid: "e1", alg: "ES256", key: ek}
	f.jwks = []map[string]string{rs.jwk(), es.jwk()}
	o := newTestOIDC(t, f)
	store := &memFlows{}
	now := time.Now()
	good := func(nonce string) map[string]any {
		return map[string]any{"iss": f.issuer, "aud": "airlock", "sub": "123", "preferred_username": "Olivia.OIDC", "name": "Olivia O",
			"email": "olivia@example.com", "nonce": nonce, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "auth_time": now.Unix()}
	}
	run := func(purpose string, mut func(c map[string]any), s signer) (*Flow, *ExternalIdentity, error, url.Values) {
		t.Helper()
		u, err := o.Start(ctx, store, FlowStart{Purpose: purpose, Binding: "browser-binding-123456"})
		if err != nil {
			t.Fatal(err)
		}
		state, code, q := f.authorize(t, u)
		f.token = func(nonce string) string {
			c := good(nonce)
			if mut != nil {
				mut(c)
			}
			return s.sign(t, c)
		}
		fl, id, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "browser-binding-123456"})
		return fl, id, err, q
	}

	// Happy paths: RS256 and ES256.
	for _, s := range []signer{rs, es} {
		fl, id, err, q := run(PurposeLogin, nil, s)
		if err != nil || id.Username != "olivia.oidc" || id.RawUsername != "Olivia.OIDC" || id.Claims["sub"] != "123" || id.Email != "olivia@example.com" || id.Provider != "oidc" || fl.Purpose != PurposeLogin {
			t.Fatalf("%s: %v %+v", s.alg, err, id)
		}
		if q.Get("prompt") != "" || q.Get("max_age") != "" || q.Get("scope") != "openid profile email" {
			t.Fatalf("login request: %v", q)
		}
	}

	// Bad claims and algorithms.
	hs := func(nonce string) string { // HS256 signed with the client ID: must never be accepted
		h, _ := json.Marshal(map[string]string{"alg": "HS256", "kid": "r1"})
		p, _ := json.Marshal(good(nonce))
		in := b64.EncodeToString(h) + "." + b64.EncodeToString(p)
		m := hmac.New(sha256.New, []byte("airlock"))
		m.Write([]byte(in))
		return in + "." + b64.EncodeToString(m.Sum(nil))
	}
	none := func(nonce string) string {
		h, _ := json.Marshal(map[string]string{"alg": "none"})
		p, _ := json.Marshal(good(nonce))
		return b64.EncodeToString(h) + "." + b64.EncodeToString(p) + "."
	}
	bad := map[string]func(c map[string]any){
		"iss":           func(c map[string]any) { c["iss"] = "https://evil.example.com" },
		"aud":           func(c map[string]any) { c["aud"] = "someone-else" },
		"aud list, azp": func(c map[string]any) { c["aud"] = []string{"airlock", "other"}; c["azp"] = "other" },
		"nonce":         func(c map[string]any) { c["nonce"] = "replayed" },
		"exp":           func(c map[string]any) { c["exp"] = now.Add(-5 * time.Minute).Unix() },
		"iat future":    func(c map[string]any) { c["iat"] = now.Add(10 * time.Minute).Unix() },
		"iat old":       func(c map[string]any) { c["iat"] = now.Add(-30 * time.Minute).Unix() },
		"no username":   func(c map[string]any) { delete(c, "preferred_username") },
	}
	for name, mut := range bad {
		if _, _, err, _ := run(PurposeLogin, mut, rs); !errors.Is(err, ErrInvalid) || Reason(err) != "token_invalid" {
			t.Errorf("%s: want token_invalid, got %v", name, err)
		}
	}
	for name, tok := range map[string]func(string) string{"HS256": hs, "none": none} {
		u, _ := o.Start(ctx, store, FlowStart{Purpose: PurposeLogin, Binding: "browser-binding-123456"})
		state, code, _ := f.authorize(t, u)
		f.token = tok
		if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "browser-binding-123456"}); Reason(err) != "token_invalid" {
			t.Errorf("%s: want token_invalid, got %v", name, err)
		}
	}
	// A token signed by a key that is not in the JWKS (forged with a fresh key under a known kid).
	forger, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, _, err, _ := run(PurposeLogin, nil, signer{kid: "r1", alg: "RS256", key: forger}); Reason(err) != "token_invalid" {
		t.Errorf("forged signature: %v", err)
	}

	// Step-up: prompt=login and max_age=0, and auth_time must be fresh.
	_, _, err, q := run(PurposeStepUp, nil, rs)
	if err != nil || q.Get("prompt") != "login" || q.Get("max_age") != "0" {
		t.Fatalf("step-up: %v %v", err, q)
	}
	if _, _, err, _ := run(PurposeStepUp, func(c map[string]any) { c["auth_time"] = now.Add(-10 * time.Minute).Unix() }, rs); Reason(err) != "auth_time" {
		t.Fatalf("stale auth_time: %v", err)
	}
	if _, _, err, _ := run(PurposeStepUp, func(c map[string]any) { delete(c, "auth_time") }, rs); Reason(err) != "auth_time" {
		t.Fatalf("missing auth_time: %v", err)
	}
}

func TestOIDCStateAndBinding(t *testing.T) {
	ctx := context.Background()
	f := newFakeIssuer(t)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	rs := signer{kid: "r1", alg: "RS256", key: rk}
	f.jwks = []map[string]string{rs.jwk()}
	f.token = func(nonce string) string {
		n := time.Now()
		return rs.sign(t, map[string]any{"iss": f.issuer, "aud": "airlock", "preferred_username": "x", "nonce": nonce, "iat": n.Unix(), "exp": n.Add(time.Minute).Unix()})
	}
	o := newTestOIDC(t, f)
	store := &memFlows{}
	start := func() (string, string) {
		u, err := o.Start(ctx, store, FlowStart{Purpose: PurposeLogin, Binding: "binding-aaaaaaaaaaaa"})
		if err != nil {
			t.Fatal(err)
		}
		s, c, _ := f.authorize(t, u)
		return s, c
	}
	state, code := start()
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "binding-aaaaaaaaaaaa"}); err != nil {
		t.Fatal(err)
	}
	// Replayed state: the flow was consumed.
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "binding-aaaaaaaaaaaa"}); Reason(err) != "state_invalid" {
		t.Fatalf("replay: %v", err)
	}
	if _, _, err := o.Finish(ctx, store, Callback{State: "made-up", Code: "x", Binding: "binding-aaaaaaaaaaaa"}); Reason(err) != "state_invalid" {
		t.Fatalf("unknown state: %v", err)
	}
	// Another browser (no or different binding cookie) can't finish somebody else's flow (login CSRF).
	state, code = start()
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "attacker-binding-1234"}); Reason(err) != "binding_mismatch" {
		t.Fatalf("binding: %v", err)
	}
	// Expired flow.
	state, code = start()
	o.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: code, Binding: "binding-aaaaaaaaaaaa"}); Reason(err) != "state_expired" {
		t.Fatalf("expired: %v", err)
	}
	o.now = time.Now
	// IdP error (e.g. the user cancelled).
	state, _ = start()
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Error: "access_denied", Binding: "binding-aaaaaaaaaaaa"}); Reason(err) != "idp_error" {
		t.Fatalf("idp error: %v", err)
	}
	// Code exchange refused (wrong PKCE verifier is simulated by an unknown code).
	state, _ = start()
	if _, _, err := o.Finish(ctx, store, Callback{State: state, Code: "unknown-code", Binding: "binding-aaaaaaaaaaaa"}); Reason(err) != "token_exchange_failed" {
		t.Fatalf("exchange: %v", err)
	}
}

func TestOIDCKeyRotationAndDiscovery(t *testing.T) {
	ctx := context.Background()
	f := newFakeIssuer(t)
	k1, _ := rsa.GenerateKey(rand.Reader, 2048)
	k2, _ := rsa.GenerateKey(rand.Reader, 2048)
	s1, s2 := signer{kid: "k1", alg: "RS256", key: k1}, signer{kid: "k2", alg: "RS256", key: k2}
	f.jwks = []map[string]string{s1.jwk()}
	o := newTestOIDC(t, f)
	tok := func(s signer) string {
		n := time.Now()
		return s.sign(t, map[string]any{"iss": f.issuer, "aud": "airlock", "preferred_username": "x", "nonce": "n", "iat": n.Unix(), "exp": n.Add(time.Minute).Unix()})
	}
	if _, err := o.VerifyIDToken(ctx, tok(s1), "n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The IdP rotates to k2: the unknown kid triggers one JWKS refresh.
	f.mu.Lock()
	f.jwks = []map[string]string{s2.jwk()}
	f.mu.Unlock()
	o.keysTried = time.Time{}
	if _, err := o.VerifyIDToken(ctx, tok(s2), "n", time.Time{}); err != nil {
		t.Fatalf("rotation: %v", err)
	}
	// An unknown kid right after a refresh does not hammer the IdP (rate limit) and is rejected.
	before := f.hits["jwks"]
	k3, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := o.VerifyIDToken(ctx, tok(signer{kid: "k3", alg: "RS256", key: k3}), "n", time.Time{}); Reason(err) != "token_invalid" {
		t.Fatalf("unknown kid: %v", err)
	}
	if f.hits["jwks"] != before {
		t.Fatal("JWKS refetched within the rate limit")
	}
	if r := o.Check(ctx); !r.OK {
		t.Fatalf("check: %+v", r)
	}
	// Discovery with another issuer is a configuration problem: reported as unavailable, never accepted.
	f.issuer = "https://other.example.com"
	o2 := newTestOIDC(t, &fakeIssuer{issuer: f.srv.URL, srv: f.srv})
	if _, err := o2.AuthURL(ctx, "s", "n", "c", false); !errors.Is(err, ErrUnavailable) || Reason(err) != "discovery_issuer_mismatch" {
		t.Fatalf("issuer mismatch: %v", err)
	}
	// IdP down.
	f.srv.Close()
	o3 := newTestOIDC(t, &fakeIssuer{issuer: f.srv.URL, srv: f.srv})
	if _, err := o3.Start(ctx, &memFlows{}, FlowStart{Purpose: PurposeLogin, Binding: "binding-aaaaaaaaaaaa"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down: %v", err)
	}
}
