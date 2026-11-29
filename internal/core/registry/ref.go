// Package registry is the Core's own Registry v2 (OCI distribution) client: named registries with a feed path,
// anonymous / basic / Docker token-flow auth, tag and catalogue listing with pagination, manifest digests and image
// config blobs. Standard library only. Core only: the gateways must never link it (internal/depcheck).
package registry

import (
	"fmt"
	"regexp"
	"strings"
)

// Auth types of a registry.
const (
	AuthAnonymous = "anonymous"
	AuthBasic     = "basic"
	AuthToken     = "token"
)

// Endpoint is a parsed registry URL: scheme, host[:port] and the feed path that prefixes every image path.
type Endpoint struct {
	Scheme string // https (default) or http
	Host   string // as used in image references, e.g. proget.example.com or registry:5000
	Prefix string // feed path without slashes at either end, e.g. docker-ops; may be empty
}

var (
	keyRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	// Path component grammar of the distribution spec.
	pathRe = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)
	hostRe = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*(?::[0-9]{1,5})?$`)
)

// ValidKey reports whether s is a valid registry key (e.g. proget-ops).
func ValidKey(s string) bool { return keyRe.MatchString(s) }

// ValidPath reports whether s is a valid repository path inside a registry (e.g. airlock/ansible).
func ValidPath(s string) bool { return len(s) <= 255 && pathRe.MatchString(s) }

// ParseURL parses "[http(s)://]host[:port][/feed/path][/]".
func ParseURL(s string) (Endpoint, error) {
	e := Endpoint{Scheme: "https"}
	rest := strings.TrimSpace(s)
	if i := strings.Index(rest, "://"); i >= 0 {
		e.Scheme = strings.ToLower(rest[:i])
		rest = rest[i+3:]
	}
	if e.Scheme != "https" && e.Scheme != "http" {
		return Endpoint{}, fmt.Errorf("registry url %q: scheme must be http or https", s)
	}
	rest = strings.TrimRight(rest, "/")
	host, prefix, _ := strings.Cut(rest, "/")
	if !hostRe.MatchString(host) || strings.ContainsAny(rest, "?#@") {
		return Endpoint{}, fmt.Errorf("registry url %q: expected host[:port] followed by an optional feed path", s)
	}
	if prefix != "" && !ValidPath(prefix) {
		return Endpoint{}, fmt.Errorf("registry url %q: bad feed path %q (lower-case letters, digits, . _ - and /)", s, prefix)
	}
	e.Host, e.Prefix = strings.ToLower(host), prefix
	return e, nil
}

// String renders the endpoint in its canonical form (the scheme only when it isn't https).
func (e Endpoint) String() string {
	s := strings.TrimSuffix(e.RefPrefix(), "/")
	if e.Scheme == "http" {
		return "http://" + s
	}
	return s
}

func (e Endpoint) dockerHub() bool { return e.Host == "docker.io" || e.Host == "index.docker.io" }

// APIHost is the host serving the /v2/ API (Docker Hub's references say docker.io, its API is registry-1.docker.io).
func (e Endpoint) APIHost() string {
	if e.dockerHub() {
		return "registry-1.docker.io"
	}
	return e.Host
}

// Repo is the repository name used in API paths and token scopes for an image path inside this registry.
func (e Endpoint) Repo(path string) string {
	r := path
	if e.Prefix != "" {
		r = e.Prefix + "/" + path
	}
	if e.dockerHub() && !strings.Contains(r, "/") {
		r = "library/" + r
	}
	return r
}

// Reference is the full image reference without tag (what a container runtime pulls), e.g. registry:5000/airlock/base.
func (e Endpoint) Reference(path string) string { return e.Host + "/" + e.Repo(path) }

// RefPrefix is the reference prefix every image of this registry starts with, ending in "/".
func (e Endpoint) RefPrefix() string {
	if e.Prefix == "" {
		return e.Host + "/"
	}
	return e.Host + "/" + e.Prefix + "/"
}

// PathOf returns the image path for a full reference (without tag) if it lies under this registry.
func (e Endpoint) PathOf(ref string) (string, bool) {
	ref = strings.ToLower(ref)
	if e.dockerHub() {
		for _, h := range []string{"docker.io/", "index.docker.io/"} {
			if strings.HasPrefix(ref, h) {
				ref = e.Host + "/" + ref[len(h):]
				break
			}
		}
	}
	p := e.RefPrefix()
	if !strings.HasPrefix(ref, p) {
		return "", false
	}
	path := ref[len(p):]
	if e.dockerHub() && e.Prefix == "" {
		path = strings.TrimPrefix(path, "library/")
	}
	return path, ValidPath(path)
}
