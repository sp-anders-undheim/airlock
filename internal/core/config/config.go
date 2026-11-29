// Package config loads the Core's JSON-with-comments config file and watches it for changes (polling and SIGHUP).
package config

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"airlock/internal/core/catalogue"
	"airlock/internal/core/registry"
	"airlock/internal/core/settings"
	"airlock/internal/jsonc"
)

// File is the config file. Runtime, storage, auth and server sections are read at start-up only; settings, roles,
// users and images are hot-reloaded.
type File struct {
	Server   ServerConfig               `json:"server"`
	Runtime  RuntimeConfig              `json:"runtime"`
	Storage  StorageConfig              `json:"storage"`
	Registry RegistryConfig             `json:"registry"`
	Auth     AuthConfig                 `json:"auth"`
	Settings map[string]json.RawMessage `json:"settings"`
	Roles    []Role                     `json:"roles"`
	Users    []User                     `json:"users"`
	Images   []Image                    `json:"images"`
}

type ServerConfig struct {
	Name      string `json:"name"`
	SSHHint   string `json:"ssh_hint"`
	AuditFile string `json:"audit_file"`
	// WebURL is the public web address, used in SSH login messages ("Request it at <web URL>").
	WebURL string `json:"web_url"`
}

type RuntimeConfig struct {
	Driver     string           `json:"driver"` // kubernetes (the only runtime since stage E)
	Kubernetes KubernetesConfig `json:"kubernetes"`
}

// KubernetesConfig is runtime.kubernetes (stage E, bootstrap-only).
type KubernetesConfig struct {
	Namespace        string            `json:"namespace"`          // session namespace (default airlock-sessions)
	Kubeconfig       string            `json:"kubeconfig"`         // JSON kubeconfig for an out-of-cluster Core; "" = in-cluster
	Context          string            `json:"context"`            // kubeconfig context ("" = current)
	InitImage        string            `json:"init_image"`         // airlock-init image for the init-bin container
	InitMethod       string            `json:"init_method"`        // init-container (image volumes later)
	ServiceAccount   string            `json:"service_account"`    // session pods' empty ServiceAccount (default airlock-session)
	PullSecretPrefix string            `json:"pull_secret_prefix"` // default airlock-pull-
	RuntimeClass     string            `json:"runtime_class"`
	NodeSelector     map[string]string `json:"node_selector"`
	Tolerations      []Toleration      `json:"tolerations"`
	PriorityClass    string            `json:"priority_class"`
	DNSConfig        *DNSConfig        `json:"dns_config"`
	EphemeralStorage string            `json:"ephemeral_storage"` // limit per session pod (default 4Gi)
	TmpSize          string            `json:"tmp_size"`          // /tmp emptyDir sizeLimit (default 1Gi)
	OutageGrace      string            `json:"outage_grace"`      // lost-node grace (default 60s)
	HostUsers        *bool             `json:"host_users"`        // false = user namespaces
}

type Toleration struct {
	Key      string `json:"key,omitempty"`
	Operator string `json:"operator,omitempty"`
	Value    string `json:"value,omitempty"`
	Effect   string `json:"effect,omitempty"`
}

type DNSConfig struct {
	Nameservers []string `json:"nameservers,omitempty"`
	Searches    []string `json:"searches,omitempty"`
	Options     []struct {
		Name  string  `json:"name"`
		Value *string `json:"value,omitempty"`
	} `json:"options,omitempty"`
}

type StorageConfig struct {
	Pools []Pool `json:"pools"`
}

type Pool struct {
	Name       string         `json:"name"`
	Driver     string         `json:"driver"` // kubernetes
	Kubernetes PoolKubernetes `json:"kubernetes"`
	AccessMode string         `json:"access_mode"` // ReadWriteOnce (default) | ReadWriteMany
	HardQuota  *bool          `json:"hard_quota"`  // default true; false = soft quota measured by the Core (dev-only fallback)
}

type PoolKubernetes struct {
	StorageClass string `json:"storage_class"` // "" = the cluster's default StorageClass
}

// Hard reports whether the pool's backend enforces the size.
func (p Pool) Hard() bool { return p.HardQuota == nil || *p.HardQuota }

// RegistryConfig lists the named registries (stage C1). Registries hot-reload; ui_managed and the key files are
// read at start-up only.
type RegistryConfig struct {
	// UIManaged lets admins add and edit registries in the admin UI (credentials stored encrypted, Q42).
	UIManaged bool `json:"ui_managed"`
	// CredentialsKeyFiles hold the keys for UI-entered credentials (base64, 32 bytes). The first one encrypts, all
	// decrypt (rotation). Required when UIManaged is on. Core only.
	CredentialsKeyFiles []string   `json:"credentials_key_files"`
	Registries          []Registry `json:"registries"`
}

// Registry is a named registry or feed. Credentials are picked by key, so feeds on one host can differ. Secrets are
// references to files that only the Core reads (per use, so a rotated file takes effect without a restart).
type Registry struct {
	Key          string `json:"key"`
	URL          string `json:"url"`  // [http(s)://]host[:port][/feed/path]
	Auth         string `json:"auth"` // anonymous | basic | token (default: basic with a username, else anonymous)
	Username     string `json:"username"`
	PasswordFile string `json:"password_file"`
	CAFile       string `json:"ca_file"` // extra trusted CA (PEM)
	// Catalog: the registry offers the _catalog API for path suggestions (default true; false for Docker Hub).
	Catalog *bool `json:"catalog"`
	// AllowCustom: users with image:custom may start any path under this registry (default true).
	AllowCustom *bool `json:"allow_custom"`
	// RuleDefaults are the tag rules new images of this registry start from (Q40/Q41); set here, they are locked
	// in the admin UI (decision D7).
	RuleDefaults json.RawMessage `json:"rule_defaults"`

	Endpoint registry.Endpoint `json:"-"`
	// Defaults is RuleDefaults parsed (nil when not set).
	Defaults *catalogue.Rules `json:"-"`
}

// CatalogOn reports whether path suggestions use the _catalog API.
func (r *Registry) CatalogOn() bool { return r.Catalog == nil || *r.Catalog }

// AllowCustomOn reports whether custom image paths may use this registry.
func (r *Registry) AllowCustomOn() bool { return r.AllowCustom == nil || *r.AllowCustom }

// ValidateRegistry normalises and checks one registry entry (also used for UI-managed registries, where the
// credential is not a file).
func ValidateRegistry(r *Registry, needFile bool) error {
	if !registry.ValidKey(r.Key) {
		return fmt.Errorf("registry key %q: lower-case letters, digits and -, starting with a letter", r.Key)
	}
	ep, err := registry.ParseURL(r.URL)
	if err != nil {
		return err
	}
	r.Endpoint, r.URL = ep, ep.String()
	if r.Auth == "" {
		r.Auth = registry.AuthAnonymous
		if r.Username != "" {
			r.Auth = registry.AuthBasic
		}
	}
	switch r.Auth {
	case registry.AuthAnonymous:
		if r.Username != "" || r.PasswordFile != "" {
			return fmt.Errorf("registry %s: anonymous registries take no username or password", r.Key)
		}
	case registry.AuthBasic, registry.AuthToken:
		if r.Auth == registry.AuthBasic && r.Username == "" {
			return fmt.Errorf("registry %s: basic auth needs a username", r.Key)
		}
		if needFile && r.Username != "" && r.PasswordFile == "" {
			return fmt.Errorf("registry %s: password_file is required with a username", r.Key)
		}
	default:
		return fmt.Errorf("registry %s: auth must be anonymous, basic or token", r.Key)
	}
	if r.Defaults, err = catalogue.ParseRules(r.RuleDefaults); err != nil {
		return fmt.Errorf("registry %s: rule_defaults: %v", r.Key, err)
	}
	if r.Catalog == nil && ep.APIHost() == "registry-1.docker.io" {
		off := false
		r.Catalog = &off
	}
	return nil
}

// FindRegistry returns the config registry with key k.
func (f *File) FindRegistry(k string) *Registry {
	for i := range f.Registry.Registries {
		if f.Registry.Registries[i].Key == k {
			return &f.Registry.Registries[i]
		}
	}
	return nil
}

type Role struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

type User struct {
	Username     string   `json:"username"`
	DisplayName  string   `json:"display_name"`
	PasswordFile string   `json:"password_file"`
	PasswordHash string   `json:"password_hash"`
	Roles        []string `json:"roles"`
	SSHKeys      []string `json:"ssh_keys"`
	Disabled     bool     `json:"disabled"`
}

// Image is a catalogue image: registry key + path inside the registry (stage C2).
type Image struct {
	Name        string   `json:"name"`
	Registry    string   `json:"registry"`
	Path        string   `json:"path"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Roles       []string `json:"roles"`
	Tags        []Tag    `json:"tags"`
	// Group orders and groups images in the catalogue (stage C); empty = from the airlock.group label.
	Group string `json:"group"`
	// Rules turn on tag discovery for this image (decision D1): listed tags stay pinned, discovered and
	// rule-approved tags live in the state store and are read-only in the UI. Without rules: no discovery.
	Rules json.RawMessage `json:"rules"`

	// ParsedRules is Rules parsed (nil when not set).
	ParsedRules *catalogue.Rules `json:"-"`
}

type Tag struct {
	Tag        string `json:"tag"`
	Deprecated bool   `json:"deprecated"`
	EOL        string `json:"eol"` // YYYY-MM-DD
}

var (
	nameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	// Usernames may contain dots (directory names like carol.jensen), but not at the end or twice in a row.
	userRe = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,31}$`)
	tagRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	repoRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,250}$`)
)

// ValidUsername reports whether s is a valid Airlock username.
func ValidUsername(s string) bool {
	return userRe.MatchString(s) && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..") && !reservedUsers[s] &&
		!strings.HasPrefix(s, "systemd-")
}

// reservedUsers are system accounts of common base images. A session upserts the user's passwd entry by name, so
// an Airlock user called "root" would rewrite the container's root entry; with auto-provisioning and SCIM such a
// name could arrive without an admin (work item 05, T1 suggestion).
var reservedUsers = map[string]bool{
	"root": true, "daemon": true, "bin": true, "sys": true, "sync": true, "games": true, "man": true, "lp": true,
	"mail": true, "news": true, "uucp": true, "proxy": true, "www-data": true, "backup": true, "list": true, "irc": true,
	"gnats": true, "nobody": true, "nogroup": true, "_apt": true, "messagebus": true, "sshd": true, "adm": true,
	"operator": true, "halt": true, "shutdown": true, "ftp": true, "postfix": true, "postgres": true, "guest": true,
}

// ValidImageName reports whether s is a valid catalogue image name.
func ValidImageName(s string) bool { return nameRe.MatchString(s) }

// ValidTag reports whether s is a valid image tag.
func ValidTag(s string) bool { return tagRe.MatchString(s) }

// ValidRepository reports whether s looks like a repository path without tag or digest.
func ValidRepository(s string) bool {
	if !repoRe.MatchString(s) || strings.Contains(s, "@") {
		return false
	}
	last := s[strings.LastIndex(s, "/")+1:]
	return !strings.Contains(last, ":")
}

// Parse decodes and validates config bytes.
func Parse(b []byte) (*File, error) {
	var f File
	if err := jsonc.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

func (f *File) validate() error {
	if f.Runtime.Driver == "" {
		f.Runtime.Driver = "kubernetes"
	}
	if f.Runtime.Driver != "kubernetes" {
		return fmt.Errorf("runtime.driver: %q is not supported (only kubernetes since stage E; the docker driver was removed)", f.Runtime.Driver)
	}
	if err := f.Runtime.Kubernetes.validate(); err != nil {
		return fmt.Errorf("runtime.kubernetes: %w", err)
	}
	if len(f.Storage.Pools) == 0 {
		f.Storage.Pools = []Pool{{Name: "main", Driver: "kubernetes"}}
	}
	if len(f.Storage.Pools) != 1 {
		return fmt.Errorf("storage.pools: v1 supports exactly one pool")
	}
	pl := &f.Storage.Pools[0]
	if pl.Driver == "" {
		pl.Driver = "kubernetes"
	}
	if pl.Driver != "kubernetes" {
		return fmt.Errorf("storage.pools[0].driver: %q is not supported (only kubernetes)", pl.Driver)
	}
	if pl.AccessMode == "" {
		pl.AccessMode = "ReadWriteOnce"
	}
	if pl.AccessMode != "ReadWriteOnce" && pl.AccessMode != "ReadWriteMany" {
		return fmt.Errorf("storage.pools[0].access_mode: ReadWriteOnce or ReadWriteMany, got %q", pl.AccessMode)
	}
	if f.Server.WebURL != "" {
		if u, err := url.Parse(f.Server.WebURL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("server.web_url: must be an http(s) URL, got %q", f.Server.WebURL)
		}
		f.Server.WebURL = strings.TrimRight(f.Server.WebURL, "/")
	}
	if err := f.Auth.Validate(); err != nil {
		return err
	}
	for k, v := range f.Settings {
		n, err := settings.Validate(k, v)
		if err != nil {
			return fmt.Errorf("settings: %w", err)
		}
		f.Settings[k] = n
	}
	if f.Registry.UIManaged && len(f.Registry.CredentialsKeyFiles) == 0 {
		return fmt.Errorf("registry.ui_managed needs registry.credentials_key_files (the key for UI-entered credentials)")
	}
	seen := map[string]bool{}
	for i := range f.Registry.Registries {
		r := &f.Registry.Registries[i]
		if err := ValidateRegistry(r, true); err != nil {
			return fmt.Errorf("registry.registries: %w", err)
		}
		if seen["g"+r.Key] {
			return fmt.Errorf("registry.registries: duplicate key %q", r.Key)
		}
		seen["g"+r.Key] = true
		if seen["p"+r.Endpoint.RefPrefix()] {
			return fmt.Errorf("registry.registries: %s has the same url as another registry", r.Key)
		}
		seen["p"+r.Endpoint.RefPrefix()] = true
	}
	for _, r := range f.Roles {
		if !nameRe.MatchString(r.Name) || seen["r"+r.Name] {
			return fmt.Errorf("roles: bad or duplicate name %q", r.Name)
		}
		seen["r"+r.Name] = true
	}
	for _, u := range f.Users {
		if !ValidUsername(u.Username) || seen["u"+u.Username] {
			return fmt.Errorf("users: bad or duplicate username %q", u.Username)
		}
		seen["u"+u.Username] = true
	}
	for i := range f.Images {
		im := &f.Images[i]
		if !nameRe.MatchString(im.Name) || seen["i"+im.Name] {
			return fmt.Errorf("images: bad or duplicate name %q", im.Name)
		}
		seen["i"+im.Name] = true
		if f.FindRegistry(im.Registry) == nil {
			return fmt.Errorf("images.%s: unknown registry %q (define it in registry.registries)", im.Name, im.Registry)
		}
		if !registry.ValidPath(im.Path) {
			return fmt.Errorf("images.%s: bad path %q (e.g. airlock/ansible, without registry and tag)", im.Name, im.Path)
		}
		if len(im.Tags) == 0 {
			im.Tags = []Tag{{Tag: "latest"}}
		}
		rules, err := catalogue.ParseRules(im.Rules)
		if err != nil {
			return fmt.Errorf("images.%s.rules: %v", im.Name, err)
		}
		im.ParsedRules = rules
		if len(im.Group) > catalogue.MaxGroup {
			return fmt.Errorf("images.%s.group: at most %d characters", im.Name, catalogue.MaxGroup)
		}
		for _, t := range im.Tags {
			if !tagRe.MatchString(t.Tag) {
				return fmt.Errorf("images.%s: bad tag %q", im.Name, t.Tag)
			}
			if t.EOL != "" {
				if _, err := time.Parse("2006-01-02", t.EOL); err != nil {
					return fmt.Errorf("images.%s:%s: eol must be YYYY-MM-DD", im.Name, t.Tag)
				}
			}
		}
	}
	return nil
}

// Load reads and parses path.
func Load(path string) (*File, [32]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, [32]byte{}, err
	}
	f, err := Parse(b)
	return f, sha256.Sum256(b), err
}

// Watch calls apply whenever the file content changes (polled every interval) or SIGHUP arrives.
// A file that fails to parse is logged and ignored; the previous config stays active.
func Watch(ctx context.Context, path string, interval time.Duration, last [32]byte, log *slog.Logger, apply func(*File)) {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case <-hup:
			force = true
			log.Info("SIGHUP received, reloading config")
		case <-t.C:
		}
		b, err := os.ReadFile(path)
		if err != nil {
			log.Warn("config file unreadable", "error", err.Error())
			continue
		}
		sum := sha256.Sum256(b)
		if sum == last && !force {
			continue
		}
		f, err := Parse(b)
		if err != nil {
			log.Error("config reload rejected; keeping the previous config", "error", err.Error())
			last = sum
			continue
		}
		last = sum
		log.Info("config file changed, applying")
		apply(f)
	}
}

// ASCIILower lower-cases only the ASCII letters A–Z. Usernames are ASCII, and Unicode case mapping would merge
// distinct names into one account (strings.ToLower maps "İ" to "i" and the Kelvin sign to "k").
func ASCIILower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

var quantityRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|k|M|G|T)?$`)

func (k *KubernetesConfig) validate() error {
	if k.Namespace == "" {
		k.Namespace = "airlock-sessions"
	}
	if k.InitImage == "" {
		k.InitImage = "airlock-init:dev"
	}
	if k.InitMethod == "" {
		k.InitMethod = "init-container"
	}
	if k.InitMethod != "init-container" {
		return fmt.Errorf("init_method: only init-container is supported, got %q", k.InitMethod)
	}
	if k.ServiceAccount == "" {
		k.ServiceAccount = "airlock-session"
	}
	if k.PullSecretPrefix == "" {
		k.PullSecretPrefix = "airlock-pull-"
	}
	if k.EphemeralStorage == "" {
		k.EphemeralStorage = "4Gi"
	}
	if k.TmpSize == "" {
		k.TmpSize = "1Gi"
	}
	for name, q := range map[string]string{"ephemeral_storage": k.EphemeralStorage, "tmp_size": k.TmpSize} {
		if !quantityRe.MatchString(q) {
			return fmt.Errorf("%s: %q is not a Kubernetes quantity (e.g. 2Gi)", name, q)
		}
	}
	if k.OutageGrace == "" {
		k.OutageGrace = "60s"
	}
	if d, err := time.ParseDuration(k.OutageGrace); err != nil || d < 0 {
		return fmt.Errorf("outage_grace: %q is not a duration", k.OutageGrace)
	}
	return nil
}

// Grace returns outage_grace as a duration.
func (k KubernetesConfig) Grace() time.Duration {
	d, _ := time.ParseDuration(k.OutageGrace)
	return d
}
