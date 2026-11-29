// Package runtime defines the RuntimeDriver interface (Arch §4). Implementations: docker (DinD, dev/PoC) and a
// kubernetes stub (production path, not implemented in v1).
package runtime

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotImplemented is returned by drivers that are not built yet.
var ErrNotImplemented = errors.New("runtime driver: not implemented")

// Mount is a volume or bind mount for a session.
type Mount struct {
	Type     string // volume | bind
	Source   string
	Target   string
	ReadOnly bool
}

// Spec describes a session container (Arch §4: image@digest, uid/gid, cpu, memory, mounts, env, labels).
type Spec struct {
	Name        string
	Image       string // repo@digest or repo:tag
	Hostname    string
	Username    string
	DisplayName string
	UID, GID    int
	HomeDir     string
	Mounts      []Mount
	CPUs        float64
	MemoryBytes int64
	PIDs        int64
	Env         []string
	Labels      map[string]string
}

// ImageInfo is what Airlock records about a pulled image.
type ImageInfo struct {
	Digest  string
	Version string // label airlock.version
	Created time.Time
}

// PullAuth is the pull credential of one registry key, resolved by the Core per pull (zero value: anonymous).
type PullAuth struct {
	ServerAddress string
	Username      string
	Password      string
}

// Container is a session container as found by its labels.
type Container struct {
	ID        string
	Name      string
	Labels    map[string]string
	Running   bool
	OOMKilled bool
	ExitCode  int
}

// Stream is a bidirectional exec stream.
type Stream interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// Driver creates, runs and lists session containers.
type Driver interface {
	Name() string
	Ping(ctx context.Context) error
	// Pull pulls repo:tag, or repo@digest when ref starts with "sha256:", with the credential of the image's
	// registry key. Digest checks without pulling use the Core's registry client, not the runtime.
	Pull(ctx context.Context, repo, ref string, auth PullAuth, progress func(cur, total int64)) (ImageInfo, error)
	// Create creates the container and sets up the user (passwd entry), without starting it.
	Create(ctx context.Context, spec Spec) (string, error)
	Start(ctx context.Context, id string) error
	// Stop stops and removes the container (sessions never restart, Arch §4).
	Stop(ctx context.Context, id string) error
	List(ctx context.Context) ([]Container, error)
	Inspect(ctx context.Context, id string) (*Container, error)
	Exec(ctx context.Context, id string, uid int, cmd, env []string) (Stream, error)
	// RemoveImage removes a local image reference (repo:tag or repo@digest) without force, for the end-of-life
	// cleanup. A missing reference is not an error; an image a container still uses is refused by the runtime.
	RemoveImage(ctx context.Context, ref string) error
}

// Label keys put on every session container.
const (
	LabelManaged    = "airlock.managed"
	LabelUser       = "airlock.user"
	LabelSession    = "airlock.session-id"
	LabelNumber     = "airlock.session-number"
	LabelGeneration = "airlock.generation"
	LabelHelper     = "airlock.helper"
)

// IsNotFound is set by drivers to classify "container/image does not exist" errors.
var IsNotFound = func(err error) bool { return false }
