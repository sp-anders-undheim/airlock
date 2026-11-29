//go:build linux

package initd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"airlock/internal/passwd"
)

// PrepareUser runs in the session pod's init-user container (the session image itself, as the user's UID): it reads
// the image's own /etc/passwd and /etc/group, upserts the user and writes both into outDir, which the session
// container mounts over /etc/passwd and /etc/group (read-only root filesystem).
func PrepareUser(outDir, name string, uid, gid int, gecos, home string) error {
	return prepareUser("/", outDir, name, uid, gid, gecos, home)
}

func prepareUser(root, outDir, name string, uid, gid int, gecos, home string) error {
	pw, err := os.ReadFile(filepath.Join(root, "etc/passwd"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	gr, err := os.ReadFile(filepath.Join(root, "etc/group"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	shell := "/bin/sh"
	if _, err := os.Stat(filepath.Join(root, "bin/bash")); err == nil {
		shell = "/bin/bash"
	}
	p, g, err := passwd.Apply(pw, gr, passwd.User{Name: name, UID: uid, GID: gid, Gecos: gecos, Home: home, Shell: shell})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "passwd"), p, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "group"), g, 0o644)
}

// Usage returns the used bytes of a home. Hard-quota volumes (one filesystem per home): statfs. Soft-quota pools
// (walk=true, a shared filesystem): a bounded walk summing allocated blocks, without following symlinks.
func Usage(dir string, walk bool) (int64, error) {
	if !walk {
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			return 0, err
		}
		return int64(st.Blocks-st.Bfree) * st.Bsize, nil
	}
	var total int64
	n := 0
	deadline := time.Now().Add(25 * time.Second)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n++
		if n > 2_000_000 || time.Now().After(deadline) {
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			total += st.Blocks * 512
		}
		return nil
	})
	return total, err
}
