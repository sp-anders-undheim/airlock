package catalogue

import (
	"time"
)

var plausibleFrom = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// PushTime is the time used for "newest" (decision D2): the image config's created time when it is plausible
// (from 2000-01-01 up to one day ahead of now; reproducible builds often set 1970 or zero), else the first time
// Airlock saw the digest.
func PushTime(created, firstSeen, now time.Time) time.Time {
	if !created.Before(plausibleFrom) && !created.After(now.Add(24*time.Hour)) {
		return created.UTC()
	}
	return firstSeen.UTC()
}

// NaturalLess compares tags version-aware: digit runs compare as numbers, so 1.9 < 1.10 and 2.9 < 2.10.0.
func NaturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da && db {
			na, ra := digitRun(a)
			nb, rb := digitRun(b)
			// Compare as numbers without parsing (arbitrary length): strip leading zeros, then length, then text.
			sa, sb := trimZeros(na), trimZeros(nb)
			if len(sa) != len(sb) {
				return len(sa) < len(sb)
			}
			if sa != sb {
				return sa < sb
			}
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digitRun(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func trimZeros(s string) string {
	for len(s) > 1 && s[0] == '0' {
		s = s[1:]
	}
	return s
}
