//go:build linux

package initd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareUserAndUsage(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "etc/passwd"), []byte("root:x:0:0::/root:/bin/sh\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "bin/bash"), nil, 0o755)
	if err := prepareUser(root, out, "alice", 10001, 10001, "Alice", "/home/alice"); err != nil {
		t.Fatal(err)
	}
	p, _ := os.ReadFile(filepath.Join(out, "passwd"))
	g, _ := os.ReadFile(filepath.Join(out, "group"))
	if !strings.HasSuffix(string(p), "alice:x:10001:10001:Alice:/home/alice:/bin/bash\n") || string(g) != "alice:x:10001:\n" {
		t.Fatalf("passwd %q group %q", p, g)
	}
	_ = os.WriteFile(filepath.Join(out, "data"), make([]byte, 64<<10), 0o644)
	if n, err := Usage(out, true); err != nil || n < 64<<10 {
		t.Fatalf("walk usage %d %v", n, err)
	}
	if n, err := Usage(out, false); err != nil || n <= 0 {
		t.Fatalf("statfs usage %d %v", n, err)
	}
}
