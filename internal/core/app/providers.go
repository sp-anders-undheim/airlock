package app

import (
	"context"

	"airlock/internal/core/auth"
	"airlock/internal/core/config"
)

// ProviderInfo describes a sign-in provider for the read-only admin view (UX §5 "Login & keys"). It never
// contains secrets, only secret file paths.
type ProviderInfo struct {
	Name        string             `json:"name"` // static | ldap | oidc
	DisplayName string             `json:"display_name"`
	UsedFor     string             `json:"used_for"`
	SSH         string             `json:"ssh"`
	Users       int                `json:"users"`
	LDAP        *config.LDAPConfig `json:"ldap,omitempty"`
	OIDC        *config.OIDCConfig `json:"oidc,omitempty"`
}

// Providers lists the static provider and the external provider with their user counts.
func (a *App) Providers(ctx context.Context) ([]ProviderInfo, error) {
	counts := map[string]int{}
	rows, err := a.DB.QueryContext(ctx, `SELECT provider, count(*) FROM users GROUP BY provider`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		counts[p] = n
	}
	out := []ProviderInfo{{Name: auth.ProviderStatic, DisplayName: "Local accounts", UsedFor: "web + SSH (password, keys)",
		SSH: "passwords and keys", Users: counts[auth.ProviderStatic]}}
	switch ext := a.Auth.External.(type) {
	case *auth.LDAP:
		out = append(out, ProviderInfo{Name: ext.Name(), DisplayName: ext.DisplayName(), UsedFor: "web + SSH (password, keys)",
			SSH: "passwords and keys", Users: counts[ext.Name()], LDAP: ext.Config()})
	case *auth.OIDC:
		out = append(out, ProviderInfo{Name: ext.Name(), DisplayName: ext.DisplayName(), UsedFor: "web; SSH with keys",
			SSH: "keys only", Users: counts[ext.Name()], OIDC: ext.Config()})
	}
	return out, rows.Err()
}

// ProviderCheck checks that the external provider is reachable (nil when there is none).
func (a *App) ProviderCheck(ctx context.Context) *auth.Reachability {
	if c, ok := a.Auth.External.(interface {
		Check(context.Context) auth.Reachability
	}); ok {
		r := c.Check(ctx)
		return &r
	}
	return nil
}
