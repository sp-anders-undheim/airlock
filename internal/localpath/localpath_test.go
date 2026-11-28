package localpath

import "testing"

func TestValid(t *testing.T) {
	for _, ok := range []string{"/", "/settings#sshkeys-new", "/request", "/a/b?x=1"} {
		if !Valid(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "settings", "//evil.example", "/\\evil.example", "/\tevil.example", "/\t/evil.example",
		"/\n/evil.example", "/\r/evil.example", "https://evil.example", "/ /evil.example", "\\\\evil.example", "/%5Cevil.example\\",
		"/\u00a0/evil.example", "/\x7f/evil"} {
		if Valid(bad) {
			t.Errorf("%q must be refused", bad)
		}
	}
	if Or("/\t/evil.example", "/settings#sshkeys") != "/settings#sshkeys" || Or("/x", "/") != "/x" {
		t.Fatal("Or")
	}
}
