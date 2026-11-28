package scim

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad test JSON %q: %v", s, err)
	}
	return m
}

const testUser = `{
  "schemas": ["urn:ietf:params:scim:schemas:core:2.0:User"],
  "id": "2819c223-7f76-453a-919d-413861904646",
  "externalId": "AbC123",
  "userName": "Bjensen@Example.com",
  "displayName": "Babs Jensen",
  "active": true,
  "age": 42,
  "name": {"givenName": "Barbara", "familyName": "Jensen"},
  "emails": [
    {"value": "bjensen@example.com", "type": "work", "primary": true},
    {"value": "babs@jensen.org", "type": "home"}
  ],
  "tags": ["alpha", "Beta"],
  "meta": {"lastModified": "2026-05-13T04:42:34Z"},
  "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User": {"department": "NetOps"}
}`

func TestFilterMatch(t *testing.T) {
	res := mustJSON(t, testUser)
	tests := []struct {
		filter string
		want   bool
	}{
		{`userName eq "bjensen@example.com"`, true},
		{`USERNAME EQ "BJENSEN@EXAMPLE.COM"`, true},
		{`userName ne "bjensen@example.com"`, false},
		{`userName ne "other"`, true},
		{`userName co "jensen@"`, true},
		{`userName sw "bj"`, true},
		{`userName ew ".COM"`, true},
		{`userName ew ".org"`, false},
		{`title pr`, false},
		{`displayName pr`, true},
		{`emails pr`, true},
		{`meta.lastModified gt "2026-01-01T00:00:00Z"`, true},
		{`meta.lastModified lt "2026-01-01T00:00:00Z"`, false},
		{`age gt 40`, true},
		{`age le 41`, false},
		{`age eq 42`, true},
		{`active gt true`, false},
		{`externalId eq "AbC123"`, true},
		{`externalId eq "abc123"`, false},
		{`id eq "2819C223-7F76-453A-919D-413861904646"`, false},
		{`name.givenName eq "barbara"`, true},
		{`urn:ietf:params:scim:schemas:core:2.0:User:userName eq "bjensen@example.com"`, true},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department eq "netops"`, true},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department eq "other"`, false},
		{`emails.value eq "babs@jensen.org"`, true},
		{`emails eq "BABS@jensen.org"`, true},
		{`tags eq "beta"`, true},
		{`emails[type eq "work" and value co "@example"]`, true},
		{`emails[type eq "home" and value co "@example"]`, false},
		{`emails[primary eq true]`, true},
		{`active eq true`, true},
		{`active eq "true"`, true},
		{`active eq "False"`, false},
		{`title eq null`, true},
		{`userName eq "x" or displayName sw "babs"`, true},
		{`userName eq "x" and displayName sw "babs"`, false},
		// and binds tighter than or.
		{`userName eq "x" and active eq true or age eq 42`, true},
		{`userName eq "x" and (active eq true or age eq 42)`, false},
		{`not (userName eq "x")`, true},
		{`NOT (userName eq "bjensen@example.com") Or age eq 1`, false},
		{`((userName pr))`, true},
	}
	for _, tt := range tests {
		f, err := ParseFilter(tt.filter)
		if err != nil {
			t.Errorf("ParseFilter(%q): %v", tt.filter, err)
			continue
		}
		if got := f.Match(res); got != tt.want {
			t.Errorf("%q: got %v, want %v", tt.filter, got, tt.want)
		}
	}
}

func TestFilterMembersCaseExact(t *testing.T) {
	g := mustJSON(t, `{"displayName":"Ops","members":[{"value":"Abc"}]}`)
	for filter, want := range map[string]bool{
		`members[value eq "Abc"]`: true,
		`members[value eq "abc"]`: false,
		`members.value eq "abc"`:  false,
		`members eq "Abc"`:        true,
		`displayName eq "OPS"`:    true,
	} {
		f, err := ParseFilter(filter)
		if err != nil {
			t.Fatalf("%q: %v", filter, err)
		}
		if got := f.Match(g); got != want {
			t.Errorf("%q: got %v, want %v", filter, got, want)
		}
	}
}

func TestFilterErrors(t *testing.T) {
	deep := strings.Repeat("(", 25) + `a eq "b"` + strings.Repeat(")", 25)
	for _, s := range []string{
		``, `   `, `userName`, `userName eq`, `userName xx "a"`, `userName eq "unterminated`,
		`(userName eq "a"`, `userName eq "a")`, `emails[type eq "work"`, `not userName eq "a"`,
		`userName eq "a" and`, `userName eq bogus`, `eq "a"`, `userName eq "a" "b"`, `a.b. eq "x"`,
		`userName eq "a" & b`, `userName eq 1e999`, `userName eq "\x"`, deep,
		`userName eq "` + strings.Repeat("x", 2100) + `"`,
	} {
		_, err := ParseFilter(s)
		var se *Error
		if !errors.As(err, &se) || se.Status != 400 || se.ScimType != "invalidFilter" {
			t.Errorf("ParseFilter(%q) = %v, want invalidFilter", s, err)
		}
	}
	if _, err := ParseFilter(strings.Repeat("(", 20) + `a pr` + strings.Repeat(")", 20)); err != nil {
		t.Errorf("depth 20 should be accepted: %v", err)
	}
}

func TestSimpleEq(t *testing.T) {
	tests := []struct {
		filter, attr, value string
		ok                  bool
	}{
		{`userName eq "Bob"`, "username", "Bob", true},
		{`urn:ietf:params:scim:schemas:core:2.0:User:externalId EQ "x"`, "externalid", "x", true},
		{`name.givenName eq "G"`, "name.givenname", "G", true},
		{`userName eq "a" and active eq true`, "", "", false},
		{`userName co "a"`, "", "", false},
		{`age eq 1`, "", "", false},
		{`urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department eq "x"`, "", "", false},
	}
	for _, tt := range tests {
		f, err := ParseFilter(tt.filter)
		if err != nil {
			t.Fatalf("%q: %v", tt.filter, err)
		}
		attr, value, ok := SimpleEq(f)
		if attr != tt.attr || value != tt.value || ok != tt.ok {
			t.Errorf("SimpleEq(%q) = %q, %q, %v", tt.filter, attr, value, ok)
		}
	}
}

func FuzzParseFilter(f *testing.F) {
	f.Add(`emails[type eq "work" and value co "@corp"] or not (active eq false)`)
	f.Fuzz(func(t *testing.T, s string) {
		if flt, err := ParseFilter(s); err == nil {
			flt.Match(mustJSON(t, testUser))
		}
	})
}

func TestFilterNoUnicodeFolding(t *testing.T) {
	f, err := ParseFilter(`userName eq "\u212Aim"`) // Kelvin sign, not K
	if err != nil {
		t.Fatal(err)
	}
	if f.Match(map[string]any{"userName": "kim"}) {
		t.Fatal("the Kelvin sign must not match k")
	}
	g, _ := ParseFilter(`userName eq "KIM"`)
	if !g.Match(map[string]any{"userName": "kim"}) {
		t.Fatal("ASCII case-insensitive match expected")
	}
}
