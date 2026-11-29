package docker

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"airlock/internal/core/runtime"
)

// Driver is the Docker runtime driver (DinD in the PoC).
type Driver struct {
	C        *Client
	Network  string // user-defined bridge network for sessions
	InitPath string // daemon-side directory containing the airlock-init binary
	PIDs     int64
	// DNSSearch is set on session containers (Docker's embedded DNS does not forward single-label names).
	DNSSearch []string
}

func authValue(a runtime.PullAuth) string {
	if a.Username == "" && a.Password == "" {
		return ""
	}
	return RegistryAuth(a.ServerAddress, a.Username, a.Password)
}

var _ runtime.Driver = (*Driver)(nil)

func init() { runtime.IsNotFound = IsNotFound }

// NewDriver creates a driver.
func NewDriver(socket, network, initPath string, pids int64) *Driver {
	if pids <= 0 {
		pids = 512
	}
	return &Driver{C: New(socket), Network: network, InitPath: initPath, PIDs: pids}
}

func (d *Driver) Name() string { return "docker" }

func (d *Driver) Ping(ctx context.Context) error { return d.C.Ping(ctx) }

// EnsureNetwork creates the session network if needed.
func (d *Driver) EnsureNetwork(ctx context.Context) error {
	if d.Network == "" || d.Network == "bridge" {
		return nil
	}
	return d.C.NetworkEnsure(ctx, d.Network, map[string]string{runtime.LabelManaged: "true"})
}

func (d *Driver) Pull(ctx context.Context, repo, ref string, auth runtime.PullAuth, progress func(cur, total int64)) (runtime.ImageInfo, error) {
	full := repo + ":" + ref
	if strings.HasPrefix(ref, "sha256:") {
		full = repo + "@" + ref
	}
	if err := d.C.ImagePull(ctx, full, authValue(auth), progress); err != nil {
		return runtime.ImageInfo{}, err
	}
	ii, err := d.C.ImageInspect(ctx, full)
	if err != nil {
		return runtime.ImageInfo{}, err
	}
	info := runtime.ImageInfo{Digest: ii.DigestFor(repo), Version: ii.Config.Labels["airlock.version"]}
	if strings.HasPrefix(ref, "sha256:") && info.Digest == "" {
		info.Digest = ref
	}
	if t, err := time.Parse(time.RFC3339Nano, ii.Created); err == nil {
		info.Created = t
	}
	return info, nil
}

func (d *Driver) Create(ctx context.Context, s runtime.Spec) (string, error) {
	mounts := []Mount{{Type: "bind", Source: d.InitPath, Target: "/airlock", ReadOnly: true}}
	for _, m := range s.Mounts {
		mt := Mount{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly}
		if m.Type == "volume" {
			mt.VolumeOptions = &VolumeOptions{NoCopy: true}
		}
		mounts = append(mounts, mt)
	}
	no := false
	cfg := &ContainerConfig{
		Hostname:   s.Hostname,
		User:       fmt.Sprintf("%d:%d", s.UID, s.GID),
		Env:        s.Env,
		Entrypoint: []string{"/airlock/airlock-init"},
		Cmd:        []string{"run"},
		Image:      s.Image,
		WorkingDir: s.HomeDir,
		Labels:     s.Labels,
		StopSignal: "SIGTERM",
		HostConfig: HostConfig{
			NetworkMode:   d.Network,
			RestartPolicy: RestartPolicy{Name: "no"},
			CapDrop:       []string{"ALL"},
			SecurityOpt:   []string{"no-new-privileges:true"},
			NanoCPUs:      int64(s.CPUs * 1e9),
			Memory:        s.MemoryBytes,
			MemorySwap:    s.MemoryBytes,
			PidsLimit:     d.PIDs,
			Mounts:        mounts,
			Init:          &no,
			DNSSearch:     d.DNSSearch,
			DNSOptions:    dnsOptions(d.DNSSearch),
		},
	}
	id, err := d.C.ContainerCreate(ctx, s.Name, cfg)
	if err != nil {
		return "", err
	}
	if err := d.setupUser(ctx, id, s); err != nil {
		_ = d.C.ContainerRemove(context.WithoutCancel(ctx), id)
		return "", fmt.Errorf("set up user: %w", err)
	}
	return id, nil
}

// dnsOptions: Docker writes ndots:0 into containers' resolv.conf, which makes musl (Alpine) ignore the search
// domain for short names; ndots:1 restores the usual behaviour.
func dnsOptions(search []string) []string {
	if len(search) == 0 {
		return nil
	}
	return []string{"ndots:1"}
}

// setupUser writes the passwd and group entries through the archive API before the container starts
// (image contract C2: Airlock creates the passwd entry for the injected UID).
func (d *Driver) setupUser(ctx context.Context, id string, s runtime.Spec) error {
	shell := "/bin/sh"
	if rc, err := d.C.CopyFrom(ctx, id, "/bin/bash"); err == nil {
		rc.Close()
		shell = "/bin/bash"
	}
	passwd, err := d.readFile(ctx, id, "/etc/passwd")
	if err != nil {
		return err
	}
	group, err := d.readFile(ctx, id, "/etc/group")
	if err != nil {
		group = nil
	}
	gecos := strings.NewReplacer(":", " ", "\n", " ").Replace(s.DisplayName)
	passwd = UpsertEntry(passwd, s.Username, s.UID, fmt.Sprintf("%s:x:%d:%d:%s:%s:%s", s.Username, s.UID, s.GID, gecos, s.HomeDir, shell))
	group = UpsertEntry(group, s.Username, s.GID, fmt.Sprintf("%s:x:%d:", s.Username, s.GID))
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, data := range map[string][]byte{"passwd": passwd, "group": group} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return d.C.CopyTo(ctx, id, "/etc", &buf)
}

func (d *Driver) readFile(ctx context.Context, id, path string) ([]byte, error) {
	rc, err := d.C.CopyFrom(ctx, id, path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	for {
		h, err := tr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("%s not found in archive", path)
			}
			return nil, err
		}
		if h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 4<<20))
		}
	}
}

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

// RemoveImage removes a local image reference (not forced: the daemon refuses while a container uses the image).
func (d *Driver) RemoveImage(ctx context.Context, ref string) error {
	if err := d.C.ImageRemove(ctx, ref); err != nil && !IsNotFound(err) {
		return err
	}
	return nil
}

func (d *Driver) Start(ctx context.Context, id string) error { return d.C.ContainerStart(ctx, id) }

func (d *Driver) Stop(ctx context.Context, id string) error {
	if err := d.C.ContainerStop(ctx, id, 5); err != nil && !IsNotFound(err) {
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != 304 {
			// fall through to the forced remove
		}
	}
	if err := d.C.ContainerRemove(ctx, id); err != nil && !IsNotFound(err) {
		return err
	}
	return nil
}

func (d *Driver) List(ctx context.Context) ([]runtime.Container, error) {
	cs, err := d.C.ContainerList(ctx, runtime.LabelManaged+"=true")
	if err != nil {
		return nil, err
	}
	var out []runtime.Container
	for _, c := range cs {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, runtime.Container{ID: c.ID, Name: name, Labels: c.Labels, Running: c.State == "running"})
	}
	return out, nil
}

func (d *Driver) Inspect(ctx context.Context, id string) (*runtime.Container, error) {
	ci, err := d.C.ContainerInspect(ctx, id)
	if err != nil {
		return nil, err
	}
	return &runtime.Container{ID: ci.ID, Name: strings.TrimPrefix(ci.Name, "/"), Labels: ci.Config.Labels,
		Running: ci.State.Running, OOMKilled: ci.State.OOMKilled, ExitCode: ci.State.ExitCode}, nil
}

func (d *Driver) Exec(ctx context.Context, id string, uid int, cmd, env []string) (runtime.Stream, error) {
	execID, err := d.C.ExecCreate(ctx, id, fmt.Sprintf("%d:%d", uid, uid), cmd, env)
	if err != nil {
		return nil, err
	}
	return d.C.ExecStart(ctx, execID)
}

// RunHelper runs a short-lived root container (used by the docker storage driver to fix home ownership).
// It gets only the capabilities in capAdd, no network, and is removed afterwards.
func (d *Driver) RunHelper(ctx context.Context, image string, cmd []string, mounts []runtime.Mount, capAdd []string) error {
	ms := []Mount{{Type: "bind", Source: d.InitPath, Target: "/airlock", ReadOnly: true}}
	for _, m := range mounts {
		ms = append(ms, Mount{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	cfg := &ContainerConfig{
		User:       "0:0",
		Entrypoint: []string{"/airlock/airlock-init"},
		Cmd:        cmd,
		Image:      image,
		Labels:     map[string]string{runtime.LabelHelper: "true"},
		HostConfig: HostConfig{
			NetworkMode:   "none",
			RestartPolicy: RestartPolicy{Name: "no"},
			CapDrop:       []string{"ALL"},
			CapAdd:        capAdd,
			SecurityOpt:   []string{"no-new-privileges:true"},
			Mounts:        ms,
			PidsLimit:     16,
			Memory:        64 << 20,
		},
	}
	id, err := d.C.ContainerCreate(ctx, "", cfg)
	if err != nil {
		return err
	}
	defer d.C.ContainerRemove(context.WithoutCancel(ctx), id)
	wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	type res struct {
		code int
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		code, err := d.C.ContainerWait(wctx, id)
		ch <- res{code, err}
	}()
	time.Sleep(50 * time.Millisecond)
	if err := d.C.ContainerStart(ctx, id); err != nil {
		return err
	}
	r := <-ch
	if r.err != nil {
		return r.err
	}
	if r.code != 0 {
		return fmt.Errorf("helper exited with code %d", r.code)
	}
	return nil
}
