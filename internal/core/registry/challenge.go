package registry

import "strings"

// Challenge is one WWW-Authenticate challenge (RFC 7235), e.g. Bearer realm="…",service="…",scope="…".
type Challenge struct {
	Scheme string            // lower-case: bearer, basic
	Params map[string]string // lower-case keys
}

// ParseChallenges parses all challenges of the WWW-Authenticate header values.
func ParseChallenges(values []string) []Challenge {
	var out []Challenge
	for _, v := range values {
		out = append(out, parseChallengeHeader(v)...)
	}
	return out
}

func parseChallengeHeader(s string) []Challenge {
	var out []Challenge
	cur := -1
	i := 0
	skipSpace := func() {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == ',') {
			i++
		}
	}
	token := func() string {
		st := i
		for i < len(s) && !strings.ContainsRune(" \t,=\"", rune(s[i])) {
			i++
		}
		return s[st:i]
	}
	for {
		skipSpace()
		if i >= len(s) {
			break
		}
		t := token()
		if t == "" { // stray character
			i++
			continue
		}
		// Look ahead for "=" (after optional spaces) to tell a parameter from a new scheme.
		j := i
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j < len(s) && s[j] == '=' && cur >= 0 {
			i = j + 1
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			var val string
			if i < len(s) && s[i] == '"' {
				i++
				var b strings.Builder
				for i < len(s) && s[i] != '"' {
					if s[i] == '\\' && i+1 < len(s) {
						i++
					}
					b.WriteByte(s[i])
					i++
				}
				i++ // closing quote
				val = b.String()
			} else {
				val = token()
			}
			out[cur].Params[strings.ToLower(t)] = val
			continue
		}
		out = append(out, Challenge{Scheme: strings.ToLower(t), Params: map[string]string{}})
		cur = len(out) - 1
	}
	return out
}
