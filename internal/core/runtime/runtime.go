// Package runtime defines the RuntimeDriver interface (Arch §4). Since stage E the only implementation is
// kubernetes (one pod per session); the Docker driver was removed (Q49). The interface was reshaped for it in work
// item 10: no Pull (digests, versions and created times come from the Core's registry client; the kubelet pulls),
// Start waits for the pod and reports progress, pull credentials are Secrets managed by the Core (Q55).
package runtime

import (
	"context"
	"errors"
	"io"
)

// ErrNotImplemented is returned for calls a driver does not support (e.g. RemoveImage: kubelet image GC).
var ErrNotImplemented = errors.New("runtime driver: not implemented")

// Mount is a volume for a session. Type "pvc": Source is the PersistentVolumeClaim name.
type Mount struct {
	Type     string
	Source   string
	Target   string
	ReadOnly bool
}

// Spec describes a session (Arch §4: image@digest, uid/gid, cpu, memory, mounts, env, labels).
type Spec struct {
	Name        string
	Image       string // repo@digest or repo:tag
	PullSecret  string // name of the Core-managed pull Secret ("" = anonymous)
	Hostname    string
	Username    string
	DisplayName string
	UID, GID    int
	HomeDir     string
	Mounts      []Mount
	CPUs        float64
	MemoryBytes int64
	Env         []string
	Labels      map[string]string
}

// PullAuth is the pull credential of one registry key, resolved by the Core (zero value: anonymous).
type PullAuth struct {
	ServerAddress string
	Username      string
	Password      string
}

// Anonymous reports a credential-less registry.
func (a PullAuth) Anonymous() bool { return a.Username == "" && a.Password == "" }

// Container is a session pod as found by its labels.
type Container struct {
	ID        string
	Name      string
	Labels    map[string]string
	Running   bool
	OOMKilled bool
	ExitCode  int
	// Lost: the node is unreachable (Ready=Unknown or DisruptionTarget) for longer than the outage grace.
	Lost bool
	Node string
}

// Progress is reported by Start while the pod comes up.
type Progress struct {
	Phase  string // "pulling", "pulled", "starting"
	Detail string
}

// StartError classifies why a session could not start.
type StartError struct {
	Kind string // "pull" | "unschedulable_home" | "unschedulable" | "failed" | "timeout"
	Msg  string
}

func (e *StartError) Error() string { return e.Msg }

// Stream is a bidirectional exec stream.
type Stream interface {
	io.ReadWriteCloser
	CloseWrite() error
}

// Driver creates, runs and lists session pods.
type Driver interface {
	Name() string
	// Ping checks the API and the permissions the driver needs (a clear error lists what is missing).
	Ping(ctx context.Context) error
	// EnsurePullSecret creates or updates the pull Secret of registry key and returns its name ("" if anonymous).
	EnsurePullSecret(ctx context.Context, key string, auth PullAuth) (string, error)
	// PrunePullSecrets deletes pull Secrets of registry keys that are not in keep.
	PrunePullSecrets(ctx context.Context, keep map[string]bool) error
	// Create creates the session (on Kubernetes the pod starts right away) and returns its id.
	Create(ctx context.Context, spec Spec) (string, error)
	// Start waits until the session runs. Errors are *StartError where the cause is known.
	Start(ctx context.Context, id string, progress func(Progress)) error
	// Stop stops and removes the session (sessions never restart, Arch §4).
	Stop(ctx context.Context, id string) error
	List(ctx context.Context) ([]Container, error)
	Inspect(ctx context.Context, id string) (*Container, error)
	// Exec runs cmd in the session as uid. Kubernetes can only exec as the pod's user: another uid is refused.
	Exec(ctx context.Context, id string, uid int, cmd []string) (Stream, error)
	// RemoveImage removes a local image; ErrNotImplemented on Kubernetes (kubelet image garbage collection).
	RemoveImage(ctx context.Context, ref string) error
}

// Label keys put on every session pod.
const (
	LabelManaged    = "airlock.managed"
	LabelUser       = "airlock.user"
	LabelUID        = "airlock.uid"
	LabelSession    = "airlock.session-id"
	LabelNumber     = "airlock.session-number"
	LabelGeneration = "airlock.generation"
	LabelHelper     = "airlock.helper"
	LabelRole       = "airlock.role" // session | prepare-home
)

// IsNotFound is set by drivers to classify "does not exist" errors.
var IsNotFound = func(err error) bool { return false }
