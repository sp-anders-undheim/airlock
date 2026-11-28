// Package docker is Airlock's own minimal Docker Engine API client (REST over a Unix socket, no SDK), including
// hijacked exec streams. Only the Core imports it.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client talks to one Docker daemon.
type Client struct {
	socket string
	http   *http.Client
}

// NotFoundError is returned for 404 answers.
type NotFoundError struct{ Msg string }

func (e *NotFoundError) Error() string { return e.Msg }

// IsNotFound reports whether err is a 404 from the daemon.
func IsNotFound(err error) bool {
	var nf *NotFoundError
	return errors.As(err, &nf)
}

// APIError is any other non-2xx answer.
type APIError struct {
	Status int
	Msg    string
}

func (e *APIError) Error() string { return fmt.Sprintf("docker: %d: %s", e.Status, e.Msg) }

// New creates a client for a Unix socket path.
func New(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:    10,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{socket: socket, http: &http.Client{Transport: tr}}
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body io.Reader, hdr http.Header) (*http.Response, error) {
	u := "http://docker" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotModified {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		var m struct {
			Message string `json:"message"`
		}
		msg := strings.TrimSpace(string(b))
		if json.Unmarshal(b, &m) == nil && m.Message != "" {
			msg = m.Message
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil, &NotFoundError{Msg: msg}
		}
		return nil, &APIError{Status: resp.StatusCode, Msg: msg}
	}
	return resp, nil
}

func (c *Client) jsonCall(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	resp, err := c.do(ctx, method, path, q, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotModified {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// Ping checks the daemon.
func (c *Client) Ping(ctx context.Context) error {
	return c.jsonCall(ctx, http.MethodGet, "/_ping", nil, nil, nil)
}

// PullEvent is one line of the pull progress stream.
type PullEvent struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Error          string `json:"error"`
	ProgressDetail struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
}

// RegistryAuth encodes credentials for the X-Registry-Auth header.
func RegistryAuth(server, user, password string) string {
	b, _ := json.Marshal(map[string]string{"username": user, "password": password, "serveraddress": server})
	return base64.URLEncoding.EncodeToString(b)
}

func authHeader(auth string) http.Header {
	if auth == "" {
		return nil
	}
	return http.Header{"X-Registry-Auth": {auth}}
}

// ImagePull pulls repo:tag (or repo@digest when ref contains '@'). progress receives aggregated byte counts.
// auth is an X-Registry-Auth value ("" for anonymous pulls).
func (c *Client) ImagePull(ctx context.Context, ref, auth string, progress func(current, total int64)) error {
	q := url.Values{}
	if i := strings.Index(ref, "@"); i >= 0 {
		q.Set("fromImage", ref)
	} else {
		repo, tag := SplitRef(ref)
		q.Set("fromImage", repo)
		q.Set("tag", tag)
	}
	resp, err := c.do(ctx, http.MethodPost, "/images/create", q, nil, authHeader(auth))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	type layer struct{ cur, tot int64 }
	layers := map[string]*layer{}
	var order []string
	dec := json.NewDecoder(resp.Body)
	for {
		var ev PullEvent
		if err := dec.Decode(&ev); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if ev.Error != "" {
			return errors.New(ev.Error)
		}
		if ev.ID == "" || progress == nil {
			continue
		}
		l, ok := layers[ev.ID]
		if !ok {
			l = &layer{}
			layers[ev.ID] = l
			order = append(order, ev.ID)
		}
		switch {
		case ev.Status == "Downloading" && ev.ProgressDetail.Total > 0:
			l.cur, l.tot = ev.ProgressDetail.Current, ev.ProgressDetail.Total
		case strings.HasPrefix(ev.Status, "Download complete") || strings.HasPrefix(ev.Status, "Pull complete") ||
			strings.HasPrefix(ev.Status, "Already exists"):
			if l.tot > 0 {
				l.cur = l.tot
			}
		}
		var cur, tot int64
		for _, id := range order {
			cur += layers[id].cur
			tot += layers[id].tot
		}
		progress(cur, tot)
	}
}

// SplitRef splits "repo:tag" (the registry port is not mistaken for a tag). The tag defaults to latest.
func SplitRef(ref string) (repo, tag string) {
	slash := strings.LastIndex(ref, "/")
	colon := strings.LastIndex(ref, ":")
	if colon > slash {
		return ref[:colon], ref[colon+1:]
	}
	return ref, "latest"
}

// ImageInfo is the subset of image inspect that Airlock uses.
type ImageInfo struct {
	ID          string   `json:"Id"`
	RepoDigests []string `json:"RepoDigests"`
	Created     string   `json:"Created"`
	Config      struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

// DigestFor returns the digest recorded for repo, or "".
func (i *ImageInfo) DigestFor(repo string) string {
	for _, d := range i.RepoDigests {
		if at := strings.Index(d, "@"); at > 0 && d[:at] == repo {
			return d[at+1:]
		}
	}
	return ""
}

// ImageInspect inspects a local image by reference or ID.
func (c *Client) ImageInspect(ctx context.Context, ref string) (*ImageInfo, error) {
	var out ImageInfo
	if err := c.jsonCall(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ImageRemove removes a local image reference (not forced).
func (c *Client) ImageRemove(ctx context.Context, ref string) error {
	return c.jsonCall(ctx, http.MethodDelete, "/images/"+ref, nil, nil, nil)
}

// DistributionDigest asks the registry (through the daemon) for the current manifest digest of ref.
func (c *Client) DistributionDigest(ctx context.Context, ref, auth string) (string, error) {
	var out struct {
		Descriptor struct {
			Digest string `json:"digest"`
		} `json:"Descriptor"`
	}
	resp, err := c.do(ctx, http.MethodGet, "/distribution/"+ref+"/json", nil, nil, authHeader(auth))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Descriptor.Digest, nil
}

// ContainerConfig is the create body (subset).
type ContainerConfig struct {
	Hostname         string            `json:"Hostname,omitempty"`
	User             string            `json:"User,omitempty"`
	Env              []string          `json:"Env,omitempty"`
	Cmd              []string          `json:"Cmd,omitempty"`
	Entrypoint       []string          `json:"Entrypoint"`
	Image            string            `json:"Image"`
	WorkingDir       string            `json:"WorkingDir,omitempty"`
	Labels           map[string]string `json:"Labels,omitempty"`
	Tty              bool              `json:"Tty"`
	OpenStdin        bool              `json:"OpenStdin"`
	StopSignal       string            `json:"StopSignal,omitempty"`
	HostConfig       HostConfig        `json:"HostConfig"`
	NetworkingConfig *NetworkingConfig `json:"NetworkingConfig,omitempty"`
}

// HostConfig is the subset of host configuration Airlock sets.
type HostConfig struct {
	NetworkMode    string            `json:"NetworkMode,omitempty"`
	RestartPolicy  RestartPolicy     `json:"RestartPolicy"`
	CapDrop        []string          `json:"CapDrop,omitempty"`
	CapAdd         []string          `json:"CapAdd,omitempty"`
	SecurityOpt    []string          `json:"SecurityOpt,omitempty"`
	NanoCPUs       int64             `json:"NanoCpus,omitempty"`
	Memory         int64             `json:"Memory,omitempty"`
	MemorySwap     int64             `json:"MemorySwap,omitempty"`
	PidsLimit      int64             `json:"PidsLimit,omitempty"`
	Mounts         []Mount           `json:"Mounts,omitempty"`
	ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
	Tmpfs          map[string]string `json:"Tmpfs,omitempty"`
	AutoRemove     bool              `json:"AutoRemove"`
	Init           *bool             `json:"Init,omitempty"`
	Privileged     bool              `json:"Privileged"`
	DNSSearch      []string          `json:"DnsSearch,omitempty"`
	DNSOptions     []string          `json:"DnsOptions,omitempty"`
}

// RestartPolicy for containers; Airlock always uses "no".
type RestartPolicy struct {
	Name string `json:"Name"`
}

// Mount is a volume or bind mount.
type Mount struct {
	Type          string         `json:"Type"`
	Source        string         `json:"Source"`
	Target        string         `json:"Target"`
	ReadOnly      bool           `json:"ReadOnly"`
	VolumeOptions *VolumeOptions `json:"VolumeOptions,omitempty"`
}

// VolumeOptions for volume mounts.
type VolumeOptions struct {
	// NoCopy disables Docker's copy-up, which would otherwise copy the (root-owned) mountpoint's ownership onto
	// an empty volume the first time it is mounted.
	NoCopy bool `json:"NoCopy"`
}

// NetworkingConfig selects networks at create time.
type NetworkingConfig struct {
	EndpointsConfig map[string]struct{} `json:"EndpointsConfig"`
}

// ContainerCreate creates a container and returns its ID.
func (c *Client) ContainerCreate(ctx context.Context, name string, cfg *ContainerConfig) (string, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.jsonCall(ctx, http.MethodPost, "/containers/create", q, cfg, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// ContainerStart starts a container.
func (c *Client) ContainerStart(ctx context.Context, id string) error {
	return c.jsonCall(ctx, http.MethodPost, "/containers/"+id+"/start", nil, nil, nil)
}

// ContainerStop stops a container with a timeout in seconds. A stopped container is not an error.
func (c *Client) ContainerStop(ctx context.Context, id string, timeoutSec int) error {
	q := url.Values{"t": {fmt.Sprint(timeoutSec)}}
	return c.jsonCall(ctx, http.MethodPost, "/containers/"+id+"/stop", q, nil, nil)
}

// ContainerRemove force-removes a container (anonymous volumes too; named volumes are untouched).
func (c *Client) ContainerRemove(ctx context.Context, id string) error {
	q := url.Values{"force": {"true"}, "v": {"true"}}
	return c.jsonCall(ctx, http.MethodDelete, "/containers/"+id, q, nil, nil)
}

// ContainerWait waits until the container stops and returns its exit code.
func (c *Client) ContainerWait(ctx context.Context, id string) (int, error) {
	var out struct {
		StatusCode int `json:"StatusCode"`
		Error      *struct {
			Message string `json:"Message"`
		} `json:"Error"`
	}
	if err := c.jsonCall(ctx, http.MethodPost, "/containers/"+id+"/wait", url.Values{"condition": {"next-exit"}}, nil, &out); err != nil {
		return -1, err
	}
	if out.Error != nil && out.Error.Message != "" {
		return out.StatusCode, errors.New(out.Error.Message)
	}
	return out.StatusCode, nil
}

// ContainerState is the subset of inspect state Airlock needs.
type ContainerState struct {
	Status     string `json:"Status"`
	Running    bool   `json:"Running"`
	OOMKilled  bool   `json:"OOMKilled"`
	ExitCode   int    `json:"ExitCode"`
	StartedAt  string `json:"StartedAt"`
	FinishedAt string `json:"FinishedAt"`
}

// ContainerInfo is the subset of inspect output Airlock needs.
type ContainerInfo struct {
	ID     string         `json:"Id"`
	Name   string         `json:"Name"`
	State  ContainerState `json:"State"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

// ContainerInspect inspects a container.
func (c *Client) ContainerInspect(ctx context.Context, id string) (*ContainerInfo, error) {
	var out ContainerInfo
	if err := c.jsonCall(ctx, http.MethodGet, "/containers/"+id+"/json", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ContainerSummary is one entry of the container list.
type ContainerSummary struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Labels map[string]string `json:"Labels"`
}

// ContainerList lists all containers (running or not) that carry label (key or key=value).
func (c *Client) ContainerList(ctx context.Context, label string) ([]ContainerSummary, error) {
	f, _ := json.Marshal(map[string][]string{"label": {label}})
	var out []ContainerSummary
	err := c.jsonCall(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"true"}, "filters": {string(f)}}, nil, &out)
	return out, err
}

// CopyFrom returns a tar stream of path inside the container.
func (c *Client) CopyFrom(ctx context.Context, id, path string) (io.ReadCloser, error) {
	resp, err := c.do(ctx, http.MethodGet, "/containers/"+id+"/archive", url.Values{"path": {path}}, nil, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// CopyTo extracts a tar stream into dir inside the container (works on created, not yet started containers).
func (c *Client) CopyTo(ctx context.Context, id, dir string, tarStream io.Reader) error {
	hdr := http.Header{"Content-Type": {"application/x-tar"}}
	resp, err := c.do(ctx, http.MethodPut, "/containers/"+id+"/archive", url.Values{"path": {dir}}, tarStream, hdr)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// ExecCreate creates an exec instance.
func (c *Client) ExecCreate(ctx context.Context, id, user string, cmd []string, env []string) (string, error) {
	body := map[string]any{
		"AttachStdin": true, "AttachStdout": true, "AttachStderr": true, "Tty": false,
		"Cmd": cmd, "User": user, "Env": env,
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.jsonCall(ctx, http.MethodPost, "/containers/"+id+"/exec", nil, body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// ExecInspect returns whether the exec is running and its exit code.
func (c *Client) ExecInspect(ctx context.Context, execID string) (running bool, exitCode int, err error) {
	var out struct {
		Running  bool `json:"Running"`
		ExitCode int  `json:"ExitCode"`
	}
	err = c.jsonCall(ctx, http.MethodGet, "/exec/"+execID+"/json", nil, nil, &out)
	return out.Running, out.ExitCode, err
}

// Stream is a hijacked, bidirectional exec stream. Read returns demultiplexed stdout; stderr goes to Stderr.
type Stream struct {
	conn   net.Conn
	demux  *Demux
	once   sync.Once
	Stderr *bytes.Buffer
}

func (s *Stream) Read(p []byte) (int, error)  { return s.demux.Read(p) }
func (s *Stream) Write(p []byte) (int, error) { return s.conn.Write(p) }

// CloseWrite half-closes stdin.
func (s *Stream) CloseWrite() error {
	if cw, ok := s.conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// Close closes the stream.
func (s *Stream) Close() error {
	var err error
	s.once.Do(func() { err = s.conn.Close() })
	return err
}

// ExecStart starts an exec and hijacks the connection.
func (c *Client) ExecStart(ctx context.Context, execID string) (*Stream, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.socket)
	if err != nil {
		return nil, err
	}
	body := `{"Detach":false,"Tty":false}`
	req := "POST /exec/" + execID + "/start HTTP/1.1\r\nHost: docker\r\nContent-Type: application/json\r\n" +
		"Connection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: " + fmt.Sprint(len(body)) + "\r\n\r\n" + body
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodPost})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		conn.Close()
		return nil, &APIError{Status: resp.StatusCode, Msg: strings.TrimSpace(string(b))}
	}
	_ = conn.SetDeadline(time.Time{})
	s := &Stream{conn: &bufferedConn{Conn: conn, r: br}, Stderr: &bytes.Buffer{}}
	s.demux = NewDemux(s.conn, s.Stderr)
	return s, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (b *bufferedConn) CloseWrite() error {
	if cw, ok := b.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// Demux strips Docker's 8-byte stream headers (non-TTY attach/exec) and returns stdout; stderr is copied to errW.
type Demux struct {
	r         io.Reader
	errW      io.Writer
	remaining int
	stream    byte
	errMu     sync.Mutex
}

// NewDemux creates a demultiplexer.
func NewDemux(r io.Reader, errW io.Writer) *Demux { return &Demux{r: r, errW: errW} }

func (d *Demux) Read(p []byte) (int, error) {
	for {
		if d.remaining == 0 {
			var h [8]byte
			if _, err := io.ReadFull(d.r, h[:]); err != nil {
				return 0, err
			}
			d.stream = h[0]
			d.remaining = int(binary.BigEndian.Uint32(h[4:]))
			continue
		}
		if d.stream == 2 {
			buf := make([]byte, min(d.remaining, 4096))
			n, err := d.r.Read(buf)
			d.remaining -= n
			if d.errW != nil && n > 0 {
				d.errMu.Lock()
				if b, ok := d.errW.(*bytes.Buffer); !ok || b.Len() < 64<<10 {
					d.errW.Write(buf[:n])
				}
				d.errMu.Unlock()
			}
			if err != nil {
				return 0, err
			}
			continue
		}
		if len(p) > d.remaining {
			p = p[:d.remaining]
		}
		n, err := d.r.Read(p)
		d.remaining -= n
		return n, err
	}
}

// VolumeCreate creates (or returns the existing) named volume.
func (c *Client) VolumeCreate(ctx context.Context, name string, labels map[string]string) error {
	return c.jsonCall(ctx, http.MethodPost, "/volumes/create", nil, map[string]any{"Name": name, "Labels": labels}, nil)
}

// VolumeRemove removes a named volume.
func (c *Client) VolumeRemove(ctx context.Context, name string) error {
	return c.jsonCall(ctx, http.MethodDelete, "/volumes/"+name, nil, nil, nil)
}

// VolumeExists reports whether a named volume exists.
func (c *Client) VolumeExists(ctx context.Context, name string) (bool, error) {
	err := c.jsonCall(ctx, http.MethodGet, "/volumes/"+name, nil, nil, nil)
	if IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// VolumeUsage returns the size in bytes of every volume, measured by the daemon (/system/df).
func (c *Client) VolumeUsage(ctx context.Context) (map[string]int64, error) {
	var out struct {
		Volumes []struct {
			Name      string `json:"Name"`
			UsageData struct {
				Size int64 `json:"Size"`
			} `json:"UsageData"`
		} `json:"Volumes"`
	}
	if err := c.jsonCall(ctx, http.MethodGet, "/system/df", url.Values{"type": {"volume"}}, nil, &out); err != nil {
		return nil, err
	}
	m := map[string]int64{}
	for _, v := range out.Volumes {
		m[v.Name] = v.UsageData.Size
	}
	return m, nil
}

// NetworkEnsure creates a bridge network if it does not exist.
func (c *Client) NetworkEnsure(ctx context.Context, name string, labels map[string]string) error {
	err := c.jsonCall(ctx, http.MethodGet, "/networks/"+name, nil, nil, nil)
	if err == nil {
		return nil
	}
	if !IsNotFound(err) {
		return err
	}
	return c.jsonCall(ctx, http.MethodPost, "/networks/create", nil, map[string]any{
		"Name": name, "Driver": "bridge", "Labels": labels, "CheckDuplicate": true,
	}, nil)
}
