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
	Driver string       `json:"driver"` // docker | kubernetes
	Docker DockerConfig `json:"docker"`
}

type DockerConfig struct {
	Socket    string   `json:"socket"`
	Network   string   `json:"network"`
	InitPath  string   `json:"init_path"` // path of the airlock-init directory as seen by the Docker daemon
	PIDsLimit int64    `json:"pids_limit"`
	DNSSearch []string `json:"dns_search"`
}

type StorageConfig struct {
	Pools []Pool `json:"pools"`
}

type Pool struct {
	Name   string `json:"name"`
	Driver string `json:"driver"` // docker | kubernetes
}

type RegistryConfig struct {
	// Allowed repository prefixes for catalogue images (C6).
	Allow []string `json:"allow"`
	// Pull credentials per registry host. Only the Core holds them; session containers can't pull or push.
	Auth []RegistryAuth `json:"auth"`
}

// RegistryAuth is a pull credential (the password is a reference to a secret file).
type RegistryAuth struct {
	Server       string `json:"server"`
	Username     string `json:"username"`
	PasswordFile string `json:"password_file"`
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

type Image struct {
	Name        string   `json:"name"`
	Repository  string   `json:"repository"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Roles       []string `json:"roles"`
	Tags        []Tag    `json:"tags"`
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
		f.Runtime.Driver = "docker"
	}
	if len(f.Storage.Pools) == 0 {
		f.Storage.Pools = []Pool{{Name: "main", Driver: f.Runtime.Driver}}
	}
	if len(f.Storage.Pools) != 1 {
		return fmt.Errorf("storage.pools: v1 supports exactly one pool")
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
	seen := map[string]bool{}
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
		if !ValidRepository(im.Repository) {
			return fmt.Errorf("images.%s: bad repository %q", im.Name, im.Repository)
		}
		if !f.RegistryAllowed(im.Repository) {
			return fmt.Errorf("images.%s: repository %q is not in registry.allow", im.Name, im.Repository)
		}
		if len(im.Tags) == 0 {
			im.Tags = []Tag{{Tag: "latest"}}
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

// RegistryAllowed reports whether repo is under an allowed registry prefix (everything is allowed if the list is empty).
func (f *File) RegistryAllowed(repo string) bool {
	if len(f.Registry.Allow) == 0 {
		return true
	}
	for _, p := range f.Registry.Allow {
		if strings.HasPrefix(repo, p) {
			return true
		}
	}
	return false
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
