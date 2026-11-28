package docker

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"airlock/internal/core/runtime"
)

func fakeDaemon(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return New(sock)
}

func frame(stream byte, p string) []byte {
	h := make([]byte, 8)
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], uint32(len(p)))
	return append(h, p...)
}

func TestPullProgressAndDigest(t *testing.T) {
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/images/create":
			if r.Header.Get("X-Registry-Auth") != "tok" {
				t.Errorf("pull without registry auth")
			}
			if r.URL.Query().Get("fromImage") != "registry:5000/airlock/base" || r.URL.Query().Get("tag") != "1.1" {
				t.Errorf("bad pull query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"status":"Pulling from airlock/base","id":"1.1"}`+"\n")
			io.WriteString(w, `{"status":"Downloading","id":"a","progressDetail":{"current":50,"total":100}}`+"\n")
			io.WriteString(w, `{"status":"Downloading","id":"b","progressDetail":{"current":10,"total":200}}`+"\n")
			io.WriteString(w, `{"status":"Pull complete","id":"a"}`+"\n")
		case r.URL.Path == "/images/registry:5000/airlock/base:1.1/json":
			io.WriteString(w, `{"Id":"sha256:img","RepoDigests":["other@sha256:x","registry:5000/airlock/base@sha256:abc"],"Created":"2026-11-26T10:00:00.5Z","Config":{"Labels":{"airlock.version":"1.1"}}}`)
		default:
			http.NotFound(w, r)
		}
	})
	d := &Driver{C: c, Auth: map[string]string{"registry:5000": "tok"}}
	var last [2]int64
	info, err := d.Pull(context.Background(), "registry:5000/airlock/base", "1.1", func(cur, tot int64) { last = [2]int64{cur, tot} })
	if err != nil {
		t.Fatal(err)
	}
	if info.Digest != "sha256:abc" || info.Version != "1.1" || info.Created.IsZero() {
		t.Fatalf("%+v", info)
	}
	if last != [2]int64{110, 300} {
		t.Fatalf("progress %v", last)
	}
}

func TestPullError(t *testing.T) {
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"error":"manifest unknown"}`+"\n")
	})
	if err := c.ImagePull(context.Background(), "x/y:z", "", nil); err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatal(err)
	}
}

func TestCreateHardening(t *testing.T) {
	var got ContainerConfig
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/containers/create" {
			json.NewDecoder(r.Body).Decode(&got)
			io.WriteString(w, `{"Id":"c1"}`)
			return
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/archive") {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	})
	d := &Driver{C: c, Network: "airlock-sessions", InitPath: "/airlock-init", PIDs: 256}
	_, err := d.Create(context.Background(), runtime.Spec{Name: "s", Image: "img@sha256:1", Username: "alice", UID: 10001, GID: 10001,
		HomeDir: "/home/alice", CPUs: 1.5, MemoryBytes: 2 << 30,
		Mounts: []runtime.Mount{{Type: "volume", Source: "airlock-home-alice", Target: "/home/alice"}}})
	if err == nil {
		t.Fatal("expected passwd setup error (no /etc/passwd in fake daemon)")
	}
	hc := got.HostConfig
	if got.User != "10001:10001" || hc.RestartPolicy.Name != "no" || len(hc.CapDrop) != 1 || hc.CapDrop[0] != "ALL" ||
		hc.SecurityOpt[0] != "no-new-privileges:true" || hc.NanoCPUs != 1_500_000_000 || hc.PidsLimit != 256 ||
		hc.Memory != 2<<30 || hc.Privileged || len(hc.CapAdd) != 0 {
		t.Fatalf("hardening: %+v %+v", got, hc)
	}
	if hc.Mounts[0].Target != "/airlock" || !hc.Mounts[0].ReadOnly || hc.Mounts[1].Source != "airlock-home-alice" || hc.Mounts[1].VolumeOptions == nil || !hc.Mounts[1].VolumeOptions.NoCopy {
		t.Fatalf("mounts: %+v", hc.Mounts)
	}
}

func TestNotFoundAndDistribution(t *testing.T) {
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/distribution/") {
			if r.Header.Get("X-Registry-Auth") == "" {
				t.Error("missing X-Registry-Auth")
			}
			io.WriteString(w, `{"Descriptor":{"digest":"sha256:new"}}`)
			return
		}
		w.WriteHeader(404)
		io.WriteString(w, `{"message":"No such container: x"}`)
	})
	if _, err := c.ContainerInspect(context.Background(), "x"); !IsNotFound(err) || err.Error() != "No such container: x" {
		t.Fatal(err)
	}
	if d, err := c.DistributionDigest(context.Background(), "r/a:latest", RegistryAuth("r", "u", "p")); err != nil || d != "sha256:new" {
		t.Fatal(d, err)
	}
}

func TestExecHijackDemux(t *testing.T) {
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/exec/e1/start" || r.Header.Get("Upgrade") != "tcp" {
			http.NotFound(w, r)
			return
		}
		io.ReadAll(r.Body)
		conn, brw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		conn.Write(frame(1, "hel"))
		conn.Write(frame(2, "oops"))
		conn.Write(frame(1, "lo "))
		line, _ := bufio.NewReader(brw).ReadString('\n')
		conn.Write(frame(1, "echo:"+line))
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.ExecStart(ctx, "e1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Write([]byte("ping\n"))
	s.CloseWrite()
	out, _ := io.ReadAll(s)
	if string(out) != "hello echo:ping\n" || s.Stderr.String() != "oops" {
		t.Fatalf("out=%q err=%q", out, s.Stderr.String())
	}
}

func TestVolumeUsage(t *testing.T) {
	c := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/system/df" || r.URL.Query().Get("type") != "volume" {
			t.Errorf("unexpected %s", r.URL)
		}
		io.WriteString(w, `{"Volumes":[{"Name":"airlock-home-alice","UsageData":{"Size":1234}}]}`)
	})
	m, err := c.VolumeUsage(context.Background())
	if err != nil || m["airlock-home-alice"] != 1234 {
		t.Fatal(m, err)
	}
}

func TestUpsertEntryAndSplitRef(t *testing.T) {
	in := []byte("root:x:0:0:root:/root:/bin/sh\nalice:x:1:1::/x:/bin/sh\nnobody:x:10001:1::/:/bin/false\n")
	out := string(UpsertEntry(in, "alice", 10001, "alice:x:10001:10001::/home/alice:/bin/bash"))
	if out != "root:x:0:0:root:/root:/bin/sh\nalice:x:10001:10001::/home/alice:/bin/bash\n" {
		t.Fatalf("%q", out)
	}
	for ref, want := range map[string][2]string{
		"registry:5000/airlock/base:1.1": {"registry:5000/airlock/base", "1.1"},
		"registry:5000/airlock/base":     {"registry:5000/airlock/base", "latest"},
		"alpine:3":                       {"alpine", "3"},
	} {
		r, tg := SplitRef(ref)
		if r != want[0] || tg != want[1] {
			t.Errorf("%s -> %s %s", ref, r, tg)
		}
	}
}
