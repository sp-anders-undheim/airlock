// Package storage defines the StorageDriver interface (Arch §7.1) and its implementations: docker (named volumes,
// soft quota, dev/PoC) and a kubernetes stub (PVCs through CSI, production path).
package storage

import (
	"context"
	"errors"
	"strconv"

	"airlock/internal/core/runtime"
	"airlock/internal/core/runtime/docker"
)

// ErrNotImplemented is returned by stub drivers.
var ErrNotImplemented = errors.New("storage driver: not implemented")

// Volume is one home volume in a pool.
type Volume struct {
	Name        string
	Pool        string
	User        string
	UID, GID    int
	SizeBytes   int64
	HelperImage string // docker only: an already pulled image used to run the ownership helper
}

// Driver provisions volumes in the (single, v1) storage pool.
type Driver interface {
	Name() string
	// Ensure creates the volume if needed and makes it usable by UID/GID. It is idempotent.
	Ensure(ctx context.Context, v Volume) error
	Resize(ctx context.Context, name string, sizeBytes int64) error
	Delete(ctx context.Context, name string) error
	// Usage returns the used bytes of every volume the driver can see.
	Usage(ctx context.Context) (map[string]int64, error)
	// MountSpec returns the runtime mount for a volume.
	MountSpec(name, target string) runtime.Mount
	// HardQuota reports whether the backend enforces the size (false = soft quota measured by the Core).
	HardQuota() bool
}

// DockerVolumes is the docker storage driver: one named volume per user in the DinD daemon.
type DockerVolumes struct {
	RT *docker.Driver
}

func (d *DockerVolumes) Name() string    { return "docker" }
func (d *DockerVolumes) HardQuota() bool { return false }

func (d *DockerVolumes) Ensure(ctx context.Context, v Volume) error {
	labels := map[string]string{runtime.LabelManaged: "true", "airlock.pool": v.Pool, "airlock.user": v.User, "airlock.kind": "home"}
	if err := d.RT.C.VolumeCreate(ctx, v.Name, labels); err != nil {
		return err
	}
	// A new named volume is owned by root. A short-lived root helper with only CAP_CHOWN fixes the owner and
	// mode of the volume root (not recursive).
	return d.RT.RunHelper(ctx, v.HelperImage,
		[]string{"prepare-home", "/h", strconv.Itoa(v.UID), strconv.Itoa(v.GID)},
		[]runtime.Mount{{Type: "volume", Source: v.Name, Target: "/h"}}, []string{"CHOWN"})
}

// Resize is a no-op: docker volumes have soft quotas only; the new size is enforced by the Core's measurements.
func (d *DockerVolumes) Resize(ctx context.Context, name string, sizeBytes int64) error { return nil }

func (d *DockerVolumes) Delete(ctx context.Context, name string) error {
	err := d.RT.C.VolumeRemove(ctx, name)
	if docker.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *DockerVolumes) Usage(ctx context.Context) (map[string]int64, error) {
	return d.RT.C.VolumeUsage(ctx)
}

func (d *DockerVolumes) MountSpec(name, target string) runtime.Mount {
	return runtime.Mount{Type: "volume", Source: name, Target: target}
}

// Kubernetes is the stub for the production storage driver (RWX PVCs in a StorageClass).
type Kubernetes struct{}

func (Kubernetes) Name() string                                    { return "kubernetes" }
func (Kubernetes) HardQuota() bool                                 { return true }
func (Kubernetes) Ensure(context.Context, Volume) error            { return ErrNotImplemented }
func (Kubernetes) Resize(context.Context, string, int64) error     { return ErrNotImplemented }
func (Kubernetes) Delete(context.Context, string) error            { return ErrNotImplemented }
func (Kubernetes) Usage(context.Context) (map[string]int64, error) { return nil, ErrNotImplemented }
func (Kubernetes) MountSpec(name, target string) runtime.Mount {
	return runtime.Mount{Type: "volume", Source: name, Target: target}
}
