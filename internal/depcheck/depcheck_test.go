// Package depcheck enforces the trust boundary of Arch §10.2/§10.3: the gateways must not link the state store
// driver, the runtime clients or any Core-only package.
package depcheck

import (
	"os/exec"
	"strings"
	"testing"
)

var forbidden = []string{
	"github.com/lib/pq",
	"database/sql",
	"airlock/internal/core/",
	// The LDAP client and its BER/NTLM dependencies are Core-only: bind passwords never reach the gateways (Q35).
	"github.com/go-ldap/",
	"github.com/go-asn1-ber/",
	"github.com/Azure/go-ntlmssp",
}

func deps(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", pkg).CombinedOutput()
	if err != nil {
		t.Skipf("go list unavailable: %v: %s", err, out)
	}
	return strings.Fields(string(out))
}

func TestGatewaysDoNotImportCoreOnlyPackages(t *testing.T) {
	for _, gw := range []string{"airlock/cmd/airlock-ssh-gateway", "airlock/cmd/airlock-web-gateway", "airlock/cmd/airlock-init"} {
		for _, d := range deps(t, gw) {
			for _, f := range forbidden {
				if d == f || strings.HasPrefix(d, f+"/") || (strings.HasSuffix(f, "/") && strings.HasPrefix(d, f)) {
					t.Errorf("%s must not depend on %s", gw, d)
				}
			}
		}
	}
}

func TestInitIsTiny(t *testing.T) {
	for _, d := range deps(t, "airlock/cmd/airlock-init") {
		if (strings.HasPrefix(d, "golang.org/x/") || d == "net/http") && !strings.HasPrefix(d, "vendor/") {
			t.Errorf("airlock-init should stay minimal; it depends on %s", d)
		}
	}
}

func TestCoreUsesTheDriver(t *testing.T) {
	found := map[string]bool{}
	for _, d := range deps(t, "airlock/cmd/airlock-core") {
		found[d] = true
	}
	for _, want := range []string{"github.com/lib/pq", "github.com/go-ldap/ldap/v3"} {
		if !found[want] {
			t.Errorf("sanity check: the Core should link %s", want)
		}
	}
}
