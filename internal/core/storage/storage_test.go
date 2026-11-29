package storage

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"airlock/internal/core/kube"
)

// fakeAPI keeps PVCs and pods in memory; helper pods succeed at once.
func fakeAPI(t *testing.T) (*Kubernetes, *[]string, map[string]kube.PVC) {
	var mu sync.Mutex
	pvcs := map[string]kube.PVC{}
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/s/"))
		notFound := func() { w.WriteHeader(404); _, _ = w.Write([]byte(`{"kind":"Status","reason":"NotFound"}`)) }
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/s/persistentvolumeclaims"):
			name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/s/persistentvolumeclaims"), "/")
			switch r.Method {
			case "GET":
				p, ok := pvcs[name]
				if !ok {
					notFound()
					return
				}
				_ = json.NewEncoder(w).Encode(p)
			case "POST":
				var p kube.PVC
				_ = json.NewDecoder(r.Body).Decode(&p)
				pvcs[p.Metadata.Name] = p
				_ = json.NewEncoder(w).Encode(p)
			case "PATCH":
				p := pvcs[name]
				var patch struct {
					Metadata struct{ Annotations map[string]string } `json:"metadata"`
					Spec     struct{ Resources kube.Resources }      `json:"spec"`
				}
				_ = json.NewDecoder(r.Body).Decode(&patch)
				if patch.Metadata.Annotations != nil {
					p.Metadata.Annotations = patch.Metadata.Annotations
				}
				if s := patch.Spec.Resources.Requests["storage"]; s != "" {
					p.Spec.Resources.Requests["storage"] = s
				}
				pvcs[name] = p
			}
		case strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/s/pods"):
			if r.Method == "GET" {
				_ = json.NewEncoder(w).Encode(kube.Pod{Status: kube.PodStatus{Phase: "Succeeded"}})
			}
		}
	}))
	t.Cleanup(srv.Close)
	return &Kubernetes{C: kube.New(kube.Config{Host: srv.URL}), Namespace: "s", StorageClass: "topolvm-airlock", Hard: true, HelperImage: "airlock-init:dev"}, &calls, pvcs
}

func TestEnsureResize(t *testing.T) {
	k, calls, pvcs := fakeAPI(t)
	ctx := context.Background()
	v := Volume{Name: VolumeName(10001), Pool: "main", User: "alice", UID: 10001, GID: 10001, SizeBytes: 10 << 30}
	audited := 0
	k.Audit = func(context.Context, string, map[string]any) { audited++ }
	if err := k.Ensure(ctx, v); err != nil {
		t.Fatal(err)
	}
	p := pvcs["home-u10001"]
	if *p.Spec.StorageClassName != "topolvm-airlock" || p.Spec.AccessModes[0] != "ReadWriteOnce" || p.Metadata.Labels["airlock.uid"] != "10001" ||
		p.Metadata.Annotations[annPrepared] != "true" || audited != 1 {
		t.Fatalf("pvc %+v audited %d", p, audited)
	}
	if got := strings.Join(*calls, ","); !strings.Contains(got, "POST pods") || !strings.Contains(got, "DELETE pods/prepare-home-u10001") {
		t.Fatalf("helper not run/removed: %s", got)
	}
	*calls = nil
	if err := k.Ensure(ctx, v); err != nil || len(*calls) != 1 {
		t.Fatalf("second Ensure must be one GET: %v %v", *calls, err)
	}
	if err := k.Resize(ctx, "home-u10001", 5<<30); err != ErrShrink {
		t.Fatalf("shrink must be refused: %v", err)
	}
	if err := k.Resize(ctx, "home-u10001", 12<<30); err != nil || parseBytes(pvcs["home-u10001"].Spec.Resources.Requests["storage"]) != 12<<30 {
		t.Fatalf("grow: %v %v", err, pvcs["home-u10001"].Spec.Resources)
	}
	if parseBytes("10Gi") != 10<<30 || parseBytes("1536Mi") != 1536<<20 {
		t.Fatal("parseBytes")
	}
}

func TestHelperPodShape(t *testing.T) {
	k := &Kubernetes{Namespace: "s", HelperImage: "airlock-init:dev"}
	p := k.HelperPod(Volume{Name: "home-u10001", UID: 10001, GID: 10001})
	c := p.Spec.Containers[0]
	if *p.Spec.AutomountServiceAccountToken || p.Metadata.Labels["airlock.helper"] != "true" ||
		strings.Join(c.SecurityContext.Capabilities.Add, ",") != "CHOWN" || strings.Join(c.SecurityContext.Capabilities.Drop, ",") != "ALL" ||
		*c.SecurityContext.AllowPrivilegeEscalation || strings.Join(c.Command, " ") != "/airlock-init prepare-home /h 10001 10001" {
		t.Fatalf("helper pod %+v", p)
	}
}
