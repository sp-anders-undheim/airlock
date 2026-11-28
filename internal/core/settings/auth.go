package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Provisioning settings (stage B7/B8, work item 05). They are scalar settings like the others (config file wins and
// locks, Q7), but their values are JSON objects validated here.
const (
	KeyAutoProvision    = "auth.auto_provision"
	KeyAccessRequests   = "auth.access_requests"
	KeySCIMGroupRoles   = "scim.group_roles"
	KeyLDAPSyncInterval = "auth.ldap_sync.interval"
)

// Auto-provisioning modes.
const (
	ProvisionOff   = "off"
	ProvisionAll   = "all"
	ProvisionRules = "rules"
)

const (
	maxRules      = 50
	maxRuleValues = 100
	maxRoles      = 20
	maxGroupRoles = 200
)

// AutoProvision decides whether a person the external provider authenticated, but who has no account yet, gets one
// at once: never (off), always with Roles (all), or when one of the ordered Rules matches (first match wins, with
// that rule's roles).
type AutoProvision struct {
	Mode  string   `json:"mode"`
	Roles []string `json:"roles"`
	Rules []Rule   `json:"rules"`
}

// Rule is one auto-provisioning rule: exactly one matcher plus the roles to give.
type Rule struct {
	Name        string   `json:"name,omitempty"`
	LDAPGroup   string   `json:"ldap_group,omitempty"`   // group DN; nested membership on AD
	LDAPFilter  string   `json:"ldap_filter,omitempty"`  // filter evaluated against the user's own entry
	LDAPOU      string   `json:"ldap_ou,omitempty"`      // the user's DN is under this DN
	Claim       string   `json:"claim,omitempty"`        // OIDC ID token claim (string or array)
	Values      []string `json:"values,omitempty"`       // allowed claim values (any match)
	EmailDomain string   `json:"email_domain,omitempty"` // e-mail ends in @domain
	Roles       []string `json:"roles"`
}

// Rule types.
const (
	RuleLDAPGroup   = "ldap_group"
	RuleLDAPFilter  = "ldap_filter"
	RuleLDAPOU      = "ldap_ou"
	RuleClaim       = "claim"
	RuleEmailDomain = "email_domain"
)

// Type returns the matcher type of a rule ("" if none or several are set).
func (r Rule) Type() string {
	t, n := "", 0
	for typ, set := range map[string]bool{RuleLDAPGroup: r.LDAPGroup != "", RuleLDAPFilter: r.LDAPFilter != "", RuleLDAPOU: r.LDAPOU != "",
		RuleClaim: r.Claim != "", RuleEmailDomain: r.EmailDomain != ""} {
		if set {
			t, n = typ, n+1
		}
	}
	if n != 1 {
		return ""
	}
	return t
}

// Provider returns the provider a rule type applies to: "ldap", "oidc" or "" (e-mail domain: both).
func (r Rule) Provider() string {
	switch r.Type() {
	case RuleLDAPGroup, RuleLDAPFilter, RuleLDAPOU:
		return "ldap"
	case RuleClaim:
		return "oidc"
	}
	return ""
}

// Label is a short human description for the audit log and the admin view.
func (r Rule) Label() string {
	if r.Name != "" {
		return r.Name
	}
	switch r.Type() {
	case RuleLDAPGroup:
		return "group " + r.LDAPGroup
	case RuleLDAPFilter:
		return "filter " + r.LDAPFilter
	case RuleLDAPOU:
		return "OU " + r.LDAPOU
	case RuleClaim:
		return "claim " + r.Claim
	case RuleEmailDomain:
		return "e-mail @" + r.EmailDomain
	}
	return "rule"
}

// GroupRole maps a SCIM group (display name or externalId) to Airlock roles.
type GroupRole struct {
	Group string   `json:"group"`
	Roles []string `json:"roles"`
}

var jsonValidators = map[string]func(json.RawMessage) (json.RawMessage, error){
	KeyAutoProvision:  validateAutoProvision,
	KeySCIMGroupRoles: validateGroupRoles,
}

func strictDecode(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return fmt.Errorf("trailing data")
	}
	return nil
}

func validRoles(roles []string, what string) error {
	if len(roles) == 0 || len(roles) > maxRoles {
		return fmt.Errorf("%s: 1 to %d roles", what, maxRoles)
	}
	for _, r := range roles {
		if !validName(r) {
			return fmt.Errorf("%s: bad role name %q", what, r)
		}
	}
	return nil
}

// balancedFilter does a light syntax check of an LDAP filter: parenthesised and balanced.
func balancedFilter(f string) bool {
	if !strings.HasPrefix(f, "(") || !strings.HasSuffix(f, ")") || len(f) > 1024 {
		return false
	}
	depth := 0
	for i := 0; i < len(f); i++ {
		switch f[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		case '\\':
			i += 2 // escaped byte (\28)
		}
	}
	return depth == 0
}

// ValidateRule checks one rule (also used by the admin UI's API errors).
func ValidateRule(r *Rule, i int) error {
	what := fmt.Sprintf("rule %d", i+1)
	r.Name = strings.TrimSpace(r.Name)
	if len(r.Name) > 100 {
		return fmt.Errorf("%s: name too long", what)
	}
	switch r.Type() {
	case "":
		return fmt.Errorf("%s: set exactly one of ldap_group, ldap_filter, ldap_ou, claim, email_domain", what)
	case RuleLDAPGroup, RuleLDAPOU:
		v := strings.TrimSpace(r.LDAPGroup + r.LDAPOU)
		if !strings.Contains(v, "=") || len(v) > 1024 {
			return fmt.Errorf("%s: expected a DN like CN=Airlock Users,OU=Groups,DC=corp,DC=example", what)
		}
		if r.LDAPGroup != "" {
			r.LDAPGroup = v
		} else {
			r.LDAPOU = v
		}
	case RuleLDAPFilter:
		r.LDAPFilter = strings.TrimSpace(r.LDAPFilter)
		if !balancedFilter(r.LDAPFilter) {
			return fmt.Errorf("%s: ldap_filter must be a balanced, parenthesised LDAP filter", what)
		}
	case RuleClaim:
		r.Claim = strings.TrimSpace(r.Claim)
		if len(r.Claim) > 200 {
			return fmt.Errorf("%s: claim name too long", what)
		}
		if len(r.Values) == 0 || len(r.Values) > maxRuleValues {
			return fmt.Errorf("%s: a claim rule needs 1 to %d values", what, maxRuleValues)
		}
		for j, v := range r.Values {
			r.Values[j] = strings.TrimSpace(v)
			if r.Values[j] == "" || len(r.Values[j]) > 500 {
				return fmt.Errorf("%s: empty or too long value", what)
			}
		}
	case RuleEmailDomain:
		d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.EmailDomain), "@"))
		if !strings.Contains(d, ".") || strings.ContainsAny(d, "@ /") || len(d) > 253 {
			return fmt.Errorf("%s: expected a domain like corp.example", what)
		}
		r.EmailDomain = d
	}
	if r.Type() != RuleClaim && len(r.Values) > 0 {
		return fmt.Errorf("%s: values are only used with claim", what)
	}
	return validRoles(r.Roles, what)
}

func validateAutoProvision(raw json.RawMessage) (json.RawMessage, error) {
	var ap AutoProvision
	if err := strictDecode(raw, &ap); err != nil {
		return nil, fmt.Errorf("%s: %v", KeyAutoProvision, err)
	}
	switch ap.Mode {
	case ProvisionOff, ProvisionAll, ProvisionRules:
	default:
		return nil, fmt.Errorf("%s: mode must be off, all or rules", KeyAutoProvision)
	}
	if len(ap.Roles) == 0 {
		ap.Roles = []string{"user"}
	}
	if err := validRoles(ap.Roles, KeyAutoProvision+" roles"); err != nil {
		return nil, err
	}
	if len(ap.Rules) > maxRules {
		return nil, fmt.Errorf("%s: at most %d rules", KeyAutoProvision, maxRules)
	}
	if ap.Rules == nil {
		ap.Rules = []Rule{}
	}
	for i := range ap.Rules {
		if err := ValidateRule(&ap.Rules[i], i); err != nil {
			return nil, fmt.Errorf("%s: %v", KeyAutoProvision, err)
		}
	}
	if ap.Mode == ProvisionRules && len(ap.Rules) == 0 {
		return nil, fmt.Errorf("%s: mode rules needs at least one rule", KeyAutoProvision)
	}
	return json.Marshal(ap)
}

func validateGroupRoles(raw json.RawMessage) (json.RawMessage, error) {
	var list []GroupRole
	if err := strictDecode(raw, &list); err != nil {
		return nil, fmt.Errorf("%s: %v", KeySCIMGroupRoles, err)
	}
	if len(list) > maxGroupRoles {
		return nil, fmt.Errorf("%s: at most %d mappings", KeySCIMGroupRoles, maxGroupRoles)
	}
	if list == nil {
		list = []GroupRole{}
	}
	for i := range list {
		list[i].Group = strings.TrimSpace(list[i].Group)
		if list[i].Group == "" || len(list[i].Group) > 256 {
			return nil, fmt.Errorf("%s: mapping %d: group name required (≤ 256 characters)", KeySCIMGroupRoles, i+1)
		}
		if err := validRoles(list[i].Roles, fmt.Sprintf("%s: mapping %d", KeySCIMGroupRoles, i+1)); err != nil {
			return nil, err
		}
	}
	return json.Marshal(list)
}

// AutoProvision returns the auto-provisioning setting (mode off on any decoding problem).
func (s *Snapshot) AutoProvision() AutoProvision {
	var ap AutoProvision
	if json.Unmarshal(s.raw(KeyAutoProvision), &ap) != nil || ap.Mode == "" {
		return AutoProvision{Mode: ProvisionOff, Roles: []string{"user"}}
	}
	if len(ap.Roles) == 0 {
		ap.Roles = []string{"user"}
	}
	return ap
}

// GroupRoles returns the SCIM group → roles mapping.
func (s *Snapshot) GroupRoles() []GroupRole {
	var list []GroupRole
	_ = json.Unmarshal(s.raw(KeySCIMGroupRoles), &list)
	return list
}
