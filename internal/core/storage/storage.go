// Package storage defines the StorageDriver interface (Arch §7.1) and its only implementation since stage E:
// kubernetes (one PVC per user in the pool's StorageClass; the docker driver was removed, Q49).
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"airlock/internal/core/kube"
	"airlock/internal/core/runtime"
)

// Volume is one home volume in a pool.
type Volume struct {
	Name      string
	Pool      string
	User      string
	UID, GID  int
	SizeBytes int64
}

// Driver provisions volumes in the (single, v1) storage pool.
type Driver interface {
	Name() string
	// Ensure creates the volume if needed and makes it usable by UID/GID (once). It is idempotent and cheap when
	// the volume is ready, so it runs on every session start.
	Ensure(ctx context.Context, v Volume) error
	Resize(ctx context.Context, name string, sizeBytes int64) error
	Delete(ctx context.Context, name string) error
	// Usage returns the used bytes of the volumes it could measure now. A volume missing from the map was not
	// measured (e.g. no running session); its last value stays.
	Usage(ctx context.Context) (map[string]int64, error)
	// MountSpec returns the runtime mount for a volume.
	MountSpec(name, target string) runtime.Mount
	// HardQuota reports whether the backend enforces the size (false = soft quota measured by the Core).
	HardQuota() bool
}

// VolumeName is the home PVC name of a UID (Q52: named by UID, not by username).
func VolumeName(uid int) string { return "home-u" + strconv.Itoa(uid) }

// ErrShrink: PVCs can't shrink.
var ErrShrink = errors.New("a home volume can't be made smaller than it is")

// Kubernetes is the kubernetes storage driver.
type Kubernetes struct {
	C            *kube.Client
	Namespace    string
	StorageClass string // "" = the cluster default
	AccessMode   string // ReadWriteOnce | ReadWriteMany
	Hard         bool
	HelperImage  string // airlock-init image (prepare-home helper)
	// Scheduling of the helper pod: it binds WaitForFirstConsumer volumes, so it must land where sessions run.
	NodeSelector   map[string]string
	Tolerations    []kube.Toleration
	ServiceAccount string
	// Audit is called once per prepared volume (optional).
	Audit func(ctx context.Context, user string, data map[string]any)
	// HelperTimeout bounds one prepare-home run (provisioning + image pull + chown); default 3 minutes.
	HelperTimeout time.Duration
}

var _ Driver = (*Kubernetes)(nil)

func (k *Kubernetes) Name() string    { return "kubernetes" }
func (k *Kubernetes) HardQuota() bool { return k.Hard }

func (k *Kubernetes) MountSpec(name, target string) runtime.Mount {
	return runtime.Mount{Type: "pvc", Source: name, Target: target}
}

func (k *Kubernetes) pvcPath(name string) string {
	p := "/api/v1/namespaces/" + url.PathEscape(k.Namespace) + "/persistentvolumeclaims"
	if name != "" {
		p += "/" + url.PathEscape(name)
	}
	return p
}

func (k *Kubernetes) podsPath() string {
	return "/api/v1/namespaces/" + url.PathEscape(k.Namespace) + "/pods"
}

const annPrepared = "airlock.prepared"

// BuildPVC is the home PVC of a volume.
func (k *Kubernetes) BuildPVC(v Volume) kube.PVC {
	mode := k.AccessMode
	if mode == "" {
		mode = "ReadWriteOnce"
	}
	pvc := kube.PVC{APIVersion: "v1", Kind: "PersistentVolumeClaim",
		Metadata: kube.ObjectMeta{Name: v.Name, Namespace: k.Namespace, Labels: map[string]string{
			runtime.LabelManaged: "true", runtime.LabelUser: v.User, runtime.LabelUID: strconv.Itoa(v.UID),
			"airlock.pool": v.Pool, "airlock.kind": "home"}},
		Spec: kube.PVCSpec{AccessModes: []string{mode},
			Resources: kube.Resources{Requests: map[string]string{"storage": strconv.FormatInt(v.SizeBytes, 10)}}}}
	if k.StorageClass != "" {
		pvc.Spec.StorageClassName = &k.StorageClass
	}
	return pvc
}

// HelperPod is the prepare-home pod (Q52): fixed image and command, root with only CHOWN, no token, no network
// (label airlock.helper selects a deny-all NetworkPolicy), changes only the volume root.
func (k *Kubernetes) HelperPod(v Volume) kube.Pod {
	t, f, root := true, false, int64(0)
	deadline, grace := int64(120), int64(0)
	return kube.Pod{APIVersion: "v1", Kind: "Pod",
		Metadata: kube.ObjectMeta{Name: "prepare-" + v.Name, Namespace: k.Namespace, Labels: map[string]string{
			runtime.LabelManaged: "true", runtime.LabelHelper: "true", runtime.LabelRole: "prepare-home",
			runtime.LabelUID: strconv.Itoa(v.UID), runtime.LabelUser: v.User}},
		Spec: kube.PodSpec{
			RestartPolicy: "Never", ActiveDeadlineSeconds: &deadline, TerminationGracePeriodSeconds: &grace,
			AutomountServiceAccountToken: &f, EnableServiceLinks: &f, ServiceAccountName: k.ServiceAccount,
			NodeSelector: k.NodeSelector, Tolerations: k.Tolerations,
			SecurityContext: &kube.PodSecurityContext{RunAsUser: &root, RunAsGroup: &root, RunAsNonRoot: &f,
				SeccompProfile: &kube.SeccompProfile{Type: "RuntimeDefault"}},
			Volumes: []kube.Volume{{Name: "home", PersistentVolumeClaim: &kube.PVCSource{ClaimName: v.Name}}},
			Containers: []kube.Container{{Name: "prepare-home", Image: k.HelperImage, ImagePullPolicy: "IfNotPresent",
				Command:      []string{"/airlock-init", "prepare-home", "/h", strconv.Itoa(v.UID), strconv.Itoa(v.GID)},
				VolumeMounts: []kube.VolumeMount{{Name: "home", MountPath: "/h"}},
				Resources: &kube.Resources{Requests: map[string]string{"cpu": "10m", "memory": "16Mi"},
					Limits: map[string]string{"cpu": "200m", "memory": "32Mi", "ephemeral-storage": "16Mi"}},
				SecurityContext: &kube.SecurityContext{RunAsUser: &root, AllowPrivilegeEscalation: &f, ReadOnlyRootFilesystem: &t,
					Capabilities: &kube.Capabilities{Drop: []string{"ALL"}, Add: []string{"CHOWN"}}}}},
		}}
}

func (k *Kubernetes) Ensure(ctx context.Context, v Volume) error {
	if v.Name == "" {
		v.Name = VolumeName(v.UID)
	}
	var pvc kube.PVC
	err := k.C.Do(ctx, http.MethodGet, k.pvcPath(v.Name), nil, nil, &pvc)
	if kube.IsNotFound(err) {
		want := k.BuildPVC(v)
		if err := k.C.Do(ctx, http.MethodPost, k.pvcPath(""), nil, want, &pvc); err != nil && !kube.IsAlreadyExists(err) {
			return fmt.Errorf("create home volume: %w", err)
		}
	} else if err != nil {
		return err
	}
	if pvc.Metadata.Annotations[annPrepared] == "true" {
		return nil
	}
	if err := k.runHelper(ctx, v); err != nil {
		return fmt.Errorf("prepare home: %w", err)
	}
	if err := k.C.Patch(ctx, k.pvcPath(v.Name), map[string]any{"metadata": map[string]any{"annotations": map[string]string{annPrepared: "true"}}}, nil); err != nil {
		return err
	}
	if k.Audit != nil {
		k.Audit(ctx, v.User, map[string]any{"volume": v.Name, "pool": v.Pool, "helper": "prepare-home"})
	}
	return nil
}

func (k *Kubernetes) runHelper(ctx context.Context, v Volume) error {
	pod := k.HelperPod(v)
	name := pod.Metadata.Name
	path := k.podsPath() + "/" + url.PathEscape(name)
	del := func() {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = k.C.Do(dctx, http.MethodDelete, path, url.Values{"gracePeriodSeconds": {"0"}}, nil, nil)
	}
	timeout := k.HelperTimeout
	if timeout == 0 {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for i := 0; ; i++ { // a leftover helper from an earlier attempt is removed first
		err := k.C.Do(ctx, http.MethodPost, k.podsPath(), nil, pod, nil)
		if err == nil {
			break
		}
		if !kube.IsAlreadyExists(err) || i >= 20 {
			return err
		}
		del()
		time.Sleep(time.Second)
	}
	defer del()
	for {
		var p kube.Pod
		if err := k.C.Do(ctx, http.MethodGet, path, nil, nil, &p); err == nil {
			switch p.Status.Phase {
			case "Succeeded":
				return nil
			case "Failed":
				msg := p.Status.Message
				for _, cs := range p.Status.ContainerStatuses {
					if t := cs.State.Terminated; t != nil {
						msg = strings.TrimSpace(fmt.Sprintf("exit code %d %s %s", t.ExitCode, t.Reason, t.Message))
					}
				}
				return fmt.Errorf("helper pod failed: %s", msg)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("helper pod timed out (see: kubectl -n %s describe pod %s)", k.Namespace, name)
		case <-time.After(time.Second):
		}
	}
}

// parseBytes reads the plain-byte quantities Airlock writes (and the common suffixes).
func parseBytes(q string) int64 {
	mult := float64(1)
	for _, s := range []struct {
		suf string
		m   float64
	}{{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"k", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}} {
		if strings.HasSuffix(q, s.suf) {
			q, mult = strings.TrimSuffix(q, s.suf), s.m
			break
		}
	}
	n, _ := strconv.ParseFloat(q, 64)
	return int64(n * mult)
}

func (k *Kubernetes) Resize(ctx context.Context, name string, sizeBytes int64) error {
	var pvc kube.PVC
	if err := k.C.Do(ctx, http.MethodGet, k.pvcPath(name), nil, nil, &pvc); err != nil {
		if kube.IsNotFound(err) {
			return nil // created with the new size on the next session start
		}
		return err
	}
	cur := parseBytes(pvc.Spec.Resources.Requests["storage"])
	switch {
	case sizeBytes == cur:
		return nil
	case sizeBytes < cur:
		return ErrShrink
	}
	return k.C.Patch(ctx, k.pvcPath(name), map[string]any{"spec": map[string]any{"resources": map[string]any{
		"requests": map[string]string{"storage": strconv.FormatInt(sizeBytes, 10)}}}}, nil)
}

func (k *Kubernetes) Delete(ctx context.Context, name string) error {
	err := k.C.Do(ctx, http.MethodDelete, k.pvcPath(name), nil, nil, nil)
	if kube.IsNotFound(err) {
		return nil
	}
	return err
}

// Usage execs `airlock-init usage` in one running session per user (never kubelet stats, Q53).
func (k *Kubernetes) Usage(ctx context.Context) (map[string]int64, error) {
	var list kube.PodList
	q := url.Values{"labelSelector": {runtime.LabelManaged + "=true," + runtime.LabelRole + "=session"}}
	if err := k.C.Do(ctx, http.MethodGet, k.podsPath(), q, nil, &list); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	seen := map[string]bool{}
	for _, p := range list.Items {
		uid, user := p.Metadata.Labels[runtime.LabelUID], p.Metadata.Labels[runtime.LabelUser]
		cs := p.ContainerStatus("session")
		if seen[uid] || uid == "" || user == "" || p.Status.Phase != "Running" || cs == nil || cs.State.Running == nil {
			continue
		}
		n, err := strconv.Atoi(uid)
		if err != nil {
			continue
		}
		cmd := []string{"/airlock/airlock-init", "usage", "/home/" + user}
		if !k.Hard {
			cmd = append(cmd, "--walk")
		}
		ectx, cancel := context.WithTimeout(ctx, 30*time.Second)
		b, err := k.C.ExecOutput(ectx, k.Namespace, p.Metadata.Name, "session", cmd)
		cancel()
		if err != nil {
			continue
		}
		if used, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
			out[VolumeName(n)] = used
			seen[uid] = true
		}
	}
	return out, nil
}
