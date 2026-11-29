package passwd

import "testing"

func TestApply(t *testing.T) {
	in := []byte("root:x:0:0:root:/root:/bin/sh\nalice:x:1:1::/x:/bin/sh\nnobody:x:10001:1::/:/bin/false\n")
	grp := []byte("root:x:0:\nusers:x:10001:\n")
	p, g, err := Apply(in, grp, User{Name: "alice", UID: 10001, GID: 10001, Gecos: "Alice: A", Home: "/home/alice", Shell: "/bin/bash"})
	if err != nil {
		t.Fatal(err)
	}
	if string(p) != "root:x:0:0:root:/root:/bin/sh\nalice:x:10001:10001:Alice  A:/home/alice:/bin/bash\n" {
		t.Fatalf("passwd %q", p)
	}
	if string(g) != "root:x:0:\nalice:x:10001:\n" {
		t.Fatalf("group %q", g)
	}
	if _, _, err := Apply(in, grp, User{Name: "a:b", UID: 10001, GID: 10001}); err == nil {
		t.Fatal("a colon in the name must be refused")
	}
}
