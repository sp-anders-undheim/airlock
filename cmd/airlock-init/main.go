// Command airlock-init is PID 1 inside every session container (see internal/initd).
//
//	airlock-init run                      PID 1: user environment + persistent terminal multiplexer
//	airlock-init attach                   relay stdin/stdout to the multiplexer (used by the Core via exec)
//	airlock-init prepare-home DIR UID GID fix the owner of a new home volume (root helper, CAP_CHOWN only)
//	airlock-init install DIR              copy this binary into DIR (init container init-bin, emptyDir)
//	airlock-init prepare-user OUT USER UID GID GECOS HOME
//	                                      write OUT/passwd and OUT/group from the image's own files + the user
//	                                      (init container init-user, runs in the session image)
//	airlock-init usage DIR [--walk]       print the used bytes of a home (statfs, or a bounded walk for soft quotas)
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"airlock/internal/initd"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = initd.Run()
	case "attach":
		err = initd.Attach()
	case "prepare-home":
		if len(os.Args) != 5 {
			usage()
		}
		uid, e1 := strconv.Atoi(os.Args[3])
		gid, e2 := strconv.Atoi(os.Args[4])
		if e1 != nil || e2 != nil || uid < 1000 {
			usage()
		}
		err = initd.PrepareHome(os.Args[2], uid, gid)
	case "prepare-user":
		if len(os.Args) != 8 {
			usage()
		}
		uid, e1 := strconv.Atoi(os.Args[4])
		gid, e2 := strconv.Atoi(os.Args[5])
		if e1 != nil || e2 != nil || uid < 1000 {
			usage()
		}
		err = initd.PrepareUser(os.Args[2], os.Args[3], uid, gid, os.Args[6], os.Args[7])
	case "usage":
		if len(os.Args) < 3 || len(os.Args) > 4 || (len(os.Args) == 4 && os.Args[3] != "--walk") {
			usage()
		}
		var n int64
		if n, err = initd.Usage(os.Args[2], len(os.Args) == 4); err == nil {
			fmt.Println(n)
		}
	case "install":
		if len(os.Args) != 3 {
			usage()
		}
		err = install(os.Args[2])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "airlock-init:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: airlock-init run | attach | prepare-home DIR UID GID | install DIR | prepare-user OUT USER UID GID GECOS HOME | usage DIR [--walk]")
	os.Exit(2)
}

func install(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(dir, ".airlock-init.tmp")
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "airlock-init")); err != nil {
		return err
	}
	fmt.Println("installed airlock-init into", dir)
	return nil
}
