// Command airlock-core is the Core: internal API, reconciler, auth, runtime and storage drivers. It is the only
// component with credentials for the state store and the runtime API.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"airlock/internal/core/app"
	"airlock/internal/core/audit"
	"airlock/internal/core/auth"
	"airlock/internal/core/config"
	"airlock/internal/core/kube"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime/kubernetes"
	"airlock/internal/core/server"
	"airlock/internal/core/storage"
	"airlock/internal/core/store"
	"airlock/internal/logx"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "airlock-core:", err)
			os.Exit(1)
		}
	case "healthcheck":
		os.Exit(healthcheck("http://127.0.0.1" + env("AIRLOCK_LISTEN", ":7000") + "/healthz"))
	case "gen-secrets":
		dir, apiDir, regDir := "/secrets", "", ""
		if len(os.Args) > 2 {
			dir = os.Args[2]
		}
		if len(os.Args) > 3 {
			apiDir = os.Args[3]
		}
		if len(os.Args) > 4 {
			regDir = os.Args[4]
		}
		if err := genSecrets(dir, apiDir, regDir); err != nil {
			fmt.Fprintln(os.Stderr, "gen-secrets:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: airlock-core [serve|healthcheck|gen-secrets DIR]")
		os.Exit(2)
	}
}

func healthcheck(url string) int {
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return 1
	}
	return 0
}

// genSecrets creates the demo secrets on first run (never overwrites). For the local PoC only.
// The API secret goes to apiDir (shared with the gateways) when given; the registry's htpasswd file goes to regDir
// (only mounted into the registry); everything else stays in dir.
func genSecrets(dir, apiDir, regDir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o755)
	owner := func(string) {}
	if st, err := os.Stat(dir); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			// Hand the files to whoever owns the directory (the human's checkout), so they can read and delete them.
			owner = func(p string) { _ = os.Chown(p, int(sys.Uid), int(sys.Gid)) }
		}
	}
	files := map[string]int{"core_api_secret": 40, "postgres_password": 32, "admin_password": 14, "alice_password": 14, "bob_password": 14,
		"registry_password": 32, "registry_dev_password": 32,
		// Key for UI-entered registry credentials (Q42): base64 of 32 random bytes, Core only.
		"registry_credentials_key": 0,
		// auth-sim (simulated Active Directory, dev only): domain admin, LDAP service account, shared test user password.
		"ad_admin_password": 14, "ldap_bind_password": 24, "ad_user_password": 14,
		// auth-sim Keycloak: bootstrap admin, the "airlock" client's secret, shared test user password.
		"kc_admin_password": 20, "oidc_client_secret": 32, "kc_user_password": 14,
		// SCIM bearer token (the IdP's provisioning connector sends it; only the Core reads it).
		"scim_token": 40}
	for name, n := range files {
		p := filepath.Join(dir, name)
		if name == "core_api_secret" && apiDir != "" {
			if err := os.MkdirAll(apiDir, 0o755); err != nil {
				return err
			}
			p = filepath.Join(apiDir, name)
		}
		if _, err := os.Stat(p); err == nil {
			continue
		}
		v := randomString(n)
		if name == "registry_credentials_key" {
			v = registry.GenerateKey()
		}
		if strings.HasPrefix(name, "ad_") || strings.HasPrefix(name, "ldap_") {
			v += "-7Qx" // AD password complexity: upper, lower, digit and symbol, whatever the random part holds
		}
		if err := os.WriteFile(p, []byte(v+"\n"), 0o644); err != nil {
			return err
		}
		owner(p)
		fmt.Println("created", p)
	}
	if regDir != "" {
		return writeHtpasswd(regDir, map[string]string{"airlock": filepath.Join(dir, "registry_password"),
			"airlock-dev": filepath.Join(dir, "registry_dev_password")})
	}
	return nil
}

// writeHtpasswd (re)writes the registry's htpasswd file from the users' password files. The dev registry has two
// users, so two named registries (feeds) on the same host use different logins.
func writeHtpasswd(regDir string, users map[string]string) error {
	names := make([]string, 0, len(users))
	for u := range users {
		names = append(names, u)
	}
	sort.Strings(names)
	var out strings.Builder
	for _, u := range names {
		pw, err := os.ReadFile(users[u])
		if err != nil {
			return err
		}
		h, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(string(pw))), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		out.WriteString(u + ":" + string(h) + "\n")
	}
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(regDir, "htpasswd"), []byte(out.String()), 0o644)
}

func randomString(n int) string {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func serve() error {
	log := logx.New("core")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfgPath := env("AIRLOCK_CONFIG", "/etc/airlock/airlock.jsonc")
	cfg, sum, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("config %s: %w", cfgPath, err)
	}
	secretB, err := os.ReadFile(env("AIRLOCK_CORE_SECRET_FILE", "/secrets/core_api_secret"))
	if err != nil {
		return fmt.Errorf("core secret: %w", err)
	}
	secret := strings.TrimSpace(string(secretB))
	if len(secret) < 16 {
		return errors.New("core secret too short")
	}
	dbCfg, err := store.ConfigFromEnv()
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, dbCfg, log)
	if err != nil {
		return err
	}
	defer db.Close()

	auditFile := env("AIRLOCK_AUDIT_FILE", cfg.Server.AuditFile)
	sink, err := audit.New(db, auditFile, log.With("stream", "audit"))
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}

	rt, st, err := kubeDrivers(cfg)
	if err != nil {
		return err
	}

	users := &auth.Store{DB: db}
	set := &auth.Set{Accounts: users}
	switch {
	case cfg.Auth.LDAP != nil:
		l, err := auth.NewLDAP(cfg.Auth.LDAP, log.With("provider", "ldap"))
		if err != nil {
			return err
		}
		set.External = l
	case cfg.Auth.OIDC != nil:
		o, err := auth.NewOIDC(cfg.Auth.OIDC, log.With("provider", "oidc"))
		if err != nil {
			return err
		}
		set.External = o
	}
	if cfg.Auth.SCIM != nil {
		if _, err := os.Stat(cfg.Auth.SCIM.TokenFile); err != nil {
			return fmt.Errorf("auth.scim.token_file: %w", err)
		}
	}
	log.Info("auth providers", "static", true, "external", cfg.Auth.External(), "scim", cfg.Auth.SCIM != nil)
	a := &app.App{DB: db, RT: rt, Storage: st, Pool: cfg.Storage.Pools[0].Name, Users: users, Auth: set, Audit: sink, Log: log,
		ServerName: orDefault(cfg.Server.Name, "airlock"), SSHHint: cfg.Server.SSHHint, WebURL: cfg.Server.WebURL, SCIM: cfg.Auth.SCIM,
		RegistryUI: cfg.Registry.UIManaged}
	if len(cfg.Registry.CredentialsKeyFiles) > 0 {
		// UI-entered registry credentials (Q42). A missing or bad key file stops the Core only when the UI may add
		// registries; otherwise stored credentials are flagged as unreadable.
		kr, err := registry.LoadKeyring(cfg.Registry.CredentialsKeyFiles)
		if err != nil && cfg.Registry.UIManaged {
			return fmt.Errorf("registry.credentials_key_files: %w", err)
		}
		if err != nil {
			log.Error("registry credentials key unusable", "error", err.Error())
		}
		a.Keyring = kr
	}
	if ks, ok := st.(*storage.Kubernetes); ok {
		ks.Audit = func(ctx context.Context, user string, data map[string]any) {
			sink.Emit(ctx, audit.Event{Type: "volume.prepared", User: user, Channel: "system", Data: data})
		}
	}
	if !st.HardQuota() {
		log.Warn("storage pool has hard_quota: false: home sizes are soft quotas measured by the Core (dev-only fallback)")
	}
	if err := a.ApplyConfig(ctx, cfg); err != nil {
		return fmt.Errorf("apply config: %w", err)
	}
	a.RekeyCredentials(ctx)
	a.StartupRecovery(ctx)

	go func() {
		pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := rt.Ping(pctx); err != nil {
			log.Error("kubernetes: the runtime is not usable yet", "error", err.Error())
		} else {
			log.Info("kubernetes: API reachable, permissions ok", "namespace", cfg.Runtime.Kubernetes.Namespace)
		}
	}()
	go rt.WatchSessions(ctx, a.NudgeReconciler)
	go a.RunReconciler(ctx)
	go config.Watch(ctx, cfgPath, 3*time.Second, sum, log, func(f *config.File) {
		if !config.SameAuth(f.Auth, cfg.Auth) || f.Server.WebURL != cfg.Server.WebURL {
			log.Warn("the auth and server sections are read at start-up only; restart the Core to apply the change")
		}
		if f.Registry.UIManaged != cfg.Registry.UIManaged || strings.Join(f.Registry.CredentialsKeyFiles, "\n") != strings.Join(cfg.Registry.CredentialsKeyFiles, "\n") {
			log.Warn("registry.ui_managed and registry.credentials_key_files are read at start-up only; restart the Core to apply the change")
		}
		if err := a.ApplyConfig(context.Background(), f); err != nil {
			log.Error("apply config", "error", err.Error())
		}
	})

	srv := &http.Server{
		Addr:              env("AIRLOCK_LISTEN", ":7000"),
		Handler:           (&server.Server{App: a, Secret: secret, Log: log}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	log.Info("airlock-core listening", "addr", srv.Addr, "runtime", rt.Name(), "storage", st.Name(), "version", app.Version)
	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// kubeDrivers builds the Kubernetes client and the runtime and storage drivers from the bootstrap config.
func kubeDrivers(cfg *config.File) (*kubernetes.Driver, storage.Driver, error) {
	k := cfg.Runtime.Kubernetes
	var kc kube.Config
	var err error
	if k.Kubeconfig != "" {
		kc, err = kube.FromKubeconfig(k.Kubeconfig, k.Context)
	} else {
		kc, err = kube.InCluster()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("kubernetes: %w", err)
	}
	client := kube.New(kc)
	pool := cfg.Storage.Pools[0]
	var tols []kube.Toleration
	for _, t := range k.Tolerations {
		tols = append(tols, kube.Toleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: t.Effect})
	}
	var dns *kube.DNSConfig
	if k.DNSConfig != nil {
		dns = &kube.DNSConfig{Nameservers: k.DNSConfig.Nameservers, Searches: k.DNSConfig.Searches}
		for _, o := range k.DNSConfig.Options {
			dns.Options = append(dns.Options, kube.DNSConfigOption{Name: o.Name, Value: o.Value})
		}
	}
	rt := kubernetes.New(client, kubernetes.Options{Namespace: k.Namespace, InitImage: k.InitImage, ServiceAccount: k.ServiceAccount,
		PullSecretPrefix: k.PullSecretPrefix, RuntimeClass: k.RuntimeClass, PriorityClass: k.PriorityClass, NodeSelector: k.NodeSelector,
		Tolerations: tols, DNSConfig: dns, EphemeralStorage: k.EphemeralStorage, TmpSize: k.TmpSize, OutageGrace: k.Grace(),
		HostUsers: k.HostUsers, AccessMode: pool.AccessMode})
	st := &storage.Kubernetes{C: client, Namespace: k.Namespace, StorageClass: pool.Kubernetes.StorageClass, AccessMode: pool.AccessMode,
		Hard: pool.Hard(), HelperImage: k.InitImage, NodeSelector: k.NodeSelector, Tolerations: tols, ServiceAccount: k.ServiceAccount}
	return rt, st, nil
}
