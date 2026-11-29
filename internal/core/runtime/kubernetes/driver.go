// Package kubernetes is the Kubernetes runtime driver (Arch §4.2, stage E §E3): one pod per session in the session
// namespace, created directly, restartPolicy Never; exec over WebSocket; Core-managed pull Secrets (Q55).
package kubernetes

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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

// Driver is the Kubernetes runtime driver.
type Driver struct {
	C    *kube.Client
	Opts Options
}

var _ runtime.Driver = (*Driver)(nil)

func init() { runtime.IsNotFound = kube.IsNotFound }

// New creates a driver.
func New(c *kube.Client, o Options) *Driver {
	o.defaults()
	return &Driver{C: c, Opts: o}
}

func (d *Driver) Name() string { return "kubernetes" }

func (d *Driver) ns() string { return url.PathEscape(d.Opts.Namespace) }

func (d *Driver) podPath(name string) string {
	return "/api/v1/namespaces/" + d.ns() + "/pods/" + url.PathEscape(name)
}

// Needed lists the permissions the Core needs in the session namespace (Q53).
var Needed = []struct{ Verb, Group, Resource, Sub string }{
	{"create", "", "pods", ""}, {"get", "", "pods", ""}, {"list", "", "pods", ""}, {"watch", "", "pods", ""}, {"delete", "", "pods", ""},
	{"create", "", "pods", "exec"}, {"get", "", "pods", "exec"},
	{"list", "", "events", ""},
	{"create", "", "persistentvolumeclaims", ""}, {"get", "", "persistentvolumeclaims", ""}, {"list", "", "persistentvolumeclaims", ""},
	{"patch", "", "persistentvolumeclaims", ""}, {"delete", "", "persistentvolumeclaims", ""},
	{"create", "", "secrets", ""}, {"get", "", "secrets", ""}, {"list", "", "secrets", ""}, {"update", "", "secrets", ""}, {"delete", "", "secrets", ""},
}

// Ping checks the API server and the Core's permissions in the session namespace.
func (d *Driver) Ping(ctx context.Context) error {
	if _, err := d.C.Version(ctx); err != nil {
		return err
	}
	var missing []string
	for _, n := range Needed {
		ok, err := d.C.Can(ctx, d.Opts.Namespace, n.Verb, n.Group, n.Resource, n.Sub)
		if err != nil {
			return fmt.Errorf("permission check: %w", err)
		}
		if !ok {
			r := n.Resource
			if n.Sub != "" {
				r += "/" + n.Sub
			}
			missing = append(missing, n.Verb+" "+r)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing permissions in namespace %s: %s", d.Opts.Namespace, strings.Join(missing, ", "))
	}
	return nil
}

// --- pull secrets (Q55) ---

// SecretName is the deterministic Secret name for a registry key.
func (d *Driver) SecretName(key string) string {
	b := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return '-'
	}, key)
	return strings.Trim(d.Opts.PullSecretPrefix+b, "-.")
}

func labelValue(s string) string {
	v := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, s)
	if len(v) > 63 {
		v = v[:63]
	}
	return strings.Trim(v, "-_.")
}

// DockerConfigJSON builds the .dockerconfigjson payload for one registry host.
func DockerConfigJSON(a runtime.PullAuth) []byte {
	auth := base64.StdEncoding.EncodeToString([]byte(a.Username + ":" + a.Password))
	b, _ := json.Marshal(map[string]any{"auths": map[string]any{a.ServerAddress: map[string]string{
		"username": a.Username, "password": a.Password, "auth": auth}}})
	return b
}

func (d *Driver) EnsurePullSecret(ctx context.Context, key string, auth runtime.PullAuth) (string, error) {
	if auth.Anonymous() {
		return "", nil
	}
	name := d.SecretName(key)
	data := DockerConfigJSON(auth)
	path := "/api/v1/namespaces/" + d.ns() + "/secrets"
	var cur kube.Secret
	err := d.C.Do(ctx, http.MethodGet, path+"/"+url.PathEscape(name), nil, nil, &cur)
	want := kube.Secret{APIVersion: "v1", Kind: "Secret", Type: "kubernetes.io/dockerconfigjson",
		Metadata: kube.ObjectMeta{Name: name, Namespace: d.Opts.Namespace,
			Labels:      map[string]string{runtime.LabelManaged: "true", "airlock.registry": labelValue(key)},
			Annotations: map[string]string{"airlock.registry-key": key}},
		Data: map[string][]byte{".dockerconfigjson": data}}
	switch {
	case kube.IsNotFound(err):
		if err := d.C.Do(ctx, http.MethodPost, path, nil, want, nil); err != nil && !kube.IsAlreadyExists(err) {
			return "", err
		}
		return name, nil
	case err != nil:
		return "", err
	}
	if bytes.Equal(cur.Data[".dockerconfigjson"], data) && cur.Metadata.Annotations["airlock.registry-key"] == key {
		return name, nil
	}
	want.Metadata.ResourceVersion = cur.Metadata.ResourceVersion
	if err := d.C.Do(ctx, http.MethodPut, path+"/"+url.PathEscape(name), nil, want, nil); err != nil {
		return "", err
	}
	return name, nil
}

func (d *Driver) PrunePullSecrets(ctx context.Context, keep map[string]bool) error {
	var list kube.SecretList
	q := url.Values{"labelSelector": {runtime.LabelManaged + "=true,airlock.registry"}}
	path := "/api/v1/namespaces/" + d.ns() + "/secrets"
	if err := d.C.Do(ctx, http.MethodGet, path, q, nil, &list); err != nil {
		return err
	}
	for _, s := range list.Items {
		if keep[s.Metadata.Annotations["airlock.registry-key"]] {
			continue
		}
		if err := d.C.Do(ctx, http.MethodDelete, path+"/"+url.PathEscape(s.Metadata.Name), nil, nil, nil); err != nil && !kube.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// --- pods ---

func (d *Driver) Create(ctx context.Context, s runtime.Spec) (string, error) {
	pod, err := BuildPod(d.Opts, s)
	if err != nil {
		return "", err
	}
	if err := d.C.Do(ctx, http.MethodPost, "/api/v1/namespaces/"+d.ns()+"/pods", nil, pod, nil); err != nil {
		if kube.IsForbidden(err) {
			return "", fmt.Errorf("the cluster refused the session pod: %w", err)
		}
		return "", err
	}
	return pod.Metadata.Name, nil
}

func (d *Driver) getPod(ctx context.Context, id string) (*kube.Pod, error) {
	var p kube.Pod
	if err := d.C.Do(ctx, http.MethodGet, d.podPath(id), nil, nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

var pullWaiting = map[string]bool{"ErrImagePull": true, "ImagePullBackOff": true, "InvalidImageName": true,
	"ErrImageNeverPull": true, "RegistryUnavailable": true, "SignatureValidationFailed": true}

var containerWaiting = map[string]bool{"CreateContainerConfigError": true, "CreateContainerError": true, "RunContainerError": true}

// HomeUnavailable is the message for a pod whose home is on a node that can't take it (Q18).
const HomeUnavailable = "Your home is on a node that is unavailable or in maintenance. Try again later."

// startState is what Start tracks between polls.
type startState struct {
	firstPullErr, firstUnsched, firstCErr time.Time
	pulling, pulled                       bool
	image                                 string
}

// evaluate decides on one pod snapshot: done, a terminal *StartError, or keep waiting.
func (d *Driver) evaluate(ctx context.Context, p *kube.Pod, st *startState, now time.Time) (bool, error) {
	if p.Metadata.DeletionTimestamp != nil {
		return false, &runtime.StartError{Kind: "failed", Msg: "the session pod is being deleted"}
	}
	switch p.Status.Phase {
	case "Running":
		if cs := p.ContainerStatus(sessionContainer); cs != nil && cs.State.Running != nil {
			return true, nil
		}
	case "Failed", "Succeeded":
		return false, &runtime.StartError{Kind: "failed", Msg: "the session pod stopped while starting: " + podFailure(p)}
	}
	all := append(append([]kube.ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...)
	for _, cs := range all {
		w := cs.State.Waiting
		if w == nil {
			continue
		}
		if pullWaiting[w.Reason] {
			if st.firstPullErr.IsZero() {
				st.firstPullErr = now
			}
			if w.Reason == "InvalidImageName" || now.Sub(st.firstPullErr) >= d.Opts.PullErrorGrace {
				return false, &runtime.StartError{Kind: "pull", Msg: shortMsg(w.Reason + ": " + w.Message)}
			}
		}
		if containerWaiting[w.Reason] {
			if st.firstCErr.IsZero() {
				st.firstCErr = now
			}
			if now.Sub(st.firstCErr) >= d.Opts.ContainerTimeout {
				return false, &runtime.StartError{Kind: "failed", Msg: shortMsg(w.Reason + ": " + w.Message)}
			}
		}
	}
	if c := p.Condition("PodScheduled"); c != nil && c.Status == "False" && c.Reason == "Unschedulable" {
		if st.firstUnsched.IsZero() {
			st.firstUnsched = now
		}
		if now.Sub(st.firstUnsched) >= d.Opts.UnschedGrace && d.homeBound(ctx, p) {
			return false, &runtime.StartError{Kind: "unschedulable_home", Msg: HomeUnavailable}
		}
		if now.Sub(st.firstUnsched) >= d.Opts.UnschedTimeout {
			return false, &runtime.StartError{Kind: "unschedulable", Msg: "no node can run the session: " + shortMsg(c.Message)}
		}
	} else {
		st.firstUnsched = time.Time{}
	}
	return false, nil
}

// homeBound reports whether the pod's home PVC is already bound (its node is fixed for node-local volumes).
func (d *Driver) homeBound(ctx context.Context, p *kube.Pod) bool {
	for _, v := range p.Spec.Volumes {
		if v.Name == volHome && v.PersistentVolumeClaim != nil {
			var pvc kube.PVC
			if err := d.C.Do(ctx, http.MethodGet, "/api/v1/namespaces/"+d.ns()+"/persistentvolumeclaims/"+url.PathEscape(v.PersistentVolumeClaim.ClaimName), nil, nil, &pvc); err == nil {
				return pvc.Status.Phase == "Bound"
			}
		}
	}
	return false
}

func podFailure(p *kube.Pod) string {
	all := append(append([]kube.ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...)
	for _, cs := range all {
		if t := cs.State.Terminated; t != nil && (t.ExitCode != 0 || t.Reason == "OOMKilled") {
			m := fmt.Sprintf("%s exited with code %d", cs.Name, t.ExitCode)
			if t.Reason != "" && t.Reason != "Error" {
				m += " (" + t.Reason + ")"
			}
			if t.Message != "" {
				m += ": " + t.Message
			}
			return shortMsg(m)
		}
	}
	if p.Status.Message != "" {
		return shortMsg(p.Status.Reason + " " + p.Status.Message)
	}
	return p.Status.Phase
}

func shortMsg(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// Start waits until the session container runs. It polls the pod and its events (Pulling/Pulled) once a second;
// the caller's context bounds the wait.
func (d *Driver) Start(ctx context.Context, id string, progress func(runtime.Progress)) error {
	if progress == nil {
		progress = func(runtime.Progress) {}
	}
	st := &startState{}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for i := 0; ; i++ {
		p, err := d.getPod(ctx, id)
		if err != nil {
			if kube.IsNotFound(err) {
				return &runtime.StartError{Kind: "failed", Msg: "the session pod disappeared while starting"}
			}
			if ctx.Err() != nil {
				return &runtime.StartError{Kind: "timeout", Msg: "the session did not start in time"}
			}
		} else {
			st.image = p.Metadata.Annotations["airlock.image"]
			done, err := d.evaluate(ctx, p, st, time.Now())
			if err != nil || done {
				return err
			}
			if i%2 == 0 {
				d.pullProgress(ctx, id, st, progress)
			}
		}
		select {
		case <-ctx.Done():
			return &runtime.StartError{Kind: "timeout", Msg: "the session did not start in time"}
		case <-tick.C:
		}
	}
}

func (d *Driver) pullProgress(ctx context.Context, id string, st *startState, progress func(runtime.Progress)) {
	var evs kube.EventList
	q := url.Values{"fieldSelector": {"involvedObject.name=" + id}}
	if err := d.C.Do(ctx, http.MethodGet, "/api/v1/namespaces/"+d.ns()+"/events", q, nil, &evs); err != nil {
		return
	}
	for _, e := range evs.Items {
		if st.image != "" && !strings.Contains(e.Message, st.image) {
			continue // events of the airlock-init image
		}
		switch e.Reason {
		case "Pulling":
			if !st.pulling {
				st.pulling = true
				progress(runtime.Progress{Phase: "pulling", Detail: "Pulling image…"})
			}
		case "Pulled":
			st.pulled = true
		}
	}
	if st.pulled {
		progress(runtime.Progress{Phase: "pulled"})
	}
}

func (d *Driver) Stop(ctx context.Context, id string) error {
	p, err := d.getPod(ctx, id)
	if kube.IsNotFound(err) {
		return nil
	}
	grace := 5
	if err == nil && (lost(p, time.Now(), 0) || p.Metadata.DeletionTimestamp != nil) {
		grace = 0
	}
	if err := d.deletePod(ctx, id, grace); err != nil {
		return err
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := d.getPod(ctx, id); kube.IsNotFound(err) {
			return nil
		}
		if time.Now().After(deadline) {
			// Kubelet unreachable (lost node): remove the object; the node cleans up when it is back.
			return d.deletePod(ctx, id, 0)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (d *Driver) deletePod(ctx context.Context, id string, grace int) error {
	q := url.Values{"gracePeriodSeconds": {strconv.Itoa(grace)}}
	err := d.C.Do(ctx, http.MethodDelete, d.podPath(id), q, nil, nil)
	if kube.IsNotFound(err) {
		return nil
	}
	return err
}

// lost reports a pod on an unreachable node: Ready=Unknown or a DisruptionTarget condition for longer than grace.
func lost(p *kube.Pod, now time.Time, grace time.Duration) bool {
	for _, c := range p.Status.Conditions {
		if (c.Type == "Ready" && c.Status == "Unknown") || (c.Type == "DisruptionTarget" && c.Status == "True") {
			if c.LastTransitionTime == nil || now.Sub(*c.LastTransitionTime) >= grace {
				return true
			}
		}
	}
	return false
}

func (d *Driver) container(p *kube.Pod) runtime.Container {
	c := runtime.Container{ID: p.Metadata.Name, Name: p.Metadata.Name, Labels: p.Metadata.Labels, Node: p.Spec.NodeName}
	cs := p.ContainerStatus(sessionContainer)
	c.Running = p.Status.Phase == "Running" && cs != nil && cs.State.Running != nil && p.Metadata.DeletionTimestamp == nil
	if cs != nil && cs.State.Terminated != nil {
		c.ExitCode = cs.State.Terminated.ExitCode
		c.OOMKilled = cs.State.Terminated.Reason == "OOMKilled"
	}
	if lost(p, time.Now(), d.Opts.OutageGrace) {
		c.Lost, c.Running = true, false
	}
	return c
}

func (d *Driver) List(ctx context.Context) ([]runtime.Container, error) {
	var list kube.PodList
	q := url.Values{"labelSelector": {runtime.LabelManaged + "=true," + runtime.LabelRole + "=session"}}
	if err := d.C.Do(ctx, http.MethodGet, "/api/v1/namespaces/"+d.ns()+"/pods", q, nil, &list); err != nil {
		return nil, err
	}
	out := make([]runtime.Container, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, d.container(&list.Items[i]))
	}
	return out, nil
}

func (d *Driver) Inspect(ctx context.Context, id string) (*runtime.Container, error) {
	p, err := d.getPod(ctx, id)
	if err != nil {
		return nil, err
	}
	c := d.container(p)
	return &c, nil
}

// ErrWrongUID: Kubernetes execs as the pod's runAsUser only.
var ErrWrongUID = errors.New("exec: kubernetes can only exec as the session pod's own uid")

func (d *Driver) Exec(ctx context.Context, id string, uid int, cmd []string) (runtime.Stream, error) {
	p, err := d.getPod(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Metadata.Labels[runtime.LabelUID] != strconv.Itoa(uid) {
		return nil, ErrWrongUID
	}
	return d.C.Exec(ctx, d.Opts.Namespace, id, sessionContainer, cmd, true)
}

func (d *Driver) RemoveImage(context.Context, string) error { return runtime.ErrNotImplemented }

// WatchSessions calls nudge whenever a session pod changes (a hint for the reconciler, which also polls). It runs
// until ctx is done, relisting on 410 Gone and backing off on errors.
func (d *Driver) WatchSessions(ctx context.Context, nudge func()) {
	path := "/api/v1/namespaces/" + d.ns() + "/pods"
	q := url.Values{"labelSelector": {runtime.LabelManaged + "=true," + runtime.LabelRole + "=session"}}
	rv := ""
	for ctx.Err() == nil {
		if rv == "" {
			var list kube.PodList
			if err := d.C.Do(ctx, http.MethodGet, path, q, nil, &list); err != nil {
				sleepCtx(ctx, 10*time.Second)
				continue
			}
			rv = list.Metadata.ResourceVersion
		}
		var err error
		rv, err = d.C.Watch(ctx, path, q, rv, 300, func(e kube.Event) error {
			if e.Type == "MODIFIED" || e.Type == "DELETED" {
				nudge()
			}
			return nil
		})
		if kube.IsGone(err) {
			rv = ""
			continue
		}
		if err != nil && ctx.Err() == nil {
			sleepCtx(ctx, 5*time.Second)
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
