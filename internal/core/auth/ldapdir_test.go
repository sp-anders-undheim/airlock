package auth

import (
	"context"
	"strings"
	"testing"

	"airlock/internal/core/config"
)

func TestDirSessionRulesAndLookup(t *testing.T) {
	pki := newPKI(t)
	f := startFake(t, pki, true)
	const ops, admins = "CN=Ops,OU=Groups,DC=corp,DC=test", "CN=Airlock Admins,OU=Groups,DC=corp,DC=test"
	fakeGroups[strings.ToLower(ops)] = fakeEntry{dn: ops, attrs: map[string][]string{"memberOf": {admins}}}
	t.Cleanup(func() { delete(fakeGroups, strings.ToLower(ops)) })
	for i := range f.entries {
		if strings.HasPrefix(f.entries[i].dn, "CN=Carol") {
			f.entries[i].attrs["memberOf"] = []string{ops}
		}
	}
	l := newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) {
		c.UsernameMapping.StripDomains = []string{"corp.test"}
	})
	s, err := l.Session(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	carol, dave := "CN=Carol Jensen,OU=Staff,DC=corp,DC=test", "CN=Dave Olsen,OU=Staff,DC=corp,DC=test"
	for _, c := range []struct {
		dn, filter string
		want       bool
	}{
		{carol, l.GroupFilter(admins), true}, // nested: carol → Ops → Airlock Admins
		{carol, l.GroupFilter(ops), true},
		{dave, l.GroupFilter(admins), false},
		{carol, "(mail=carol@corp.test)", true},
		{dave, "(mail=carol@corp.test)", false},
		{"CN=Nobody,DC=corp,DC=test", "(objectClass=*)", false},
	} {
		got, err := s.Matches(c.dn, c.filter)
		if err != nil || got != c.want {
			t.Errorf("Matches(%s, %s) = %v, %v; want %v", c.dn, c.filter, got, err, c.want)
		}
	}
	if !strings.HasPrefix(l.GroupFilter("CN=A (B),DC=x"), "(memberOf:1.2.840.113556.1.4.1941:=CN=A \\28B\\29") {
		t.Fatalf("group DN must be escaped: %s", l.GroupFilter("CN=A (B),DC=x"))
	}

	found, err := s.Lookup([]string{"carol.jensen", "dave.olsen", "mallory", "ghost"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := found["ghost"]; ok || len(found) != 3 {
		t.Fatalf("lookup: %+v", found)
	}
	if !found["mallory"].Disabled || found["carol.jensen"].Disabled || found["dave.olsen"].DN != dave {
		t.Fatalf("lookup entries: %+v", found)
	}
}

func TestDNUnder(t *testing.T) {
	for _, c := range []struct {
		dn, base string
		want     bool
	}{
		{"CN=Carol,OU=Network,OU=Staff,DC=corp,DC=test", "OU=Staff,DC=corp,DC=test", true},
		{"cn=carol,ou=network,ou=staff,dc=corp,dc=test", "OU=Network,OU=Staff,DC=corp,DC=test", true},
		{"OU=Staff,DC=corp,DC=test", "OU=Staff,DC=corp,DC=test", true},
		{"CN=Carol,OU=Sales,DC=corp,DC=test", "OU=Staff,DC=corp,DC=test", false},
		{"CN=Carol,OU=Staffing,DC=corp,DC=test", "OU=Staff,DC=corp,DC=test", false},
		{"not a dn", "OU=Staff,DC=corp,DC=test", false},
	} {
		if got := DNUnder(c.dn, c.base); got != c.want {
			t.Errorf("DNUnder(%q, %q) = %v", c.dn, c.base, got)
		}
	}
}

func TestLDAPUsernameMapping(t *testing.T) {
	pki := newPKI(t)
	f := startFake(t, pki, true)
	l := newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) {
		c.Attributes.Username = "userPrincipalName"
		c.UsernameMapping.StripDomains = []string{"corp.test"}
	})
	id, err := l.CheckPassword(context.Background(), "carol.jensen", "Carol-pw-1")
	if err != nil || id.Username != "carol.jensen" || id.RawUsername != "carol.jensen@corp.test" || !strings.HasPrefix(id.DN, "CN=Carol") {
		t.Fatalf("mapped identity: %+v %v", id, err)
	}
}
