// Package kube is Airlock's own Kubernetes API client (Arch §10.2: no client-go). It covers what the Core needs:
// REST calls for a few resources, watches with a polling-friendly API, exec over WebSocket (v5.channel.k8s.io) and
// SelfSubjectAccessReview. Auth: the in-cluster service account (token re-read on rotation) or a JSON kubeconfig
// subset (one context; client certificate or token; CA data or file; no exec plugins).
package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const saDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// Config is how to reach and authenticate to the API server.
type Config struct {
	Host      string // https://host:port
	TLS       *tls.Config
	Token     string // static bearer token
	TokenFile string // re-read periodically (projected service account token)
	Namespace string // namespace of the in-cluster service account (informational)
}

// Client talks to one API server.
type Client struct {
	cfg  Config
	HTTP *http.Client

	mu        sync.Mutex
	token     string
	tokenRead time.Time
}

// New creates a client.
func New(cfg Config) *Client {
	tr := &http.Transport{
		TLSClientConfig:     cfg.TLS,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}
	return &Client{cfg: cfg, HTTP: &http.Client{Transport: tr}}
}

// Host returns the API server URL.
func (c *Client) Host() string { return c.cfg.Host }

// InCluster builds the config from the pod's service account.
func InCluster() (Config, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return Config{}, errors.New("not running in a cluster (KUBERNETES_SERVICE_HOST/PORT unset)")
	}
	ca, err := os.ReadFile(saDir + "/ca.crt")
	if err != nil {
		return Config{}, fmt.Errorf("service account CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return Config{}, errors.New("service account CA: no certificates")
	}
	ns, _ := os.ReadFile(saDir + "/namespace")
	return Config{Host: "https://" + net.JoinHostPort(host, port), TLS: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		TokenFile: saDir + "/token", Namespace: strings.TrimSpace(string(ns))}, nil
}

// kubeconfig is the JSON subset Airlock reads (`kubectl config view --raw --minify --flatten -o json`).
type kubeconfig struct {
	CurrentContext string `json:"current-context"`
	Clusters       []struct {
		Name    string `json:"name"`
		Cluster struct {
			Server     string `json:"server"`
			CAData     string `json:"certificate-authority-data"`
			CAFile     string `json:"certificate-authority"`
			ServerName string `json:"tls-server-name"`
			Insecure   bool   `json:"insecure-skip-tls-verify"`
		} `json:"cluster"`
	} `json:"clusters"`
	Contexts []struct {
		Name    string `json:"name"`
		Context struct {
			Cluster   string `json:"cluster"`
			User      string `json:"user"`
			Namespace string `json:"namespace"`
		} `json:"context"`
	} `json:"contexts"`
	Users []struct {
		Name string `json:"name"`
		User struct {
			CertData  string          `json:"client-certificate-data"`
			KeyData   string          `json:"client-key-data"`
			CertFile  string          `json:"client-certificate"`
			KeyFile   string          `json:"client-key"`
			Token     string          `json:"token"`
			TokenFile string          `json:"tokenFile"`
			Exec      json.RawMessage `json:"exec"`
		} `json:"user"`
	} `json:"users"`
}

// FromKubeconfig reads a JSON kubeconfig. kctx "" = the current context.
func FromKubeconfig(path, kctx string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var kc kubeconfig
	if err := json.Unmarshal(b, &kc); err != nil {
		return Config{}, fmt.Errorf("kubeconfig %s: Airlock reads JSON kubeconfigs only (kubectl config view --raw --minify --flatten -o json): %w", path, err)
	}
	if kctx == "" {
		kctx = kc.CurrentContext
	}
	var clusterName, userName, ns string
	found := false
	for _, c := range kc.Contexts {
		if c.Name == kctx {
			clusterName, userName, ns, found = c.Context.Cluster, c.Context.User, c.Context.Namespace, true
		}
	}
	if !found {
		return Config{}, fmt.Errorf("kubeconfig: context %q not found", kctx)
	}
	cfg := Config{Namespace: ns, TLS: &tls.Config{MinVersion: tls.VersionTLS12}}
	found = false
	for _, c := range kc.Clusters {
		if c.Name != clusterName {
			continue
		}
		found = true
		cfg.Host = strings.TrimRight(c.Cluster.Server, "/")
		cfg.TLS.ServerName = c.Cluster.ServerName
		cfg.TLS.InsecureSkipVerify = c.Cluster.Insecure
		ca, err := dataOrFile(c.Cluster.CAData, c.Cluster.CAFile)
		if err != nil {
			return Config{}, fmt.Errorf("kubeconfig cluster CA: %w", err)
		}
		if len(ca) > 0 {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(ca) {
				return Config{}, errors.New("kubeconfig cluster CA: no certificates")
			}
			cfg.TLS.RootCAs = pool
		}
	}
	if !found {
		return Config{}, fmt.Errorf("kubeconfig: cluster %q not found", clusterName)
	}
	for _, u := range kc.Users {
		if u.Name != userName {
			continue
		}
		if len(u.User.Exec) > 0 && string(u.User.Exec) != "null" {
			return Config{}, errors.New("kubeconfig: exec credential plugins are not supported")
		}
		cfg.Token, cfg.TokenFile = u.User.Token, u.User.TokenFile
		cert, err := dataOrFile(u.User.CertData, u.User.CertFile)
		if err != nil {
			return Config{}, err
		}
		key, err := dataOrFile(u.User.KeyData, u.User.KeyFile)
		if err != nil {
			return Config{}, err
		}
		if len(cert) > 0 {
			pair, err := tls.X509KeyPair(cert, key)
			if err != nil {
				return Config{}, fmt.Errorf("kubeconfig client certificate: %w", err)
			}
			cfg.TLS.Certificates = []tls.Certificate{pair}
		}
	}
	if cfg.Host == "" {
		return Config{}, errors.New("kubeconfig: no server")
	}
	return cfg, nil
}

func dataOrFile(data, file string) ([]byte, error) {
	if data != "" {
		return base64.StdEncoding.DecodeString(data)
	}
	if file != "" {
		return os.ReadFile(file)
	}
	return nil, nil
}

// bearer returns the current token (the token file is re-read every minute: projected tokens rotate).
func (c *Client) bearer() string {
	if c.cfg.TokenFile == "" {
		return c.cfg.Token
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == "" || time.Since(c.tokenRead) > time.Minute {
		if b, err := os.ReadFile(c.cfg.TokenFile); err == nil {
			c.token, c.tokenRead = strings.TrimSpace(string(b)), time.Now()
		}
	}
	if c.token == "" {
		return c.cfg.Token
	}
	return c.token
}

func (c *Client) authHeader(h http.Header) {
	if t := c.bearer(); t != "" {
		h.Set("Authorization", "Bearer "+t)
	}
}

// StatusError is a non-2xx answer, decoded from the API server's Status object when there is one.
type StatusError struct {
	Code    int
	Reason  string // NotFound, AlreadyExists, Conflict, Forbidden, Invalid, Gone, …
	Message string
	Method  string
	Path    string
}

func (e *StatusError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Code)
	}
	return fmt.Sprintf("kubernetes %s %s: %d %s: %s", e.Method, e.Path, e.Code, e.Reason, msg)
}

func statusOf(err error) *StatusError {
	var se *StatusError
	if errors.As(err, &se) {
		return se
	}
	return nil
}

// IsNotFound reports a 404.
func IsNotFound(err error) bool { s := statusOf(err); return s != nil && s.Code == http.StatusNotFound }

// IsAlreadyExists reports a create of an existing object.
func IsAlreadyExists(err error) bool {
	s := statusOf(err)
	return s != nil && s.Code == http.StatusConflict && s.Reason == "AlreadyExists"
}

// IsConflict reports an update conflict (stale resourceVersion).
func IsConflict(err error) bool {
	s := statusOf(err)
	return s != nil && s.Code == http.StatusConflict && s.Reason != "AlreadyExists"
}

// IsForbidden reports missing RBAC permissions (or an admission refusal).
func IsForbidden(err error) bool {
	s := statusOf(err)
	return s != nil && s.Code == http.StatusForbidden
}

// IsQuotaExceeded reports a ResourceQuota refusal.
func IsQuotaExceeded(err error) bool {
	s := statusOf(err)
	return s != nil && s.Code == http.StatusForbidden && strings.Contains(s.Message, "exceeded quota")
}

// IsGone reports an expired resourceVersion (watch/list must relist).
func IsGone(err error) bool { s := statusOf(err); return s != nil && s.Code == http.StatusGone }

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body any, contentType string) (*http.Request, error) {
	u := c.cfg.Host + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, ok := body.([]byte)
		if !ok {
			var err error
			if b, err = json.Marshal(body); err != nil {
				return nil, err
			}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	c.authHeader(req.Header)
	return req, nil
}

func decodeStatus(method, path string, resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	se := &StatusError{Code: resp.StatusCode, Method: method, Path: path}
	var st struct {
		Kind    string `json:"kind"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &st) == nil && st.Kind == "Status" {
		se.Reason, se.Message = st.Reason, st.Message
	} else {
		se.Message = strings.TrimSpace(string(b))
		if len(se.Message) > 300 {
			se.Message = se.Message[:300]
		}
	}
	return se
}

// Do runs one request and decodes a JSON answer into out (nil = discard).
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.do(ctx, method, path, query, body, "", out)
}

// Patch sends a merge patch.
func (c *Client) Patch(ctx context.Context, path string, patch, out any) error {
	return c.do(ctx, http.MethodPatch, path, nil, patch, "application/merge-patch+json", out)
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, ct string, out any) error {
	req, err := c.request(ctx, method, path, query, body, ct)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return decodeStatus(method, path, resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

// Version returns the server's gitVersion.
func (c *Client) Version(ctx context.Context) (string, error) {
	var v struct {
		GitVersion string `json:"gitVersion"`
	}
	if err := c.Do(ctx, http.MethodGet, "/version", nil, nil, &v); err != nil {
		return "", err
	}
	return v.GitVersion, nil
}

// Can asks the API server whether the client may do verb on resource (optionally a subresource) in namespace.
func (c *Client) Can(ctx context.Context, namespace, verb, group, resource, subresource string) (bool, error) {
	body := map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview",
		"spec": map[string]any{"resourceAttributes": map[string]string{"namespace": namespace, "verb": verb, "group": group,
			"resource": resource, "subresource": subresource}}}
	var out struct {
		Status struct {
			Allowed bool `json:"allowed"`
		} `json:"status"`
	}
	if err := c.Do(ctx, http.MethodPost, "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", nil, body, &out); err != nil {
		return false, err
	}
	return out.Status.Allowed, nil
}
