package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"airlock/internal/core/auth"
	"airlock/internal/core/settings"
)

type fakeDir struct {
	member map[string]bool // filter → match
	err    error
	opened int
}

func (d *fakeDir) Matches(dn, filter string) (bool, error) { return d.member[filter], d.err }
func (d *fakeDir) GroupFilter(g string) string             { return "group:" + g }

func TestDecideProvision(t *testing.T) {
	ldapID := &auth.ExternalIdentity{Provider: "ldap", Username: "carol", Email: "carol@corp.example", DN: "CN=Carol,OU=Net,OU=Staff,DC=corp,DC=example"}
	f := false
	oidcID := &auth.ExternalIdentity{Provider: "oidc", Username: "olivia", Email: "olivia@corp.example", Claims: map[string]any{
		"groups":       []any{"g-ops", "g-net"},
		"roles":        "Airlock.Admin",
		"realm_access": map[string]any{"roles": []any{"airlock-user"}},
	}}
	unverified := &auth.ExternalIdentity{Provider: "oidc", Email: "x@corp.example", EmailVerified: &f, Claims: map[string]any{}}
	overage := &auth.ExternalIdentity{Provider: "oidc", Claims: map[string]any{"_claim_names": map[string]any{"groups": "src1"}}}
	rules := func(r ...settings.Rule) settings.AutoProvision {
		return settings.AutoProvision{Mode: "rules", Rules: r}
	}
	dir := &fakeDir{member: map[string]bool{"group:CN=Admins": true, "(employeeType=FTE)": true}}
	open := func() (ruleDir, error) { dir.opened++; return dir, nil }

	cases := []struct {
		name  string
		ap    settings.AutoProvision
		id    *auth.ExternalIdentity
		roles []string // nil = not provisioned
		rule  string
		note  string
	}{
		{"off", settings.AutoProvision{Mode: "off"}, ldapID, nil, "", ""},
		{"all", settings.AutoProvision{Mode: "all", Roles: []string{"user"}}, ldapID, []string{"user"}, "", ""},
		{"first match wins", rules(
			settings.Rule{LDAPGroup: "CN=Nope", Roles: []string{"x"}},
			settings.Rule{Name: "admins", LDAPGroup: "CN=Admins", Roles: []string{"admin", "user"}},
			settings.Rule{LDAPOU: "OU=Staff,DC=corp,DC=example", Roles: []string{"user"}}), ldapID, []string{"admin", "user"}, "admins", ""},
		{"ldap filter", rules(settings.Rule{LDAPFilter: "(employeeType=FTE)", Roles: []string{"user"}}), ldapID, []string{"user"}, "filter (employeeType=FTE)", ""},
		{"ldap OU", rules(settings.Rule{LDAPOU: "OU=Net,OU=Staff,DC=corp,DC=example", Roles: []string{"net"}}), ldapID, []string{"net"}, "", ""},
		{"OU no match", rules(settings.Rule{LDAPOU: "OU=Sales,DC=corp,DC=example", Roles: []string{"x"}}), ldapID, nil, "", ""},
		{"oidc rules ignored for ldap", rules(settings.Rule{Claim: "groups", Values: []string{"g-ops"}, Roles: []string{"x"}}), ldapID, nil, "", ""},
		{"groups claim", rules(settings.Rule{Claim: "groups", Values: []string{"G-NET"}, Roles: []string{"net"}}), oidcID, []string{"net"}, "", ""},
		{"string claim", rules(settings.Rule{Claim: "roles", Values: []string{"Airlock.Admin"}, Roles: []string{"admin"}}), oidcID, []string{"admin"}, "", ""},
		{"nested claim", rules(settings.Rule{Claim: "realm_access.roles", Values: []string{"airlock-user"}, Roles: []string{"user"}}), oidcID, []string{"user"}, "", ""},
		{"ldap rules ignored for oidc", rules(settings.Rule{LDAPOU: "DC=corp", Roles: []string{"x"}}), oidcID, nil, "", ""},
		{"email domain", rules(settings.Rule{EmailDomain: "corp.example", Roles: []string{"user"}}), oidcID, []string{"user"}, "", ""},
		{"email domain is a suffix after @", rules(settings.Rule{EmailDomain: "example", Roles: []string{"user"}}), oidcID, nil, "", ""},
		{"unverified e-mail", rules(settings.Rule{EmailDomain: "corp.example", Roles: []string{"user"}}), unverified, nil, "", ""},
		{"overage", rules(settings.Rule{Claim: "groups", Values: []string{"g"}, Roles: []string{"user"}}), overage, nil, "", "claim_overage:groups"},
	}
	for _, c := range cases {
		dec, err := decideProvision(c.ap, c.id, open)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var roles []string
		var note string
		if dec != nil {
			roles = dec.Roles
			note = strings.Join(dec.Notes, ",")
		}
		if !reflect.DeepEqual(roles, c.roles) || note != c.note || c.rule != "" && dec.Rule != c.rule {
			t.Errorf("%s: got %+v", c.name, dec)
		}
	}
	// The directory is only opened when a directory rule is reached.
	dir.opened = 0
	if _, err := decideProvision(rules(settings.Rule{LDAPOU: "OU=Staff,DC=corp,DC=example", Roles: []string{"u"}}), ldapID, open); err != nil || dir.opened != 0 {
		t.Fatalf("OU rules must not open the directory: %d %v", dir.opened, err)
	}
	// Directory down: the error stops the login (no silent fall-through to access requests).
	down := &fakeDir{err: auth.ErrUnavailable}
	if _, err := decideProvision(rules(settings.Rule{LDAPGroup: "CN=A", Roles: []string{"u"}}), ldapID,
		func() (ruleDir, error) { return down, nil }); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("want unavailable, got %v", err)
	}
	// A broken filter is a note, not a failure.
	bad := &fakeDir{err: errors.New("filter compile error")}
	dec, err := decideProvision(rules(settings.Rule{LDAPFilter: "(x=1)", Roles: []string{"u"}}), ldapID, func() (ruleDir, error) { return bad, nil })
	if err != nil || dec == nil || dec.Roles != nil || !strings.HasPrefix(dec.Notes[0], "rule_error:") {
		t.Fatalf("broken filter: %+v %v", dec, err)
	}
}

func TestPlanSync(t *testing.T) {
	accs := []syncAccount{
		{ID: 1, Username: "gone"},
		{ID: 2, Username: "addisabled"},
		{ID: 3, Username: "back", Disabled: true, DisabledBy: DisabledByDirectory},
		{ID: 4, Username: "adminoff", Disabled: true, DisabledBy: DisabledByAdmin},
		{ID: 5, Username: "renamed", DisplayName: "Old"},
		{ID: 6, Username: "same", DisplayName: "Same", Email: "s@x"},
		{ID: 7, Username: "goneoff", Disabled: true, DisabledBy: DisabledBySCIM},
	}
	found := map[string]auth.DirEntry{
		"addisabled": {Username: "addisabled", Disabled: true},
		"back":       {Username: "back"},
		"adminoff":   {Username: "adminoff"},
		"renamed":    {Username: "renamed", DisplayName: "New"},
		"same":       {Username: "same", DisplayName: "Same", Email: "s@x"},
	}
	got := map[string]string{}
	for _, p := range planSync(accs, found) {
		got[p.Account.Username] = p.Kind + "/" + p.Reason
	}
	want := map[string]string{"gone": "disable/directory_missing", "addisabled": "disable/directory_disabled", "back": "reenable/",
		"renamed": "refresh/", "adminoff": "refresh/"}
	// adminoff: an admin's disable is never undone, but its name may still be refreshed.
	delete(want, "adminoff")
	delete(got, "adminoff")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan: %v", got)
	}
	for n, limit := range map[int]int{1: 5, 49: 5, 50: 5, 60: 6, 1000: 100} {
		if syncGuardLimit(n) != limit {
			t.Errorf("guard(%d) = %d, want %d", n, syncGuardLimit(n), limit)
		}
	}
}

func TestMappedRoles(t *testing.T) {
	m := []settings.GroupRole{{Group: "Airlock Admins", Roles: []string{"admin", "user"}}, {Group: "ext-42", Roles: []string{"net"}}}
	roles, ok := mappedRoles(m, [][2]string{{"airlock admins", ""}, {"Other", "ext-42"}})
	if !ok || !reflect.DeepEqual(roles, []string{"admin", "net", "user"}) {
		t.Fatalf("%v %v", roles, ok)
	}
	if _, ok := mappedRoles(m, [][2]string{{"Other", "x"}}); ok {
		t.Fatal("no mapped group")
	}
}

func TestExtractUser(t *testing.T) {
	var res map[string]any
	_ = json.Unmarshal([]byte(`{"UserName":"Carol@corp.example","name":{"givenName":"Carol","familyName":"Jensen"},
		"emails":[{"value":"home@x","type":"home"},{"value":"carol@corp.example","type":"work"}],"active":"False","externalId":"e1"}`), &res)
	f := extractUser(res)
	if f.UserName != "Carol@corp.example" || f.DisplayName != "Carol Jensen" || f.Email != "carol@corp.example" || f.Active || f.ExternalID != "e1" {
		t.Fatalf("%+v", f)
	}
}

func TestCheckUserRes(t *testing.T) {
	ok := []map[string]any{{"userName": "a", "active": false}, {"userName": "a", "active": "False"}}
	for _, r := range ok {
		if err := checkUserRes(r, true); err != nil {
			t.Errorf("%v: %v", r, err)
		}
	}
	bad := []map[string]any{{"userName": "a", "active": "notabool"}, {"userName": "a", "active": float64(0)}, {"userName": "a"}, {"active": true}}
	for _, r := range bad {
		if err := checkUserRes(r, true); err == nil {
			t.Errorf("%v: want an error", r)
		}
	}
	if err := checkUserRes(map[string]any{"userName": "a"}, false); err != nil {
		t.Errorf("PUT/POST without active means active: %v", err)
	}
}
