// Package kubernetes is the placeholder for the production runtime driver (Arch §4.2). It is out of scope for the
// DinD PoC; every call returns runtime.ErrNotImplemented so the interface stays honest.
package kubernetes

import (
	"context"

	"airlock/internal/core/runtime"
)

// Driver is the Kubernetes runtime driver stub.
type Driver struct{}

var _ runtime.Driver = Driver{}

func (Driver) Name() string                        { return "kubernetes" }
func (Driver) Ping(context.Context) error          { return runtime.ErrNotImplemented }
func (Driver) Start(context.Context, string) error { return runtime.ErrNotImplemented }
func (Driver) Stop(context.Context, string) error  { return runtime.ErrNotImplemented }
func (Driver) Pull(context.Context, string, string, runtime.PullAuth, func(int64, int64)) (runtime.ImageInfo, error) {
	return runtime.ImageInfo{}, runtime.ErrNotImplemented
}
func (Driver) Create(context.Context, runtime.Spec) (string, error) {
	return "", runtime.ErrNotImplemented
}
func (Driver) List(context.Context) ([]runtime.Container, error) {
	return nil, runtime.ErrNotImplemented
}
func (Driver) Inspect(context.Context, string) (*runtime.Container, error) {
	return nil, runtime.ErrNotImplemented
}

// RemoveImage is not implemented: on Kubernetes the kubelet's image garbage collection removes unused images.
func (Driver) RemoveImage(context.Context, string) error { return runtime.ErrNotImplemented }
func (Driver) Exec(context.Context, string, int, []string, []string) (runtime.Stream, error) {
	return nil, runtime.ErrNotImplemented
}
