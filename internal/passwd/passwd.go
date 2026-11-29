// Package passwd edits /etc/passwd and /etc/group content for the session user (image contract C2). Used by
// airlock-init prepare-user in the session pod's init container.
package passwd

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// UpsertEntry replaces any passwd/group line with the same name or numeric id and appends line.
func UpsertEntry(file []byte, name string, id int, line string) []byte {
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(file))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	ids := strconv.Itoa(id)
	for sc.Scan() {
		l := sc.Text()
		f := strings.Split(l, ":")
		if len(f) >= 3 && (f[0] == name || f[2] == ids) {
			continue
		}
		if l == "" {
			continue
		}
		out.WriteString(l)
		out.WriteByte('\n')
	}
	out.WriteString(line)
	out.WriteByte('\n')
	return out.Bytes()
}

// User is the session user.
type User struct {
	Name, Gecos, Home, Shell string
	UID, GID                 int
}

// Apply returns passwd and group with the user's entries upserted.
func Apply(passwdFile, groupFile []byte, u User) (passwd, group []byte, err error) {
	if u.Name == "" || strings.ContainsAny(u.Name, ":\n") || strings.ContainsAny(u.Home, ":\n") || strings.ContainsAny(u.Shell, ":\n") {
		return nil, nil, fmt.Errorf("invalid user entry")
	}
	gecos := strings.NewReplacer(":", " ", "\n", " ").Replace(u.Gecos)
	passwd = UpsertEntry(passwdFile, u.Name, u.UID, fmt.Sprintf("%s:x:%d:%d:%s:%s:%s", u.Name, u.UID, u.GID, gecos, u.Home, u.Shell))
	group = UpsertEntry(groupFile, u.Name, u.GID, fmt.Sprintf("%s:x:%d:", u.Name, u.GID))
	return passwd, group, nil
}
