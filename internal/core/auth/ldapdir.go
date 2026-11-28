package auth

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// Directory helpers for auto-provisioning rules (B7) and the directory sync (B8). They run as the service account.

// adMatchingRuleInChain is LDAP_MATCHING_RULE_IN_CHAIN: membership through nested groups on Active Directory.
const adMatchingRuleInChain = "1.2.840.113556.1.4.1941"

// DirEntry is what the directory sync needs to know about an account's entry.
type DirEntry struct {
	Username    string // mapped Airlock username
	DN          string
	DisplayName string
	Email       string
	Disabled    bool // AD userAccountControl ACCOUNTDISABLE
}

// DirSession is one service-account connection, reused for several checks.
type DirSession struct {
	l    *LDAP
	conn *ldap.Conn
}

// Session binds as the service account. The caller must Close it.
func (l *LDAP) Session(ctx context.Context) (*DirSession, error) {
	conn, err := l.serviceBind()
	if err != nil {
		return nil, err
	}
	return &DirSession{l: l, conn: conn}, nil
}

// Close ends the connection.
func (s *DirSession) Close() { s.conn.Close() }

// GroupFilter returns a filter that matches members of groupDN (nested on Active Directory).
func (l *LDAP) GroupFilter(groupDN string) string {
	if l.cfg.IsActiveDirectory() {
		return "(memberOf:" + adMatchingRuleInChain + ":=" + ldap.EscapeFilter(groupDN) + ")"
	}
	return "(memberOf=" + ldap.EscapeFilter(groupDN) + ")"
}

// Matches reports whether the entry dn matches filter (a base-object search on the entry itself).
func (s *DirSession) Matches(dn, filter string) (bool, error) {
	res, err := s.conn.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, s.timeLimit(), false,
		filter, []string{"1.1"}, nil))
	switch {
	case ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject):
		return false, nil
	case err != nil && isNetwork(err):
		return false, s.l.unavailable("unreachable", err)
	case err != nil:
		return false, err
	}
	return len(res.Entries) == 1, nil
}

func (s *DirSession) timeLimit() int {
	if t := int(s.l.cfg.TimeoutDur.Seconds()); t > 1 {
		return t
	}
	return 1
}

// DNUnder reports whether dn is base itself or inside its subtree (parsed, case-insensitive comparison).
func DNUnder(dn, base string) bool {
	d, err := ldap.ParseDN(dn)
	if err != nil {
		return false
	}
	b, err := ldap.ParseDN(base)
	if err != nil || len(b.RDNs) == 0 {
		return false
	}
	return b.AncestorOfFold(d) || b.EqualFold(d)
}

// lookupChunk bounds the size of one OR filter in Lookup.
const lookupChunk = 50

// Lookup finds the directory entries of Airlock usernames with the configured user filter. The result is keyed by
// mapped username; a name without entry is absent. Any search error aborts the whole lookup, so a failing
// directory is never mistaken for deleted accounts.
func (s *DirSession) Lookup(names []string) (map[string]DirEntry, error) {
	cfg := s.l.cfg
	out := map[string]DirEntry{}
	for i := 0; i < len(names); i += lookupChunk {
		end := min(i+lookupChunk, len(names))
		var f strings.Builder
		f.WriteString("(|")
		for _, n := range names[i:end] {
			// With a username mapping, the directory may know the person under name@domain.
			for _, cand := range append([]string{n}, withDomains(n, cfg.UsernameMapping.StripDomains)...) {
				f.WriteString(strings.ReplaceAll(cfg.UserFilter, "{user}", ldap.EscapeFilter(cand)))
				if cfg.UPNFilter != "" && strings.Contains(cand, "@") {
					f.WriteString(strings.ReplaceAll(cfg.UPNFilter, "{user}", ldap.EscapeFilter(cand)))
				}
			}
		}
		f.WriteString(")")
		res, err := s.conn.Search(ldap.NewSearchRequest(cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, s.timeLimit()*4, false,
			f.String(), s.l.attrs(), nil))
		if err != nil {
			if isNetwork(err) {
				return nil, s.l.unavailable("unreachable", err)
			}
			return nil, err
		}
		for _, e := range res.Entries {
			name := cfg.UsernameMapping.Map(e.GetAttributeValue(cfg.Attributes.Username))
			if name == "" {
				continue
			}
			de := DirEntry{Username: name, DN: e.DN, DisplayName: e.GetAttributeValue(cfg.Attributes.DisplayName),
				Email: e.GetAttributeValue(cfg.Attributes.Email)}
			if cfg.IsActiveDirectory() {
				if uac, err := strconv.ParseInt(e.GetAttributeValue("userAccountControl"), 10, 64); err == nil && uac&adAccountDisable != 0 {
					de.Disabled = true
				}
			}
			out[name] = de
		}
	}
	return out, nil
}

func withDomains(name string, domains []string) []string {
	if strings.Contains(name, "@") {
		return nil
	}
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		out = append(out, name+"@"+d)
	}
	return out
}
