package app

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"airlock/internal/api"
	"airlock/internal/core/catalogue"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime"
	"airlock/internal/core/settings"
)

// RunReconciler runs the background loop (Arch §2 reaper/reconciler) until ctx is done.
func (a *App) RunReconciler(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var lastSlow, lastImages, lastDiscovery time.Time
	runtimeDown := false
	for {
		if err := a.reconcileContainers(ctx); err != nil {
			if !runtimeDown {
				a.Log.Warn("reconciler: runtime unreachable", "error", err.Error())
			}
			runtimeDown = true
		} else {
			if runtimeDown {
				a.Log.Info("reconciler: runtime reachable again")
			}
			runtimeDown = false
		}
		a.enforceIdle(ctx)
		if time.Since(lastSlow) > 20*time.Second {
			lastSlow = time.Now()
			a.measureHomes(ctx)
			a.prunePullSecrets(ctx)
			a.cleanupEnded(ctx)
			a.cleanupWebSessions(ctx)
			a.ExpireAccessRequests(ctx)
			a.expireOIDCFlows(ctx)
			a.maybeSyncDirectory(ctx)
			a.recomputeAllGroupRoles(ctx)
		}
		if !runtimeDown && time.Since(lastImages) > 60*time.Second {
			lastImages = time.Now()
			a.checkImages(ctx)
			a.processEOL(ctx)
		}
		if time.Since(lastDiscovery) > 30*time.Second {
			lastDiscovery = time.Now()
			// Discovery can take a while (registry round trips): off the loop, one run at a time.
			go a.maybeDiscover(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.nudgeCh():
			time.Sleep(time.Second) // coalesce bursts of pod events
		}
	}
}

func (a *App) nudgeCh() chan struct{} {
	a.nudgeOnce.Do(func() { a.nudge = make(chan struct{}, 1) })
	return a.nudge
}

// NudgeReconciler asks for an early reconcile run (a session pod changed). Never blocks.
func (a *App) NudgeReconciler() {
	select {
	case a.nudgeCh() <- struct{}{}:
	default:
	}
}

// reconcileContainers ends sessions whose pod is gone, stopped or on a lost node (reason outage, or error for OOM;
// the pod is deleted, force-deleted on a lost node) and removes leftover pods that no live session owns.
func (a *App) reconcileContainers(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	containers, err := a.RT.List(cctx)
	if err != nil {
		return err
	}
	byID := map[string]runtime.Container{}
	for _, c := range containers {
		byID[c.ID] = c
	}
	list, err := a.querySessions(ctx, `s.state IN ('running','starting')`)
	if err != nil {
		return nil
	}
	owned := map[string]bool{}
	startingIDs := map[string]bool{}
	for i := range list {
		r := &list[i]
		if r.State == api.StateStarting {
			startingIDs[strconv.FormatInt(r.ID, 10)] = true
			if r.ContainerID != "" {
				owned[r.ContainerID] = true
			}
			if time.Since(r.CreatedAt) > 20*time.Minute && (!r.StartedAt.Valid) {
				a.endSession(ctx, r, api.ReasonError, "the session took too long to start", nil)
			}
			continue
		}
		c, ok := byID[r.ContainerID]
		if ok && c.Running {
			owned[r.ContainerID] = true
			continue
		}
		reason, detail := api.ReasonOutage, ""
		switch {
		case !ok:
			detail = "the container is gone"
		case c.Lost:
			detail = "the node " + c.Node + " is unreachable"
		case c.OOMKilled:
			reason, detail = api.ReasonError, "the container exited (out of memory)"
		}
		a.Log.Info("reconciler: session container lost", "user", r.Username, "session", r.Number, "reason", reason)
		a.endSession(ctx, r, reason, detail, nil)
	}
	for _, c := range containers {
		if owned[c.ID] || startingIDs[c.Labels[runtime.LabelSession]] {
			continue
		}
		a.Log.Info("reconciler: removing leftover container", "container", c.Name)
		_ = a.RT.Stop(cctx, c.ID)
		a.Audit.Emit(ctx, auditSys("container.removed_leftover", c.Labels[runtime.LabelUser], map[string]any{"container": c.Name}))
	}
	return nil
}

// enforceIdle applies the disconnect/idle policy (UX §1.1).
func (a *App) enforceIdle(ctx context.Context) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	policy := snap.String("session.idle_policy")
	var where string
	var args []any
	switch policy {
	case settings.PolicyIdleTimeout:
		where = `s.state='running' AND NOT s.attached AND COALESCE(s.detached_at, s.started_at) < now() - make_interval(secs => $1)`
		args = []any{snap.Duration("session.idle_timeout").Seconds()}
	case settings.PolicyStopOnDisconnect:
		// Covers detaches the relay could not handle (Core restart) and sessions never attached after start.
		where = `s.state='running' AND NOT s.attached AND COALESCE(s.detached_at, s.started_at) < now() - interval '2 minutes'`
	default:
		return
	}
	list, err := a.querySessions(ctx, where, args...)
	if err != nil {
		a.Log.Error("idle query", "error", err.Error())
		return
	}
	reason := api.ReasonIdleTimeout
	if policy == settings.PolicyStopOnDisconnect {
		reason = api.ReasonStopOnDisconnect
	}
	for i := range list {
		a.Log.Info("reconciler: ending idle session", "user", list[i].Username, "session", list[i].Number, "policy", policy)
		a.endSession(ctx, &list[i], reason, "", nil)
	}
}

// measureHomes records home usage (measured inside running sessions; the last value stays while none runs).
func (a *App) measureHomes(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	usage, err := a.Storage.Usage(cctx)
	if err != nil {
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT user_id, name FROM volumes`)
	if err != nil {
		return
	}
	type v struct {
		id   int64
		name string
	}
	var vols []v
	for rows.Next() {
		var x v
		if rows.Scan(&x.id, &x.name) == nil {
			vols = append(vols, x)
		}
	}
	rows.Close()
	for _, x := range vols {
		used, ok := usage[x.name]
		if !ok {
			continue
		}
		_, _ = a.DB.ExecContext(ctx, `UPDATE volumes SET used_bytes=$2, measured_at=now() WHERE user_id=$1`, x.id, used)
	}
}

// cleanupEnded removes ended sessions after the retention period (Q8 PoC default: 7 days).
func (a *App) cleanupEnded(ctx context.Context) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	rows, err := a.DB.QueryContext(ctx, `DELETE FROM sessions s USING users u WHERE u.id=s.user_id AND s.state='ended'
		AND s.ended_at < now() - make_interval(secs => $1) RETURNING u.username, s.number, s.image, s.tag`, snap.Duration("session.retention").Seconds())
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var user, image, tag string
		var n int
		if rows.Scan(&user, &n, &image, &tag) == nil {
			a.Audit.Emit(ctx, auditSys("session.cleanup", user, map[string]any{"session": n, "image": image + ":" + tag}))
		}
	}
}

func (a *App) cleanupWebSessions(ctx context.Context) {
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE expires_at < now()`)
}

// checkImages refreshes the digests of approved tags through the registry client (HEAD), reads the image config of
// tags that moved (version, labels, created time: no pull needed), prefetches moved tags that are still usable and
// flags running sessions whose tag moved. The outcome per registry is recorded as its connection status.
func (a *App) checkImages(ctx context.Context) {
	rows, err := a.DB.QueryContext(ctx, `SELECT t.id, t.image_id, i.name, i.registry, i.path, t.tag, t.digest, t.version, t.deprecated FROM image_tags t
		JOIN images i ON i.id=t.image_id WHERE t.state='approved' AND (t.eol IS NULL OR t.eol >= current_date)`)
	if err != nil {
		return
	}
	type tagRow struct {
		id, imageID                  int64
		name, key, path, tag, digest string
		version                      string
		deprecated                   bool
	}
	var tags []tagRow
	for rows.Next() {
		var t tagRow
		if rows.Scan(&t.id, &t.imageID, &t.name, &t.key, &t.path, &t.tag, &t.digest, &t.version, &t.deprecated) == nil {
			tags = append(tags, t)
		}
	}
	rows.Close()
	status := map[string]error{}
	moved := map[int64]bool{}
	for _, t := range tags {
		if a.cat.blocked(t.key) {
			continue
		}
		c, err := a.registryClient(ctx, t.key)
		if err != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		d, err := c.Digest(cctx, t.path, t.tag)
		cancel()
		a.cat.noteRateLimit(t.key, err)
		if prev, seen := status[t.key]; !seen || prev != nil {
			status[t.key] = err
		}
		if err != nil || d == "" {
			continue
		}
		if d == t.digest {
			_, _ = a.DB.ExecContext(ctx, `UPDATE image_tags SET checked_at=now() WHERE id=$1`, t.id)
			continue
		}
		cctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		cfg, err := c.ImageConfig(cctx, t.path, t.tag, registry.DefaultPlatform)
		cancel()
		a.cat.noteRateLimit(t.key, err)
		if err != nil {
			a.Log.Warn("image config", "registry", t.key, "path", t.path, "tag", t.tag, "error", err.Error())
			continue
		}
		labels := catalogue.ContractLabels(cfg.Labels)
		lb, _ := json.Marshal(labels)
		var created any
		if !cfg.Created.IsZero() {
			created = cfg.Created
		}
		now := time.Now()
		_, _ = a.DB.ExecContext(ctx, `UPDATE image_tags SET digest=$2, version=$3, labels=$4, created_at=$5, published_at=$6, moved_at=now(),
			checked_at=now() WHERE id=$1`, t.id, d, catalogue.Detect(labels).Version, lb, created, catalogue.PushTime(cfg.Created, now, now))
		moved[t.imageID] = true
		// No prefetch on Kubernetes: the kubelet pulls on the next session start (pre-pulling is a later optimisation).
		prefetched := false
		a.prefetchNotice.Do(func() { a.Log.Info("tag moved: no prefetch on kubernetes; the kubelet pulls on the next start") })
		if t.digest != "" {
			a.Audit.Emit(ctx, auditSys("image.tag_moved", "", map[string]any{"image": t.name, "tag": t.tag, "from_version": t.version,
				"to_version": catalogue.Detect(labels).Version, "digest": d, "prefetched": prefetched}))
		}
	}
	for key, err := range status {
		a.setRegistryStatus(ctx, key, err)
	}
	for id := range moved {
		if list, err := a.listImageInfos(ctx, `id=$1`, id); err == nil && len(list) == 1 {
			a.refreshMetadata(ctx, list[0])
		}
	}
	// Flag running sessions whose tag now points to a different digest.
	_, _ = a.DB.ExecContext(ctx, `UPDATE sessions s SET newer_digest=t.digest, newer_version=t.version, newer_created=t.published_at
		FROM images i JOIN image_tags t ON t.image_id=i.id
		WHERE s.state='running' AND i.registry=s.registry AND i.path=s.path AND t.tag=s.tag AND t.digest<>'' AND s.digest<>'' AND t.digest<>s.digest`)
	_, _ = a.DB.ExecContext(ctx, `UPDATE sessions s SET newer_digest='', newer_version='', newer_created=NULL
		FROM images i JOIN image_tags t ON t.image_id=i.id
		WHERE s.state='running' AND i.registry=s.registry AND i.path=s.path AND t.tag=s.tag AND t.digest=s.digest AND s.newer_digest<>''`)
}

// prunePullSecrets deletes session pull Secrets of registry keys that no longer exist or need none (Q55).
func (a *App) prunePullSecrets(ctx context.Context) {
	keep := map[string]bool{}
	rows, err := a.DB.QueryContext(ctx, `SELECT key FROM registries WHERE auth<>'anonymous'`)
	if err != nil {
		return
	}
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keep[k] = true
		}
	}
	rows.Close()
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := a.RT.PrunePullSecrets(cctx, keep); err != nil {
		a.Log.Debug("prune pull secrets", "error", err.Error())
	}
}
