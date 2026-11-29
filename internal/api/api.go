// Package api holds the JSON types of the internal Core API shared by the Core and its clients (the gateways).
// The web UI consumes the same JSON through the web gateway's /api proxy.
package api

import "time"

// Headers set by the gateways on every Core request.
const (
	HeaderUser     = "X-Airlock-User"      // acting user (SSH gateway, after authentication)
	HeaderWebToken = "X-Airlock-Web-Token" // web login token (web gateway); the Core resolves the user
	HeaderChannel  = "X-Airlock-Channel"   // ssh | web
	HeaderClientIP = "X-Airlock-Client-IP"
	HeaderClient   = "X-Airlock-Client" // SSH client version or browser name
	// HeaderRequestToken carries a limited request-access session (web gateway); it only works on /v1/access/me.
	HeaderRequestToken = "X-Airlock-Request-Token"
	// HeaderSCIMToken carries the bearer token of a SCIM client from the web gateway to the Core, which checks it
	// (the Authorization header between gateway and Core holds the gateway's own secret).
	HeaderSCIMToken = "X-Airlock-SCIM-Token"
)

// Session states and ended reasons (Arch §5.1).
const (
	StateStarting = "starting"
	StateRunning  = "running"
	StateEnded    = "ended"

	ReasonUserStop         = "user-stop"
	ReasonIdleTimeout      = "idle-timeout"
	ReasonStopOnDisconnect = "stop-on-disconnect"
	ReasonOutage           = "outage"
	ReasonAdmin            = "admin"
	ReasonError            = "error"
)

// Identity is an authenticated user.
type Identity struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
	Provider    string   `json:"provider"`
	// ProviderName is the provider's display name ("Local", "Active Directory").
	ProviderName string `json:"provider_name,omitempty"`
	Email        string `json:"email,omitempty"`
	Method       string `json:"method,omitempty"`
	Fingerprint  string `json:"fingerprint,omitempty"`
	HasPassword  bool   `json:"has_password"`
}

// Has reports whether the identity has a permission.
func (i Identity) Has(perm string) bool {
	for _, p := range i.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

// Step is one line of the "Starting…" step list.
type Step struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // pending | running | done | failed
	Detail  string `json:"detail,omitempty"`
	Current int64  `json:"current,omitempty"`
	Total   int64  `json:"total,omitempty"`
}

// Session is a user's session as seen by the UIs.
type Session struct {
	Number        int        `json:"number"`
	Name          string     `json:"name"`
	Image         string     `json:"image"`
	Tag           string     `json:"tag"`
	Ref           string     `json:"ref"` // image:tag
	Repository    string     `json:"repository"`
	Digest        string     `json:"digest,omitempty"`
	Version       string     `json:"version,omitempty"`
	State         string     `json:"state"`
	Attached      bool       `json:"attached"`
	AttachChannel string     `json:"attach_channel,omitempty"`
	AttachClient  string     `json:"attach_client,omitempty"`
	AttachIP      string     `json:"attach_ip,omitempty"`
	AttachedAt    *time.Time `json:"attached_at,omitempty"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	DetachedAt    *time.Time `json:"detached_at,omitempty"`
	IdleEndsAt    *time.Time `json:"idle_ends_at,omitempty"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	EndedReason   string     `json:"ended_reason,omitempty"`
	EndedText     string     `json:"ended_text,omitempty"`
	Notice        bool       `json:"notice,omitempty"`
	NewerDigest   string     `json:"newer_digest,omitempty"`
	NewerVersion  string     `json:"newer_version,omitempty"`
	NewerCreated  *time.Time `json:"newer_created,omitempty"`
	// TagDeprecated / TagEOL: the catalogue deprecated the session's tag (Q41: the session keeps running);
	// NewestTag is the newest usable approved tag of the image, offered on restart (set only when deprecated).
	TagDeprecated bool   `json:"tag_deprecated,omitempty"`
	TagEOL        string `json:"tag_eol,omitempty"`
	NewestTag     string `json:"newest_tag,omitempty"`
	Steps         []Step     `json:"steps,omitempty"`
	Error         string     `json:"error,omitempty"`
	ErrorRef      string     `json:"error_ref,omitempty"`
	CPUs          float64    `json:"cpus"`
	MemoryMiB     int        `json:"memory_mib"`
}

// Limits are the effective quotas for a user.
type Limits struct {
	MaxSessions int     `json:"max_sessions"`
	Active      int     `json:"active"`
	HomeBytes   int64   `json:"home_bytes"`
	CPUs        float64 `json:"cpus"`
	MemoryMiB   int     `json:"memory_mib"`
	MaxKeys     int     `json:"max_keys"`
}

// Policy is the effective session policy.
type Policy struct {
	IdlePolicy     string `json:"idle_policy"`
	IdleTimeoutSec int    `json:"idle_timeout_sec"`
	RetentionSec   int    `json:"retention_sec"`
	Text           string `json:"text"` // e.g. "idle-timeout 8h"
}

// Home is the user's home volume usage.
type Home struct {
	Volume     string     `json:"volume"`
	Pool       string     `json:"pool"`
	UsedBytes  int64      `json:"used_bytes"`
	QuotaBytes int64      `json:"quota_bytes"`
	Percent    float64    `json:"percent"`
	Warn       bool       `json:"warn"`
	Full       bool       `json:"full"`
	MeasuredAt *time.Time `json:"measured_at,omitempty"`
}

// Prefs are per-user settings shared by SSH and web (Q22 PoC default: per user).
type Prefs struct {
	Theme      string   `json:"theme"`
	Accent     string   `json:"accent"`
	Prefix     string   `json:"prefix"`
	PaletteKey string   `json:"palette_key"`
	FontSize   int      `json:"font_size"`
	MOTDSeen   string   `json:"motd_seen"`
	Favourites []string `json:"favourites"`
	// CatalogueView is the web catalogue's view (work item 08, E1). nil in an update = unchanged.
	CatalogueView *CatalogueView `json:"catalogue_view,omitempty"`
}

// CatalogueView is how a user likes the web image catalogue: sort direction, grouping, favourites first and the
// hidden columns (the image name is always shown).
type CatalogueView struct {
	Sort     string   `json:"sort"`      // asc | desc
	GroupBy  string   `json:"group_by"`  // group | registry | none
	FavFirst bool     `json:"fav_first"` // ★ favourites section first
	Hidden   []string `json:"hidden"`    // description | tools | default_tag | tags | registry
}

// CatalogueColumns are the optional columns of the web catalogue.
var CatalogueColumns = []string{"description", "tools", "default_tag", "tags", "registry"}

// DefaultCatalogueView is the approved default: A–Z, grouped by group, favourites first, all columns.
func DefaultCatalogueView() CatalogueView {
	return CatalogueView{Sort: "asc", GroupBy: "group", FavFirst: true, Hidden: []string{}}
}

// Overview is everything a UI needs for its main screen.
type Overview struct {
	User         Identity  `json:"user"`
	Prefs        Prefs     `json:"prefs"`
	Sessions     []Session `json:"sessions"`
	Limits       Limits    `json:"limits"`
	Policy       Policy    `json:"policy"`
	Home         Home      `json:"home"`
	MOTD         string    `json:"motd"`
	MOTDHash     string    `json:"motd_hash"`
	LastUsed     int       `json:"last_used"` // session number attached most recently, 0 if none
	SSHHint      string    `json:"ssh_hint"`
	ServerName   string    `json:"server_name"`
	Version      string    `json:"version"`
	ServerTime   time.Time `json:"server_time"`
	LoginChannel string    `json:"login_channel,omitempty"`
	// Fresh is true while the web step-up for adding SSH keys is valid (5 minutes, Q44).
	Fresh bool `json:"fresh"`
}

// CatalogueTag is one tag of a catalogue image.
type CatalogueTag struct {
	Tag         string     `json:"tag"`
	Version     string     `json:"version,omitempty"`
	Deprecated  bool       `json:"deprecated"`
	EOL         string     `json:"eol,omitempty"`
	EndOfLife   bool       `json:"end_of_life"`
	PublishedAt *time.Time `json:"published_at,omitempty"` // push time; tags are listed newest first
	Moving      bool       `json:"moving,omitempty"`       // tracked moving tag (e.g. latest)
}

// CatalogueImage is one approved image visible to the user.
type CatalogueImage struct {
	Name        string         `json:"name"`
	Registry    string         `json:"registry"`   // registry key (stage C)
	Repository  string         `json:"repository"` // full reference without tag, e.g. registry:5000/airlock/base
	Description string         `json:"description"`
	Tools       []string       `json:"tools"`
	Group       string         `json:"group,omitempty"`
	Version     string         `json:"version,omitempty"`
	SourceURL   string         `json:"source_url,omitempty"`
	DocsURL     string         `json:"docs_url,omitempty"`
	Favourite   bool           `json:"favourite"`
	Tags        []CatalogueTag `json:"tags"`
}

// SSHKey is a stored login key.
type SSHKey struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Type        string     `json:"type"`
	Label       string     `json:"label"`
	Bits        int        `json:"bits"`
	Fingerprint string     `json:"fingerprint"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP  string     `json:"last_used_ip,omitempty"`
}

// KeysResponse lists keys plus context for the delete warnings.
type KeysResponse struct {
	Keys        []SSHKey `json:"keys"`
	Max         int      `json:"max"`
	HasPassword bool     `json:"has_password"`
}

// CreateSessionRequest starts a new session.
type CreateSessionRequest struct {
	Image string `json:"image"`
	Tag   string `json:"tag"`
	Name  string `json:"name"`
}

// ActionRequest is used by restart and recreate. UseNewer=nil means "ask" (the Core answers 409 newer_available).
type ActionRequest struct {
	UseNewer *bool `json:"use_newer,omitempty"`
	// Tag switches a catalogue session to another approved tag of its image (e.g. the newest one when its tag
	// was deprecated, Q41). Empty = keep the tag.
	Tag string `json:"tag,omitempty"`
}

// RenameRequest renames a session.
type RenameRequest struct {
	Name string `json:"name"`
}

// AddKeyRequest adds an SSH key.
type AddKeyRequest struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// AuthPasswordRequest asks the Core to verify a password.
type AuthPasswordRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AuthKeyRequest asks the Core whether a public key may log in.
type AuthKeyRequest struct {
	Username string `json:"username"`
	Key      string `json:"key"` // authorized_keys form
}

// LoginEvent tells the Core that an SSH handshake completed (or failed).
type LoginEvent struct {
	Username    string `json:"username"`
	Method      string `json:"method"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Success     bool   `json:"success"`
	Error       string `json:"error,omitempty"`
}

// WebLoginResponse returns a web login token. Kind "session" is a normal web login; kind "request" is a limited
// request-access session for a person the external provider knows but who has no Airlock account (B4).
type WebLoginResponse struct {
	Kind     string   `json:"kind"`
	Token    string   `json:"token"`
	Identity Identity `json:"identity"`
}

// Web login kinds.
const (
	LoginSession = "session"
	LoginRequest = "request"
)

// Access request states as seen by the person (B4, Q37).
const (
	AccessNone     = "none"
	AccessPending  = "pending"
	AccessRejected = "rejected"
	AccessExpired  = "expired"
	AccessApproved = "approved"
	// AccessClosed: access requests are switched off (auth.access_requests) and the person has none pending.
	AccessClosed = "closed"
)

// AccessState is the request-access page's view of the signed-in person and their latest request.
type AccessState struct {
	Provider       string     `json:"provider"`
	ProviderName   string     `json:"provider_name"`
	Username       string     `json:"username"`
	DisplayName    string     `json:"display_name"`
	Email          string     `json:"email"`
	State          string     `json:"state"`
	RequestedAt    *time.Time `json:"requested_at,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	RetryFrom      *time.Time `json:"retry_from,omitempty"`
	Note           string     `json:"note,omitempty"`
	PreviousReason string     `json:"previous_reason,omitempty"`
}

// AccessRequestInput submits an access request.
type AccessRequestInput struct {
	Reason string `json:"reason"`
}

// AccessRequest is one request in the admin view.
type AccessRequest struct {
	ID           int64      `json:"id"`
	Provider     string     `json:"provider"`
	ProviderName string     `json:"provider_name"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"display_name"`
	Email        string     `json:"email"`
	Reason       string     `json:"reason"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	DecidedBy    string     `json:"decided_by,omitempty"`
	Note         string     `json:"note,omitempty"`
	Roles        []string   `json:"roles"`
}

// AccessRequestList is the admin list with the counts for the tabs and the badge.
type AccessRequestList struct {
	Counts   map[string]int  `json:"counts"`
	Requests []AccessRequest `json:"requests"`
}

// Error is the JSON error body.
type Error struct {
	Error   string         `json:"error"`
	Code    string         `json:"code,omitempty"`
	Ref     string         `json:"ref,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

// Attach control messages (JSON text frames on the attach WebSocket).
type Control struct {
	Type string `json:"type"` // resize | takeover | exit | ended | error | redraw
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Code int    `json:"code,omitempty"`
	Text string `json:"text,omitempty"`
}
