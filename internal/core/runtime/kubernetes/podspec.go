package kubernetes

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"airlock/internal/core/kube"
	"airlock/internal/core/runtime"
)

// Options are the bootstrap settings of the driver (runtime.kubernetes + the pool's access mode).
type Options struct {
	Namespace        string
	InitImage        string
	ServiceAccount   string
	PullSecretPrefix string
	RuntimeClass     string
	PriorityClass    string
	NodeSelector     map[string]string
	Tolerations      []kube.Toleration
	DNSConfig        *kube.DNSConfig
	EphemeralStorage string
	TmpSize          string
	OutageGrace      time.Duration
	HostUsers        *bool
	AccessMode       string // ReadWriteOnce: the user's pods share one node (required pod affinity)

	PullErrorGrace   time.Duration // how long ErrImagePull/ImagePullBackOff may last before the start fails
	UnschedGrace     time.Duration // how long a pod with a bound home may stay unschedulable
	UnschedTimeout   time.Duration // any other unschedulable pod
	ContainerTimeout time.Duration // CreateContainerError and friends
}

func (o *Options) defaults() {
	if o.Namespace == "" {
		o.Namespace = "airlock-sessions"
	}
	if o.PullSecretPrefix == "" {
		o.PullSecretPrefix = "airlock-pull-"
	}
	if o.EphemeralStorage == "" {
		o.EphemeralStorage = "4Gi"
	}
	if o.TmpSize == "" {
		o.TmpSize = "1Gi"
	}
	if o.OutageGrace == 0 {
		o.OutageGrace = 60 * time.Second
	}
	if o.AccessMode == "" {
		o.AccessMode = "ReadWriteOnce"
	}
	if o.PullErrorGrace == 0 {
		o.PullErrorGrace = 20 * time.Second
	}
	if o.UnschedGrace == 0 {
		o.UnschedGrace = 15 * time.Second
	}
	if o.UnschedTimeout == 0 {
		o.UnschedTimeout = 3 * time.Minute
	}
	if o.ContainerTimeout == 0 {
		o.ContainerTimeout = 30 * time.Second
	}
}

const (
	sessionContainer = "session"
	volHome          = "home"
	volBin           = "airlock-bin"
	volEtc           = "airlock-etc"
	volTmp           = "tmp"
)

func ptr[T any](v T) *T { return &v }

// restrictedSC is the container security context every session container gets.
func restrictedSC(uid, gid int64) *kube.SecurityContext {
	return &kube.SecurityContext{RunAsUser: ptr(uid), RunAsGroup: ptr(gid), RunAsNonRoot: ptr(true),
		AllowPrivilegeEscalation: ptr(false), ReadOnlyRootFilesystem: ptr(true),
		Capabilities: &kube.Capabilities{Drop: []string{"ALL"}}, SeccompProfile: &kube.SeccompProfile{Type: "RuntimeDefault"}}
}

func cpuQuantity(cpus float64) string {
	return strconv.FormatInt(int64(math.Round(cpus*1000)), 10) + "m"
}

// BuildPod turns a session spec into its pod (one pod per session, restartPolicy Never).
func BuildPod(o Options, s runtime.Spec) (*kube.Pod, error) {
	o.defaults()
	if s.UID < 1000 || s.GID < 1000 {
		return nil, fmt.Errorf("session uid/gid must be ≥ 1000 (got %d/%d)", s.UID, s.GID)
	}
	var home *runtime.Mount
	for i := range s.Mounts {
		if s.Mounts[i].Type == "pvc" && s.Mounts[i].Target == s.HomeDir {
			home = &s.Mounts[i]
		}
	}
	if home == nil {
		return nil, fmt.Errorf("session spec has no home volume at %s", s.HomeDir)
	}
	uid, gid := int64(s.UID), int64(s.GID)
	labels := map[string]string{}
	for k, v := range s.Labels {
		labels[k] = v
	}
	labels[runtime.LabelManaged] = "true"
	labels[runtime.LabelRole] = "session"
	labels[runtime.LabelUID] = strconv.Itoa(s.UID)

	var env []kube.EnvVar
	for _, e := range s.Env {
		if k, v, ok := strings.Cut(e, "="); ok {
			env = append(env, kube.EnvVar{Name: k, Value: v})
		}
	}
	limits := map[string]string{"ephemeral-storage": o.EphemeralStorage}
	requests := map[string]string{"cpu": "50m", "memory": "64Mi", "ephemeral-storage": "64Mi"}
	if s.CPUs > 0 {
		limits["cpu"] = cpuQuantity(s.CPUs)
		if s.CPUs < 0.05 {
			requests["cpu"] = limits["cpu"]
		}
	}
	if s.MemoryBytes > 0 {
		limits["memory"] = strconv.FormatInt(s.MemoryBytes, 10)
		if s.MemoryBytes < 64<<20 {
			requests["memory"] = limits["memory"]
		}
	}
	small := &kube.Resources{Requests: map[string]string{"cpu": "10m", "memory": "16Mi"},
		Limits: map[string]string{"cpu": "500m", "memory": "64Mi", "ephemeral-storage": "64Mi"}}
	gecos := strings.NewReplacer(":", " ", "\n", " ").Replace(s.DisplayName)

	pod := &kube.Pod{APIVersion: "v1", Kind: "Pod",
		Metadata: kube.ObjectMeta{Name: s.Name, Namespace: o.Namespace, Labels: labels,
			Annotations: map[string]string{"airlock.image": s.Image}},
		Spec: kube.PodSpec{
			RestartPolicy:                 "Never",
			TerminationGracePeriodSeconds: ptr(int64(5)),
			ServiceAccountName:            o.ServiceAccount,
			AutomountServiceAccountToken:  ptr(false),
			EnableServiceLinks:            ptr(false),
			Hostname:                      s.Hostname,
			HostUsers:                     o.HostUsers,
			NodeSelector:                  o.NodeSelector,
			Tolerations:                   o.Tolerations,
			PriorityClassName:             o.PriorityClass,
			RuntimeClassName:              o.RuntimeClass,
			DNSConfig:                     o.DNSConfig,
			SecurityContext: &kube.PodSecurityContext{RunAsUser: ptr(uid), RunAsGroup: ptr(gid), RunAsNonRoot: ptr(true),
				SeccompProfile: &kube.SeccompProfile{Type: "RuntimeDefault"},
				Sysctls:        []kube.Sysctl{{Name: "net.ipv4.ping_group_range", Value: "0 2147483647"}}},
			Volumes: []kube.Volume{
				{Name: volHome, PersistentVolumeClaim: &kube.PVCSource{ClaimName: home.Source}},
				{Name: volBin, EmptyDir: &kube.EmptyDirSource{SizeLimit: "64Mi"}},
				{Name: volEtc, EmptyDir: &kube.EmptyDirSource{SizeLimit: "16Mi"}},
				{Name: volTmp, EmptyDir: &kube.EmptyDirSource{SizeLimit: o.TmpSize}},
			},
			InitContainers: []kube.Container{
				{Name: "init-bin", Image: o.InitImage, ImagePullPolicy: "IfNotPresent",
					Command:         []string{"/airlock-init", "install", "/airlock"},
					VolumeMounts:    []kube.VolumeMount{{Name: volBin, MountPath: "/airlock"}},
					SecurityContext: restrictedSC(uid, gid), Resources: small},
				{Name: "init-user", Image: s.Image, ImagePullPolicy: "IfNotPresent",
					Command: []string{"/airlock/airlock-init", "prepare-user", "/airlock-etc", s.Username, strconv.Itoa(s.UID),
						strconv.Itoa(s.GID), gecos, s.HomeDir},
					VolumeMounts:    []kube.VolumeMount{{Name: volBin, MountPath: "/airlock", ReadOnly: true}, {Name: volEtc, MountPath: "/airlock-etc"}},
					SecurityContext: restrictedSC(uid, gid), Resources: small},
			},
			Containers: []kube.Container{{
				Name: sessionContainer, Image: s.Image, ImagePullPolicy: "IfNotPresent",
				Command: []string{"/airlock/airlock-init", "run"}, WorkingDir: s.HomeDir, Env: env,
				Resources: &kube.Resources{Requests: requests, Limits: limits},
				VolumeMounts: []kube.VolumeMount{
					{Name: volHome, MountPath: s.HomeDir},
					{Name: volBin, MountPath: "/airlock", ReadOnly: true},
					{Name: volEtc, MountPath: "/etc/passwd", SubPath: "passwd", ReadOnly: true},
					{Name: volEtc, MountPath: "/etc/group", SubPath: "group", ReadOnly: true},
					{Name: volTmp, MountPath: "/tmp"},
				},
				SecurityContext: restrictedSC(uid, gid),
			}},
		},
	}
	if s.PullSecret != "" {
		pod.Spec.ImagePullSecrets = []kube.LocalObjectRef{{Name: s.PullSecret}}
	}
	if o.AccessMode == "ReadWriteOnce" {
		// Network RWO volumes don't pin the pod: keep a user's sessions on one node. A pod that matches its own
		// term may be scheduled when no other pod matches (first session).
		pod.Spec.Affinity = &kube.Affinity{PodAffinity: &kube.PodAffinity{Required: []kube.PodAffinityTerm{{
			LabelSelector: &kube.LabelSelector{MatchLabels: map[string]string{runtime.LabelRole: "session", runtime.LabelUID: strconv.Itoa(s.UID)}},
			TopologyKey:   "kubernetes.io/hostname"}}}}
	}
	return pod, ValidateRestricted(pod)
}

// safeSysctls are the sysctls Pod Security allows (baseline and restricted).
var safeSysctls = map[string]bool{"kernel.shm_rmid_forced": true, "net.ipv4.ip_local_port_range": true,
	"net.ipv4.ip_unprivileged_port_start": true, "net.ipv4.tcp_syncookies": true, "net.ipv4.ping_group_range": true,
	"net.ipv4.ip_local_reserved_ports": true, "net.ipv4.tcp_keepalive_time": true, "net.ipv4.tcp_fin_timeout": true,
	"net.ipv4.tcp_keepalive_intvl": true, "net.ipv4.tcp_keepalive_probes": true}

// ValidateRestricted refuses a session pod that is not Pod Security "restricted" compliant, plus Airlock's own
// rules (read-only root filesystem, no ServiceAccount token). The session namespace enforces only "baseline"
// (Q52), so this check is what keeps session pods restricted.
func ValidateRestricted(p *kube.Pod) error {
	var bad []string
	add := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }
	s := p.Spec
	if s.HostNetwork || s.HostPID || s.HostIPC {
		add("host namespaces")
	}
	if s.AutomountServiceAccountToken == nil || *s.AutomountServiceAccountToken {
		add("automountServiceAccountToken must be false")
	}
	for _, v := range s.Volumes {
		if v.HostPath != nil {
			add("volume %s: hostPath", v.Name)
		}
	}
	psc := s.SecurityContext
	if psc == nil {
		psc = &kube.PodSecurityContext{}
	}
	if psc.RunAsUser != nil && *psc.RunAsUser == 0 {
		add("pod runAsUser 0")
	}
	for _, sc := range psc.Sysctls {
		if !safeSysctls[sc.Name] {
			add("sysctl %s", sc.Name)
		}
	}
	podNonRoot := psc.RunAsNonRoot != nil && *psc.RunAsNonRoot
	podSeccomp := psc.SeccompProfile != nil && (psc.SeccompProfile.Type == "RuntimeDefault" || psc.SeccompProfile.Type == "Localhost")
	all := append(append([]kube.Container{}, s.InitContainers...), s.Containers...)
	for _, c := range all {
		sc := c.SecurityContext
		if sc == nil {
			sc = &kube.SecurityContext{}
		}
		if sc.Privileged != nil && *sc.Privileged {
			add("%s: privileged", c.Name)
		}
		if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			add("%s: allowPrivilegeEscalation must be false", c.Name)
		}
		if !(podNonRoot || (sc.RunAsNonRoot != nil && *sc.RunAsNonRoot)) || (sc.RunAsNonRoot != nil && !*sc.RunAsNonRoot) {
			add("%s: runAsNonRoot must be true", c.Name)
		}
		if sc.RunAsUser != nil && *sc.RunAsUser == 0 {
			add("%s: runAsUser 0", c.Name)
		}
		if !podSeccomp && (sc.SeccompProfile == nil || (sc.SeccompProfile.Type != "RuntimeDefault" && sc.SeccompProfile.Type != "Localhost")) {
			add("%s: seccompProfile RuntimeDefault required", c.Name)
		}
		if sc.SeccompProfile != nil && sc.SeccompProfile.Type == "Unconfined" {
			add("%s: seccomp Unconfined", c.Name)
		}
		dropAll := false
		if sc.Capabilities != nil {
			for _, d := range sc.Capabilities.Drop {
				dropAll = dropAll || d == "ALL"
			}
			for _, a := range sc.Capabilities.Add {
				if a != "NET_BIND_SERVICE" {
					add("%s: capability %s added", c.Name, a)
				}
			}
		}
		if !dropAll {
			add("%s: capabilities must drop ALL", c.Name)
		}
		if sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem {
			add("%s: readOnlyRootFilesystem must be true", c.Name)
		}
		if sc.ProcMount != "" && sc.ProcMount != "Default" {
			add("%s: procMount %s", c.Name, sc.ProcMount)
		}
		for _, port := range c.Ports {
			if port.HostPort != 0 {
				add("%s: hostPort", c.Name)
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("session pod is not Pod Security \"restricted\" compliant: %s", strings.Join(bad, "; "))
	}
	return nil
}
