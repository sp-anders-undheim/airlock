package kubernetes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"airlock/internal/core/kube"
	"airlock/internal/core/runtime"
)

func spec() runtime.Spec {
	return runtime.Spec{Name: "airlock-s7-g1", Image: "registry:5000/airlock/base@sha256:abc", PullSecret: "airlock-pull-local",
		Hostname: "base-1", Username: "alice", DisplayName: "Alice: A", UID: 10001, GID: 10001, HomeDir: "/home/alice",
		Mounts: []runtime.Mount{{Type: "pvc", Source: "home-u10001", Target: "/home/alice"}}, CPUs: 1.5, MemoryBytes: 1 << 30,
		Env: []string{"HOME=/home/alice", "AIRLOCK_SESSION=1"}, Labels: map[string]string{runtime.LabelUser: "alice"}}
}

func TestBuildPodIsRestricted(t *testing.T) {
	p, err := BuildPod(Options{InitImage: "airlock-init:dev", DNSConfig: &kube.DNSConfig{Searches: []string{"airlock-dev.svc.cluster.local"}}}, spec())
	if err != nil {
		t.Fatal(err)
	}
	s := p.Spec
	if s.RestartPolicy != "Never" || *s.AutomountServiceAccountToken || *s.EnableServiceLinks || p.Metadata.Namespace != "airlock-sessions" {
		t.Fatalf("pod basics: %+v", s)
	}
	if len(s.InitContainers) != 2 || s.InitContainers[0].Image != "airlock-init:dev" || s.InitContainers[1].Image != spec().Image {
		t.Fatalf("init containers: %+v", s.InitContainers)
	}
	if got := strings.Join(s.InitContainers[1].Command, " "); got != "/airlock/airlock-init prepare-user /airlock-etc alice 10001 10001 Alice  A /home/alice" {
		t.Fatalf("init-user command %q", got)
	}
	c := s.Containers[0]
	if c.Resources.Limits["cpu"] != "1500m" || c.Resources.Limits["memory"] != "1073741824" || c.Resources.Limits["ephemeral-storage"] != "4Gi" {
		t.Fatalf("limits %v", c.Resources.Limits)
	}
	mounts := map[string]string{}
	for _, m := range c.VolumeMounts {
		mounts[m.MountPath] = m.Name + "/" + m.SubPath
	}
	if mounts["/etc/passwd"] != "airlock-etc/passwd" || mounts["/etc/group"] != "airlock-etc/group" || mounts["/home/alice"] != "home/" || mounts["/tmp"] != "tmp/" {
		t.Fatalf("mounts %v", mounts)
	}
	if s.ImagePullSecrets[0].Name != "airlock-pull-local" || s.Affinity == nil || s.Affinity.PodAffinity.Required[0].LabelSelector.MatchLabels[runtime.LabelUID] != "10001" {
		t.Fatalf("pull secret / affinity %+v %+v", s.ImagePullSecrets, s.Affinity)
	}
	if p.Metadata.Labels[runtime.LabelUID] != "10001" || p.Metadata.Labels[runtime.LabelRole] != "session" || s.SecurityContext.Sysctls[0].Name != "net.ipv4.ping_group_range" {
		t.Fatalf("labels/sysctl %v", p.Metadata.Labels)
	}
	if _, err := BuildPod(Options{AccessMode: "ReadWriteMany"}, spec()); err != nil {
		t.Fatal(err)
	}
	bad := spec()
	bad.UID = 0
	if _, err := BuildPod(Options{}, bad); err == nil {
		t.Fatal("uid 0 must be refused")
	}
}

func TestValidateRestrictedRefuses(t *testing.T) {
	cases := map[string]func(p *kube.Pod){
		"privilege escalation": func(p *kube.Pod) { p.Spec.Containers[0].SecurityContext.AllowPrivilegeEscalation = ptr(true) },
		"capability":           func(p *kube.Pod) { p.Spec.Containers[0].SecurityContext.Capabilities.Add = []string{"NET_RAW"} },
		"root":                 func(p *kube.Pod) { p.Spec.InitContainers[0].SecurityContext.RunAsUser = ptr(int64(0)) },
		"writable root fs":     func(p *kube.Pod) { p.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem = ptr(false) },
		"token":                func(p *kube.Pod) { p.Spec.AutomountServiceAccountToken = ptr(true) },
		"hostPath": func(p *kube.Pod) {
			p.Spec.Volumes = append(p.Spec.Volumes, kube.Volume{Name: "h", HostPath: &kube.HostPathSource{Path: "/"}})
		},
		"unsafe sysctl": func(p *kube.Pod) {
			p.Spec.SecurityContext.Sysctls = append(p.Spec.SecurityContext.Sysctls, kube.Sysctl{Name: "kernel.msgmax", Value: "1"})
		},
		"host network": func(p *kube.Pod) { p.Spec.HostNetwork = true },
		"no drop ALL":  func(p *kube.Pod) { p.Spec.InitContainers[1].SecurityContext.Capabilities.Drop = nil },
		"unconfined seccomp": func(p *kube.Pod) {
			p.Spec.Containers[0].SecurityContext.SeccompProfile = &kube.SeccompProfile{Type: "Unconfined"}
		},
	}
	for name, mut := range cases {
		p, err := BuildPod(Options{}, spec())
		if err != nil {
			t.Fatal(err)
		}
		mut(p)
		if err := ValidateRestricted(p); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
}

func TestEvaluateStart(t *testing.T) {
	d := New(nil, Options{PullErrorGrace: 10 * time.Second})
	now := time.Now()
	waiting := func(reason string) *kube.Pod {
		p := &kube.Pod{}
		cs := kube.ContainerStatus{Name: "init-user"}
		cs.State.Waiting = &struct {
			Reason  string `json:"reason,omitempty"`
			Message string `json:"message,omitempty"`
		}{Reason: reason, Message: "pull access denied"}
		p.Status.InitContainerStatuses = []kube.ContainerStatus{cs}
		return p
	}
	st := &startState{}
	if done, err := d.evaluate(context.Background(), waiting("ErrImagePull"), st, now); done || err != nil {
		t.Fatalf("first pull error must wait: %v", err)
	}
	_, err := d.evaluate(context.Background(), waiting("ImagePullBackOff"), st, now.Add(11*time.Second))
	if se, ok := err.(*runtime.StartError); !ok || se.Kind != "pull" || !strings.Contains(se.Msg, "pull access denied") {
		t.Fatalf("want pull error, got %v", err)
	}
	running := &kube.Pod{}
	running.Status.Phase = "Running"
	cs := kube.ContainerStatus{Name: "session"}
	cs.State.Running = &struct {
		StartedAt *time.Time `json:"startedAt,omitempty"`
	}{}
	running.Status.ContainerStatuses = []kube.ContainerStatus{cs}
	if done, err := d.evaluate(context.Background(), running, &startState{}, now); !done || err != nil {
		t.Fatalf("running: %v %v", done, err)
	}
	if c := d.container(running); !c.Running || c.Lost {
		t.Fatalf("container %+v", c)
	}
	old := now.Add(-2 * time.Minute)
	running.Status.Conditions = []kube.PodCondition{{Type: "Ready", Status: "Unknown", LastTransitionTime: &old}}
	if c := d.container(running); c.Running || !c.Lost {
		t.Fatalf("lost node not detected: %+v", c)
	}
}

func TestUnschedulableHome(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(kube.PVC{Status: kube.PVCStatus{Phase: "Bound"}})
	}))
	defer srv.Close()
	d := New(kube.New(kube.Config{Host: srv.URL}), Options{UnschedGrace: 5 * time.Second})
	p, _ := BuildPod(d.Opts, spec())
	p.Status.Conditions = []kube.PodCondition{{Type: "PodScheduled", Status: "False", Reason: "Unschedulable", Message: "0/2 nodes are available"}}
	st := &startState{}
	now := time.Now()
	if _, err := d.evaluate(context.Background(), p, st, now); err != nil {
		t.Fatal(err)
	}
	_, err := d.evaluate(context.Background(), p, st, now.Add(6*time.Second))
	if se, ok := err.(*runtime.StartError); !ok || se.Kind != "unschedulable_home" || se.Msg != HomeUnavailable {
		t.Fatalf("want home unavailable, got %v", err)
	}
}

func TestPullSecrets(t *testing.T) {
	var mu sync.Mutex
	store := map[string]kube.Secret{}
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method)
		base := "/api/v1/namespaces/airlock-sessions/secrets"
		name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, base), "/")
		switch {
		case r.Method == "GET" && name == "":
			var l kube.SecretList
			for _, s := range store {
				l.Items = append(l.Items, s)
			}
			_ = json.NewEncoder(w).Encode(l)
		case r.Method == "GET":
			s, ok := store[name]
			if !ok {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"kind":"Status","reason":"NotFound"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(s)
		case r.Method == "POST" || r.Method == "PUT":
			var s kube.Secret
			_ = json.NewDecoder(r.Body).Decode(&s)
			store[s.Metadata.Name] = s
		case r.Method == "DELETE":
			delete(store, name)
		}
	}))
	defer srv.Close()
	d := New(kube.New(kube.Config{Host: srv.URL}), Options{})
	ctx := context.Background()
	auth := runtime.PullAuth{ServerAddress: "registry:5000", Username: "u", Password: "p"}
	name, err := d.EnsurePullSecret(ctx, "Local_Dev", auth)
	if err != nil || name != "airlock-pull-local-dev" {
		t.Fatal(name, err)
	}
	var cfg struct {
		Auths map[string]struct{ Auth string } `json:"auths"`
	}
	_ = json.Unmarshal(store[name].Data[".dockerconfigjson"], &cfg)
	if cfg.Auths["registry:5000"].Auth != "dTpw" || store[name].Type != "kubernetes.io/dockerconfigjson" {
		t.Fatalf("secret %+v", store[name])
	}
	calls = nil
	if _, err := d.EnsurePullSecret(ctx, "Local_Dev", auth); err != nil || strings.Join(calls, ",") != "GET" {
		t.Fatalf("unchanged secret rewritten: %v %v", calls, err)
	}
	auth.Password = "q"
	calls = nil
	if _, err := d.EnsurePullSecret(ctx, "Local_Dev", auth); err != nil || strings.Join(calls, ",") != "GET,PUT" {
		t.Fatalf("changed secret not updated: %v %v", calls, err)
	}
	if n, _ := d.EnsurePullSecret(ctx, "hub", runtime.PullAuth{}); n != "" {
		t.Fatal("anonymous registries need no secret")
	}
	if err := d.PrunePullSecrets(ctx, map[string]bool{"other": true}); err != nil || len(store) != 0 {
		t.Fatalf("prune: %v %v", err, store)
	}
}
