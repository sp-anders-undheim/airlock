// Package localpath decides whether a user-supplied "return to" value is a same-origin path, so redirects and
// navigations after a sign-in can't be turned into open redirects. Shared by the Core and the web gateway.
package localpath

import (
	"net/url"
	"strings"
	"unicode"
)

// Valid reports whether s is a local absolute path such as "/settings#sshkeys-new". Browsers treat "//host",
// "/\host" and paths with tabs or newlines (which they strip) as other origins, so all of those are refused.
func Valid(s string) bool {
	if s == "" || len(s) > 200 || s[0] != '/' || strings.ContainsRune(s, '\\') {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	if strings.HasPrefix(s, "//") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil
}

// Or returns s if it is a valid local path, otherwise def.
func Or(s, def string) string {
	if Valid(s) {
		return s
	}
	return def
}
