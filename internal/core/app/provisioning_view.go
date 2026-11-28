package app

import (
	"context"

	"airlock/internal/core/settings"
)

// ProvisioningView is the admin "Provisioning" panel (B7/B8): the settings with their source, SCIM status and the
// directory sync runs.
type ProvisioningView struct {
	External     string              `json:"external"` // "", "ldap" or "oidc"
	ExternalName string              `json:"external_name,omitempty"`
	Settings     []settings.Resolved `json:"settings"`
	SCIM         SCIMStatus          `json:"scim"`
	LDAPSync     *LDAPSyncView       `json:"ldap_sync,omitempty"`
}

// LDAPSyncView is the directory sync part of the panel.
type LDAPSyncView struct {
	Runs []SyncRun `json:"runs"`
}

var provisioningKeys = []string{settings.KeyAutoProvision, settings.KeyAccessRequests, settings.KeySCIMGroupRoles, settings.KeyLDAPSyncInterval}

// Provisioning returns the admin view.
func (a *App) Provisioning(ctx context.Context) (*ProvisioningView, error) {
	all, err := a.AdminSettings(ctx)
	if err != nil {
		return nil, err
	}
	v := &ProvisioningView{External: a.Auth.ExternalName(), SCIM: a.scimStatus(ctx), Settings: []settings.Resolved{}}
	if v.External != "" {
		v.ExternalName = a.Auth.ProviderName(v.External)
	}
	for _, r := range all {
		for _, k := range provisioningKeys {
			if r.Key == k {
				v.Settings = append(v.Settings, r)
			}
		}
	}
	if v.External == "ldap" {
		runs, err := a.syncRuns(ctx, 10)
		if err != nil {
			return nil, err
		}
		v.LDAPSync = &LDAPSyncView{Runs: runs}
	}
	return v, nil
}
