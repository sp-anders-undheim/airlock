package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"

	"airlock/internal/api"
	"airlock/internal/core/catalogue"
	"airlock/internal/core/config"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime"
	"airlock/internal/core/sessions"
	"airlock/internal/core/settings"
	"airlock/internal/core/storage"
	"airlock/internal/logx"
)

type sessRow struct {
	ID, UserID                                 int64
	Username                                   string
	UID                                        int
	DisplayName                                string
	Roles                                      []string
	Number                                     int
	Name, Image, Tag, Repository, Digest       string
	Registry, Path                             string
	Custom                                     bool
	Version, State                             string
	Generation                                 int
	ContainerID                                string
	CPUs                                       float64
	MemoryMiB                                  int
	CreatedAt                                  time.Time
	StartedAt, EndedAt                         sql.NullTime
	EndedReason, EndedDetail                   string
	NoticePending, Attached                    bool
	AttachID, AttachChannel, AttachClient      string
	AttachIP                                   string
	AttachedAt, DetachedAt, LastUsedAt         sql.NullTime
	Steps                                      []byte
	Error, ErrorRef, NewerDigest, NewerVersion string
	NewerCreated                               sql.NullTime
	TagDeprecated                              bool
	TagEOL, NewestTag                          string
}

const sessionCols = `s.id, s.user_id, u.username, u.uid, u.display_name, u.roles, s.number, s.name, s.image, s.tag, s.repository,
 s.digest, s.version, s.state, s.generation, s.container_id, s.cpus, s.memory_mib, s.created_at, s.started_at, s.ended_at,
 s.ended_reason, s.ended_detail, s.notice_pending, s.attached, s.attach_id, s.attach_channel, s.attach_client, s.attach_ip,
 s.attached_at, s.detached_at, s.last_used_at, s.steps, s.error, s.error_ref, s.newer_digest, s.newer_version, s.newer_created,
 s.registry, s.path, s.custom,
 COALESCE(ct.deprecated, FALSE), COALESCE(to_char(ct.eol, 'YYYY-MM-DD'), ''),
 CASE WHEN ct.deprecated THEN COALESCE((SELECT n.tag FROM image_tags n WHERE n.image_id=ct.image_id AND n.state='approved'
   AND NOT n.deprecated AND (n.eol IS NULL OR n.eol >= current_date) ORDER BY n.published_at DESC NULLS LAST, n.position LIMIT 1), '') ELSE '' END`

// sessionFrom joins the session's catalogue tag (deprecation shown on running sessions, Q41).
const sessionFrom = ` FROM sessions s JOIN users u ON u.id=s.user_id
 LEFT JOIN LATERAL (SELECT t.image_id, t.deprecated, t.eol FROM images i JOIN image_tags t ON t.image_id=i.id
   WHERE NOT s.custom AND i.name=s.image AND t.tag=s.tag AND t.state='approved' LIMIT 1) ct ON TRUE`

func (a *App) querySessions(ctx context.Context, where string, args ...any) ([]sessRow, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+sessionCols+sessionFrom+` WHERE `+where+` ORDER BY s.user_id, s.number`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sessRow
	for rows.Next() {
		var r sessRow
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.UID, &r.DisplayName, pq.Array(&r.Roles), &r.Number, &r.Name, &r.Image,
			&r.Tag, &r.Repository, &r.Digest, &r.Version, &r.State, &r.Generation, &r.ContainerID, &r.CPUs, &r.MemoryMiB,
			&r.CreatedAt, &r.StartedAt, &r.EndedAt, &r.EndedReason, &r.EndedDetail, &r.NoticePending, &r.Attached, &r.AttachID,
			&r.AttachChannel, &r.AttachClient, &r.AttachIP, &r.AttachedAt, &r.DetachedAt, &r.LastUsedAt, &r.Steps, &r.Error,
			&r.ErrorRef, &r.NewerDigest, &r.NewerVersion, &r.NewerCreated, &r.Registry, &r.Path, &r.Custom,
			&r.TagDeprecated, &r.TagEOL, &r.NewestTag); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (a *App) getSession(ctx context.Context, userID int64, number int) (*sessRow, error) {
	list, err := a.querySessions(ctx, `s.user_id=$1 AND s.number=$2`, userID, number)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errf(http.StatusNotFound, "no_session", "no session #%d", number)
	}
	return &list[0], nil
}

func (r *sessRow) toAPI(pol api.Policy, now time.Time) api.Session {
	s := api.Session{
		Number: r.Number, Name: r.Name, Image: r.Image, Tag: r.Tag, Ref: r.Image + ":" + r.Tag, Repository: r.Repository,
		Digest: r.Digest, Version: r.Version, State: r.State, Attached: r.Attached, CreatedAt: r.CreatedAt,
		StartedAt: nullTime(r.StartedAt), DetachedAt: nullTime(r.DetachedAt), EndedAt: nullTime(r.EndedAt),
		LastUsedAt: nullTime(r.LastUsedAt), AttachedAt: nullTime(r.AttachedAt), EndedReason: r.EndedReason,
		Notice: r.NoticePending && r.State == api.StateEnded, Error: r.Error, ErrorRef: r.ErrorRef,
		CPUs: r.CPUs, MemoryMiB: r.MemoryMiB, AttachChannel: r.AttachChannel, AttachClient: r.AttachClient, AttachIP: r.AttachIP,
	}
	if r.State == api.StateEnded {
		policyText := ""
		if r.EndedReason == api.ReasonIdleTimeout {
			policyText = strings.TrimPrefix(pol.Text, settings.PolicyIdleTimeout+" ")
		}
		s.EndedText = sessions.ReasonText(r.EndedReason, r.EndedDetail, policyText)
	}
	if r.State == api.StateRunning && r.NewerDigest != "" && r.NewerDigest != r.Digest {
		s.NewerDigest, s.NewerVersion, s.NewerCreated = r.NewerDigest, r.NewerVersion, nullTime(r.NewerCreated)
	}
	s.TagDeprecated, s.TagEOL = r.TagDeprecated, r.TagEOL
	if r.NewestTag != r.Tag {
		s.NewestTag = r.NewestTag
	}
	if r.State == api.StateRunning && !r.Attached && pol.IdlePolicy == settings.PolicyIdleTimeout {
		base := r.DetachedAt
		if !base.Valid {
			base = r.StartedAt
		}
		if base.Valid {
			t := base.Time.Add(time.Duration(pol.IdleTimeoutSec) * time.Second)
			s.IdleEndsAt = &t
		}
	}
	_ = json.Unmarshal(r.Steps, &s.Steps)
	_ = now
	return s
}

// ListSessions returns the caller's sessions.
func (a *App) ListSessions(ctx context.Context, act *Actor) ([]api.Session, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.querySessions(ctx, `s.user_id=$1`, act.UserID)
	if err != nil {
		return nil, err
	}
	pol := policyOf(snap)
	now := time.Now()
	out := make([]api.Session, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].toAPI(pol, now))
	}
	return out, nil
}

// GetSession returns one of the caller's sessions.
func (a *App) GetSession(ctx context.Context, act *Actor, number int) (*api.Session, error) {
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return nil, err
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	s := r.toAPI(policyOf(snap), time.Now())
	return &s, nil
}

var sessionNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{0,32}$`)

// imageChoice is what a new session runs: registry key + path, the full reference (without tag) and the tag.
type imageChoice struct {
	Name, Registry, Path, Repository, Tag string
	Custom                                bool
}

// resolveImage checks that the caller may start image:tag (catalogue, roles, approval, end of life).
func (a *App) resolveImage(ctx context.Context, act *Actor, image, tag string) (*imageChoice, error) {
	image = strings.TrimSpace(image)
	if tag == "" {
		tag = "latest"
	}
	if !config.ValidTag(tag) {
		return nil, errf(http.StatusBadRequest, "bad_tag", "invalid tag %q", tag)
	}
	if strings.Contains(image, "/") {
		if !act.ID.Has("image:custom") {
			return nil, errf(http.StatusForbidden, "forbidden", "custom image paths need the image:custom permission")
		}
		key, path, ok := "", "", config.ValidRepository(image)
		if ok {
			key, path, ok = a.registryForRef(ctx, image)
		}
		if !ok {
			return nil, errf(http.StatusBadRequest, "bad_image", "image path %q is not in an approved registry", image)
		}
		return &imageChoice{Name: image[strings.LastIndex(image, "/")+1:], Registry: key, Path: path, Repository: a.imageRef(ctx, key, path), Tag: tag, Custom: true}, nil
	}
	var id int64
	var key, path string
	var roles []string
	err := a.DB.QueryRowContext(ctx, `SELECT id, registry, path, roles FROM images WHERE name=$1 AND approved`, image).Scan(&id, &key, &path, pq.Array(&roles))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusNotFound, "unknown_image", "no approved image %q", image)
	}
	if err != nil {
		return nil, err
	}
	if len(roles) > 0 && !intersects(roles, act.ID.Roles) {
		return nil, errf(http.StatusForbidden, "image_restricted", "image %q is restricted to other roles", image)
	}
	var eol sql.NullTime
	err = a.DB.QueryRowContext(ctx, `SELECT eol FROM image_tags WHERE image_id=$1 AND tag=$2 AND state='approved'`, id, tag).Scan(&eol)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusNotFound, "unknown_tag", "%s has no approved tag %q", image, tag)
	}
	if err != nil {
		return nil, err
	}
	if eol.Valid && !time.Now().Before(eol.Time.AddDate(0, 0, 1)) {
		return nil, errf(http.StatusConflict, "end_of_life", "%s:%s reached its end of life on %s and can't be used for new sessions",
			image, tag, eol.Time.Format("2006-01-02"))
	}
	repo := a.imageRef(ctx, key, path)
	if repo == "" {
		return nil, errf(http.StatusBadGateway, "unknown_registry", "registry %q of image %s is not configured", key, image)
	}
	return &imageChoice{Name: image, Registry: key, Path: path, Repository: repo, Tag: tag}, nil
}

func intersects(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

// homeCheck returns an error if the user's home is full (soft quota).
func (a *App) homeCheck(ctx context.Context, act *Actor, lim api.Limits) error {
	var used int64
	err := a.DB.QueryRowContext(ctx, `SELECT used_bytes FROM volumes WHERE user_id=$1`, act.UserID).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if lim.HomeBytes > 0 && used >= lim.HomeBytes {
		e := errf(http.StatusConflict, "home_full", "Your home is full (%s of %s). Free up space before starting a new session.", fmtBytes(used), fmtBytes(lim.HomeBytes))
		return e
	}
	return nil
}

func fmtBytes(n int64) string {
	g := float64(n) / (1 << 30)
	if g >= 0.1 {
		return strconv.FormatFloat(g, 'f', 1, 64) + " GiB"
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 0, 64) + " MiB"
}

// CreateSession starts a new session (UX §2.3). The container is created asynchronously; poll the session.
func (a *App) CreateSession(ctx context.Context, act *Actor, req api.CreateSessionRequest) (*api.Session, error) {
	if !act.ID.Has("session:use") {
		return nil, errf(http.StatusForbidden, "forbidden", "you may not use sessions")
	}
	name := strings.TrimSpace(req.Name)
	if !sessionNameRe.MatchString(name) {
		return nil, errf(http.StatusBadRequest, "bad_name", "names may use letters, digits, - _ . (max 32)")
	}
	img, err := a.resolveImage(ctx, act, req.Image, req.Tag)
	if err != nil {
		return nil, err
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	lim := a.limits(snap, act.ID.Username, act.ID.Roles)
	if err := a.homeCheck(ctx, act, lim); err != nil {
		return nil, err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, act.UserID); err != nil {
		return nil, err
	}
	states, numbers, err := userStates(ctx, tx, act.UserID)
	if err != nil {
		return nil, err
	}
	if err := sessions.CheckLimit(states, lim.MaxSessions); err != nil {
		return nil, a.limitError(len(states), states, lim.MaxSessions)
	}
	num := sessions.LowestFreeNumber(numbers)
	steps, _ := json.Marshal(initialSteps(img, act.ID.Username))
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO sessions (user_id, number, name, image, tag, repository, registry, path, custom, state, cpus, memory_mib, steps)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'starting',$10,$11,$12) RETURNING id`, act.UserID, num, name, img.Name, img.Tag, img.Repository,
		img.Registry, img.Path, img.Custom, lim.CPUs, lim.MemoryMiB, steps).Scan(&id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Audit.Emit(ctx, act.audit("session.create", map[string]any{"session": num, "image": img.Name + ":" + img.Tag, "name": name, "session_id": id}))
	go a.launch(logx.WithRequestID(context.Background(), logx.RequestID(ctx)), id, 0, "")
	return a.GetSession(ctx, act, num)
}

func (a *App) limitError(_ int, states []string, max int) error {
	n := 0
	for _, s := range states {
		if sessions.Counts(s) {
			n++
		}
	}
	e := errf(http.StatusConflict, "limit", "You already have %d of %d sessions.", n, max)
	e.Details = map[string]any{"active": n, "max": max}
	return e
}

type queryer interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func userStates(ctx context.Context, q queryer, userID int64) (states []string, numbers []int, err error) {
	rows, err := q.QueryContext(ctx, `SELECT state, number FROM sessions WHERE user_id=$1`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, nil, err
		}
		states = append(states, s)
		numbers = append(numbers, n)
	}
	return states, numbers, rows.Err()
}

func initialSteps(img *imageChoice, user string) []api.Step {
	name := shortRepo(img.Repository) + ":" + img.Tag
	return []api.Step{
		{Name: "Checking quota", Status: "done"},
		{Name: "Resolving " + name, Status: "pending"},
		{Name: "Preparing home /home/" + user, Status: "pending"},
		{Name: "Pulling " + name, Status: "pending"},
		{Name: "Starting container", Status: "pending"},
	}
}

// Launch steps (indexes into initialSteps).
const (
	stepResolve = 1
	stepHome    = 2
	stepPull    = 3
	stepStart   = 4
)

func shortRepo(repo string) string {
	parts := strings.Split(repo, "/")
	if len(parts) >= 2 && strings.ContainsAny(parts[0], ".:") {
		return strings.Join(parts[1:], "/")
	}
	return repo
}

// launch pulls the image, prepares home and starts the container for session id/generation. pin is a digest to
// use instead of the tag ("keep current version").
func (a *App) launch(ctx context.Context, id int64, gen int, pin string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	log := logx.L(ctx).With("session_id", id)
	list, err := a.querySessions(ctx, `s.id=$1`, id)
	if err != nil || len(list) == 0 {
		log.Error("launch: session vanished")
		return
	}
	r := list[0]
	var steps []api.Step
	_ = json.Unmarshal(r.Steps, &steps)
	if len(steps) < 5 {
		steps = initialSteps(&imageChoice{Repository: r.Repository, Tag: r.Tag}, r.Username)
	}
	var mu sync.Mutex
	lastWrite := time.Time{}
	save := func(force bool) {
		mu.Lock()
		defer mu.Unlock()
		if !force && time.Since(lastWrite) < 300*time.Millisecond {
			return
		}
		lastWrite = time.Now()
		b, _ := json.Marshal(steps)
		_, _ = a.DB.ExecContext(ctx, `UPDATE sessions SET steps=$3 WHERE id=$1 AND generation=$2 AND state='starting'`, id, gen, b)
	}
	fail := func(step int, userMsg string, err error) {
		ref := newRef()
		mu.Lock()
		if step >= 0 && step < len(steps) {
			steps[step].Status = "failed"
			steps[step].Detail = "FAILED"
		}
		mu.Unlock()
		save(true)
		log.Error("session start failed", "step", step, "error", err.Error(), "ref", ref)
		res, err2 := a.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE sessions SET state='ended', ended_at=now(), ended_reason='error', ended_detail=$3,
			error=$3, error_ref=$4, notice_pending=FALSE, attached=FALSE WHERE id=$1 AND generation=$2 AND state='starting'`, id, gen, userMsg, ref)
		if n, _ := rowsAffected(res, err2); n == 1 {
			a.Audit.Emit(ctx, auditSys("session.start_failed", r.Username, map[string]any{"session": r.Number, "image": r.Image + ":" + r.Tag, "error": err.Error(), "ref": ref}))
		}
	}
	stillStarting := func() bool {
		var st string
		var g int
		if err := a.DB.QueryRowContext(ctx, `SELECT state, generation FROM sessions WHERE id=$1`, id).Scan(&st, &g); err != nil {
			return false
		}
		return st == api.StateStarting && g == gen
	}

	// 1: resolve the reference through the registry client (digest, version); the kubelet pulls later.
	ref := r.Tag
	if pin != "" {
		ref = pin
	}
	steps[stepResolve].Status = "running"
	save(true)
	auth, err := a.pullAuth(ctx, r.Registry)
	if err != nil {
		fail(stepResolve, fmt.Sprintf("Pull failed: %s. Nothing was created. Ask an administrator to check the registry.", cleanErr(err)), err)
		return
	}
	info, err := a.lookupImage(ctx, r.Registry, r.Path, ref)
	if err != nil {
		fail(stepResolve, fmt.Sprintf("Pull failed: %s. Nothing was created. The registry may be busy; try again in a minute.", cleanErr(err)), err)
		return
	}
	steps[stepResolve].Status, steps[stepResolve].Detail = "done", "done"
	if info.Digest == "" && pin != "" {
		info.Digest = pin
	}
	image := r.Repository + ":" + r.Tag
	if info.Digest != "" {
		image = r.Repository + "@" + info.Digest
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE sessions SET digest=$2, version=$3,
		newer_digest=CASE WHEN newer_digest=$2 THEN '' ELSE newer_digest END WHERE id=$1`, id, info.Digest, info.Version); err != nil {
		log.Warn("record digest", "error", err.Error())
	}
	secret, err := a.RT.EnsurePullSecret(ctx, r.Registry, auth)
	if err != nil {
		fail(stepResolve, "Pull failed: the pull credentials could not be stored in the cluster. Ask an administrator.", err)
		return
	}
	steps[stepHome].Status = "running"
	save(true)
	if !stillStarting() {
		return
	}

	// Starts of one user are serialised: with ReadWriteOnce homes two first sessions must not race onto two nodes.
	unlock := a.lockUser(r.UserID)
	defer unlock()

	// 2: home volume
	snap, err := a.Snapshot(ctx)
	if err != nil {
		fail(stepHome, "Could not read settings.", err)
		return
	}
	vol, err := a.ensureHome(ctx, r.UserID, r.Username, r.UID, int64(snap.Quota("home_gib", r.Username, r.Roles)*(1<<30)))
	if err != nil {
		fail(stepHome, "Could not prepare your home directory.", err)
		return
	}
	steps[stepHome].Status, steps[stepHome].Detail = "done", "done"
	steps[stepPull].Status = "running"
	save(true)

	// 3: pod (the kubelet pulls, then the container starts)
	homeDir := "/home/" + r.Username
	cname := fmt.Sprintf("airlock-s%d-g%d", id, gen)
	spec := runtime.Spec{
		Name: cname, Image: image, PullSecret: secret, Hostname: hostname(r.Image, r.Number), Username: r.Username, DisplayName: r.DisplayName,
		UID: r.UID, GID: r.UID, HomeDir: homeDir,
		Mounts: []runtime.Mount{a.Storage.MountSpec(vol, homeDir)},
		CPUs:   r.CPUs, MemoryBytes: int64(r.MemoryMiB) << 20,
		Env: []string{"HOME=" + homeDir, "USER=" + r.Username, "LOGNAME=" + r.Username, "TERM=xterm-256color", "LANG=C.UTF-8",
			"AIRLOCK_USER=" + r.Username, "AIRLOCK_IMAGE=" + r.Image + ":" + r.Tag, "AIRLOCK_SESSION=" + strconv.Itoa(r.Number),
			"AIRLOCK_SESSION_NAME=" + r.Name, "AIRLOCK_VERSION=" + info.Version},
		Labels: map[string]string{runtime.LabelManaged: "true", runtime.LabelUser: r.Username, runtime.LabelSession: strconv.FormatInt(id, 10),
			runtime.LabelNumber: strconv.Itoa(r.Number), runtime.LabelGeneration: strconv.Itoa(gen)},
	}
	// Recorded first, so the reconciler never takes the pod for a leftover.
	if _, err := a.DB.ExecContext(ctx, `UPDATE sessions SET container_id=$3 WHERE id=$1 AND generation=$2`, id, gen, cname); err != nil {
		log.Warn("record container", "error", err.Error())
	}
	cid, err := a.RT.Create(ctx, spec)
	if err != nil {
		fail(stepPull, "Could not create the session: "+cleanErr(err)+".", err)
		return
	}
	if !stillStarting() {
		_ = a.RT.Stop(context.WithoutCancel(ctx), cid)
		return
	}
	sctx, scancel := context.WithTimeout(ctx, 10*time.Minute)
	err = a.RT.Start(sctx, cid, func(p runtime.Progress) {
		mu.Lock()
		switch p.Phase {
		case "pulling":
			steps[stepPull].Detail = p.Detail
		case "pulled":
			if steps[stepPull].Status == "running" {
				steps[stepPull].Status, steps[stepPull].Detail = "done", "done"
				steps[stepStart].Status = "running"
			}
		}
		mu.Unlock()
		save(false)
	})
	scancel()
	if err != nil {
		_ = a.RT.Stop(context.WithoutCancel(ctx), cid)
		var se *runtime.StartError
		switch {
		case errors.As(err, &se) && se.Kind == "pull":
			fail(stepPull, fmt.Sprintf("Pull failed: %s. Nothing was kept. Ask an administrator to check the image and the registry.", cleanErr(err)), err)
		case errors.As(err, &se) && se.Kind == "unschedulable_home":
			fail(stepStart, se.Msg, err)
		default:
			fail(stepStart, "Could not start the container: "+cleanErr(err)+".", err)
		}
		return
	}
	for i := stepPull; i <= stepStart; i++ {
		steps[i].Status, steps[i].Detail = "done", "done"
	}
	b, _ := json.Marshal(steps)
	res, err := a.DB.ExecContext(ctx, `UPDATE sessions SET state='running', started_at=now(), steps=$3, detached_at=now()
		WHERE id=$1 AND generation=$2 AND state='starting'`, id, gen, b)
	if n, _ := rowsAffected(res, err); n != 1 {
		_ = a.RT.Stop(context.WithoutCancel(ctx), cid)
		return
	}
	a.Audit.Emit(ctx, auditSys("session.started", r.Username, map[string]any{"session": r.Number, "image": r.Image + ":" + r.Tag,
		"digest": info.Digest, "container": cname}))
}

// resolvedImage is what Airlock records about a session image.
type resolvedImage struct {
	Digest, Version string
}

// lookupImage reads the digest and version of path:ref from the registry (no pull; the kubelet pulls).
func (a *App) lookupImage(ctx context.Context, key, path, ref string) (resolvedImage, error) {
	c, err := a.registryClient(ctx, key)
	if err != nil {
		return resolvedImage{}, err
	}
	rctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cfg, err := c.ImageConfig(rctx, path, ref, registry.DefaultPlatform)
	a.cat.noteRateLimit(key, err)
	if err != nil {
		return resolvedImage{}, err
	}
	d := cfg.Digest
	if strings.HasPrefix(ref, "sha256:") {
		d = ref
	}
	return resolvedImage{Digest: d, Version: catalogue.Detect(catalogue.ContractLabels(cfg.Labels)).Version}, nil
}

// lockUser serialises session starts of one user (Core is a single replica, strategy Recreate).
func (a *App) lockUser(userID int64) func() {
	v, _ := a.startLocks.LoadOrStore(userID, &sync.Mutex{})
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

func rowsAffected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func cleanErr(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return strings.TrimRight(s, ".")
}

func hostname(image string, n int) string {
	h := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(image))
	if len(h) > 40 {
		h = h[:40]
	}
	return fmt.Sprintf("%s-%d", h, n)
}

// ensureHome records the user's home volume (named by UID, Q52) and makes sure it exists and is prepared. The
// storage driver's Ensure is idempotent (one GET when ready), so a volume lost in the backend is recreated.
func (a *App) ensureHome(ctx context.Context, userID int64, user string, uid int, size int64) (string, error) {
	name := storage.VolumeName(uid)
	var prepared bool
	err := a.DB.QueryRowContext(ctx, `INSERT INTO volumes (user_id, name, pool) VALUES ($1,$2,$3)
		ON CONFLICT (user_id) DO UPDATE SET name=volumes.name RETURNING name, prepared`, userID, name, a.Pool).Scan(&name, &prepared)
	if err != nil {
		return "", err
	}
	if err := a.Storage.Ensure(ctx, storage.Volume{Name: name, Pool: a.Pool, User: user, UID: uid, GID: uid, SizeBytes: size}); err != nil {
		return "", err
	}
	if !prepared {
		_, err = a.DB.ExecContext(ctx, `UPDATE volumes SET prepared=TRUE WHERE user_id=$1`, userID)
		a.Audit.Emit(ctx, auditSys("volume.created", user, map[string]any{"volume": name, "pool": a.Pool, "size_bytes": size}))
	}
	return name, err
}

// endSession ends a session: the record becomes "ended" first (so a running launch notices), then the container
// is stopped and removed.
func (a *App) endSession(ctx context.Context, r *sessRow, reason, detail string, act *Actor) bool {
	ctx = context.WithoutCancel(ctx)
	res, err := a.DB.ExecContext(ctx, `UPDATE sessions SET state='ended', ended_at=now(), ended_reason=$2, ended_detail=$3,
		notice_pending=$4, attached=FALSE, attach_id='', newer_digest='' WHERE id=$1 AND state<>'ended'`, r.ID, reason, detail, sessions.NoticeFor(reason))
	n, _ := rowsAffected(res, err)
	if r.ContainerID != "" {
		sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := a.RT.Stop(sctx, r.ContainerID); err != nil && !runtime.IsNotFound(err) {
			a.Log.Warn("stop container", "container", r.ContainerID, "error", err.Error())
		}
		cancel()
	}
	if n == 1 {
		data := map[string]any{"session": r.Number, "image": r.Image + ":" + r.Tag, "reason": reason, "session_id": r.ID}
		if detail != "" {
			data["detail"] = detail
		}
		ev := auditSys("session.end", r.Username, data)
		if act != nil {
			ev.Channel, ev.IP = act.Channel, act.IP
			data["by"] = act.ID.Username
		}
		a.Audit.Emit(ctx, ev)
	}
	return n == 1
}

// StopSession ends a running (or starting) session on the user's request.
func (a *App) StopSession(ctx context.Context, act *Actor, number int) error {
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return err
	}
	if _, err := sessions.Next(r.State, sessions.EvStop); err != nil {
		return errf(http.StatusConflict, "bad_state", "#%d is %s; only running sessions can be stopped", number, r.State)
	}
	a.Audit.Emit(ctx, act.audit("session.stop", map[string]any{"session": number, "image": r.Image + ":" + r.Tag}))
	a.endSession(ctx, r, api.ReasonUserStop, "", act)
	return nil
}

// RemoveSession deletes an ended session from the list.
func (a *App) RemoveSession(ctx context.Context, act *Actor, number int) error {
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return err
	}
	if _, err := sessions.Next(r.State, sessions.EvRemove); err != nil {
		return errf(http.StatusConflict, "bad_state", "#%d is %s; only ended sessions can be removed", number, r.State)
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id=$1 AND state='ended'`, r.ID); err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("session.remove", map[string]any{"session": number, "image": r.Image + ":" + r.Tag}))
	return nil
}

// RenameSession renames a session.
func (a *App) RenameSession(ctx context.Context, act *Actor, number int, name string) error {
	name = strings.TrimSpace(name)
	if !sessionNameRe.MatchString(name) {
		return errf(http.StatusBadRequest, "bad_name", "names may use letters, digits, - _ . (max 32)")
	}
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return err
	}
	_, err = a.DB.ExecContext(ctx, `UPDATE sessions SET name=$2 WHERE id=$1`, r.ID, name)
	a.Audit.Emit(ctx, act.audit("session.rename", map[string]any{"session": number, "name": name}))
	return err
}

// NoticeSeen clears the ended-session notice of one session (number > 0) or all sessions.
func (a *App) NoticeSeen(ctx context.Context, act *Actor, number int) error {
	if number > 0 {
		_, err := a.DB.ExecContext(ctx, `UPDATE sessions SET notice_pending=FALSE WHERE user_id=$1 AND number=$2`, act.UserID, number)
		return err
	}
	_, err := a.DB.ExecContext(ctx, `UPDATE sessions SET notice_pending=FALSE WHERE user_id=$1`, act.UserID)
	return err
}

// checkNewer asks the registry whether the session's tag points to a newer image.
func (a *App) checkNewer(ctx context.Context, r *sessRow) string {
	if r.Digest == "" || strings.Contains(r.Repository, "@") {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c, err := a.registryClient(cctx, r.Registry)
	if err != nil {
		return ""
	}
	d, err := c.Digest(cctx, r.Path, r.Tag)
	if err != nil || d == "" {
		return ""
	}
	if d != r.Digest {
		_, _ = a.DB.ExecContext(ctx, `UPDATE sessions SET newer_digest=$2 WHERE id=$1`, r.ID, d)
		return d
	}
	return ""
}

// Relaunch restarts a running session or recreates an ended one (UX §1). When the tag has moved and useNewer is
// nil, a 409 "newer_available" error carries the versions so the UI can ask.
func (a *App) Relaunch(ctx context.Context, act *Actor, number int, useNewer *bool, tag string, restart bool) (*api.Session, error) {
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return nil, err
	}
	ev := sessions.EvRecreate
	if restart {
		ev = sessions.EvRestart
	}
	if _, err := sessions.Next(r.State, ev); err != nil {
		verb := map[bool]string{true: "restarted (it isn't running)", false: "recreated (it hasn't ended)"}[restart]
		return nil, errf(http.StatusConflict, "bad_state", "#%d can't be %s", number, verb)
	}
	if !restart {
		snap, err := a.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
		lim := a.limits(snap, act.ID.Username, act.ID.Roles)
		if err := a.homeCheck(ctx, act, lim); err != nil {
			return nil, err
		}
		states, _, err := userStates(ctx, a.DB, act.UserID)
		if err != nil {
			return nil, err
		}
		if sessions.CheckLimit(states, lim.MaxSessions) != nil {
			return nil, a.limitError(0, states, lim.MaxSessions)
		}
	}
	// Re-check the image: catalogue sessions follow their image (also to a new registry), custom paths need the
	// permission and a registry that still allows them.
	src := r.Repository
	if !r.Custom {
		src = r.Image
	}
	if tag != "" && tag != r.Tag {
		// Switch to another tag of the catalogue image (e.g. the newest one after a deprecation).
		if r.Custom {
			return nil, errf(http.StatusBadRequest, "bad_tag", "the tag of a custom image session can't be changed")
		}
		if _, err := a.resolveImage(ctx, act, src, tag); err != nil {
			return nil, err
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE sessions SET tag=$2, digest='', version='', newer_digest='', newer_version='', newer_created=NULL WHERE id=$1`, r.ID, tag); err != nil {
			return nil, err
		}
		r.Tag, r.Digest, r.Version, r.NewerDigest = tag, "", "", ""
	}
	img, err := a.resolveImage(ctx, act, src, r.Tag)
	if e := (*Error)(nil); !r.Custom && errors.As(err, &e) && e.Code == "unknown_image" && act.ID.Has("image:custom") {
		// The image left the catalogue: a user with image:custom may still recreate it from its path.
		img, err = a.resolveImage(ctx, act, r.Repository, r.Tag)
	}
	if err != nil && !restart {
		return nil, err
	}
	if err == nil && (img.Registry != r.Registry || img.Path != r.Path || img.Repository != r.Repository) {
		if _, err := a.DB.ExecContext(ctx, `UPDATE sessions SET registry=$2, path=$3, repository=$4, digest='' WHERE id=$1`,
			r.ID, img.Registry, img.Path, img.Repository); err != nil {
			return nil, err
		}
		r.Registry, r.Path, r.Repository, r.Digest = img.Registry, img.Path, img.Repository, ""
	}
	newer := ""
	if r.State == api.StateRunning && r.NewerDigest != "" && r.NewerDigest != r.Digest {
		newer = r.NewerDigest
	} else {
		newer = a.checkNewer(ctx, r)
	}
	pin := ""
	if newer != "" {
		if useNewer == nil {
			e := errf(http.StatusConflict, "newer_available", "A newer %s:%s is available.", r.Image, r.Tag)
			details := map[string]any{"current_digest": r.Digest, "current_version": r.Version, "newer_digest": newer}
			if r.NewerVersion != "" {
				details["newer_version"] = r.NewerVersion
			}
			if r.NewerCreated.Valid {
				details["newer_created"] = r.NewerCreated.Time
			}
			if _, ok := details["newer_version"]; !ok {
				var ver string
				var pub sql.NullTime
				if a.DB.QueryRowContext(ctx, `SELECT t.version, t.published_at FROM image_tags t JOIN images i ON i.id=t.image_id
					WHERE i.registry=$1 AND i.path=$2 AND t.tag=$3 AND t.digest=$4`, r.Registry, r.Path, r.Tag, newer).Scan(&ver, &pub) == nil {
					if ver != "" {
						details["newer_version"] = ver
					}
					if pub.Valid {
						details["newer_created"] = pub.Time
					}
				}
			}
			e.Details = details
			return nil, e
		}
		if !*useNewer {
			pin = r.Digest
		}
	} else if r.Digest != "" && useNewer != nil && !*useNewer {
		pin = r.Digest
	}
	steps, _ := json.Marshal(initialSteps(&imageChoice{Repository: r.Repository, Tag: r.Tag}, r.Username))
	var gen int
	err = a.DB.QueryRowContext(ctx, `UPDATE sessions SET state='starting', generation=generation+1, container_id='', steps=$2, error='', error_ref='',
		ended_at=NULL, ended_reason='', ended_detail='', notice_pending=FALSE, attached=FALSE, attach_id='', started_at=NULL,
		newer_digest='', newer_version='', newer_created=NULL WHERE id=$1 AND state=$3 RETURNING generation`, r.ID, steps, r.State).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusConflict, "bad_state", "#%d changed state, try again", number)
	}
	if err != nil {
		return nil, err
	}
	typ := "session.recreate"
	if restart {
		typ = "session.restart"
	}
	data := map[string]any{"session": number, "image": r.Image + ":" + r.Tag, "generation": gen}
	if newer != "" {
		data["use_newer"] = pin == ""
	}
	a.Audit.Emit(ctx, act.audit(typ, data))
	// The record is "starting" before the old pod goes: a pod deletion takes seconds on Kubernetes, and the
	// reconciler would otherwise end the session as an outage in between.
	old := ""
	if restart {
		old = r.ContainerID
	}
	lctx := logx.WithRequestID(context.Background(), logx.RequestID(ctx))
	go func() {
		if old != "" {
			sctx, cancel := context.WithTimeout(lctx, 30*time.Second)
			if err := a.RT.Stop(sctx, old); err != nil && !runtime.IsNotFound(err) {
				a.Log.Warn("restart: stop old pod", "container", old, "error", err.Error())
			}
			cancel()
		}
		a.launch(lctx, r.ID, gen, pin)
	}()
	return a.GetSession(ctx, act, number)
}
