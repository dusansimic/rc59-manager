// Package jobs runs operations (push, collect, exec, clean, verify) on the
// hosts of a classroom. A Runner starts jobs and an Executor does the work
// for one host.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

const (
	// MaxConcurrency is the upper limit of parallel hosts per job.
	MaxConcurrency = 32
	// KeepJobs is the number of jobs kept in the database.
	KeepJobs = 200
)

// Request is a job start request.
type Request struct {
	Kind        rcmv1.JobKind
	ClassroomID int64
	HostIDs     []int64
	ManageID    int64
	TargetID    int64 // 0 = none
	Params      *rcmv1.JobParams
}

// Spec is a checked job. The executor reads it and must not change it.
type Spec struct {
	JobID      int64
	Kind       rcmv1.JobKind
	Classroom  sqlc.Classroom
	Manage     sqlc.Account
	Target     *sqlc.Account // nil when the job has no target account
	Params     *rcmv1.JobParams
	Created    time.Time
	BytesTotal int64  // push: size of all sources
	CollectDir string // collect: local folder of this job (without the host name)
}

// HostTask is the work for one host.
type HostTask struct {
	Spec     *Spec
	Host     sqlc.Host
	Settings db.Settings
	// ManagePW is the password of the manage account. Read only.
	ManagePW []byte
	// Stdout and Stderr are saved in job_hosts (capped, password removed).
	Stdout, Stderr io.Writer

	report func(msg string, done, total int64)
}

// Report sends a progress event for the host.
func (t *HostTask) Report(msg string, done, total int64) {
	if t.report != nil {
		t.report(msg, done, total)
	}
}

// HostResult is the result of one host. A nil Err is success.
type HostResult struct {
	ExitCode *int
	Bytes    int64
	Err      error
}

// Executor does the work for one host. It must stop when ctx is done.
type Executor interface {
	Run(ctx context.Context, t *HostTask) HostResult
}

// ExecutorFunc makes an Executor from a function.
type ExecutorFunc func(ctx context.Context, t *HostTask) HostResult

// Run calls f.
func (f ExecutorFunc) Run(ctx context.Context, t *HostTask) HostResult { return f(ctx, t) }

// Runner starts and tracks jobs.
type Runner struct {
	store *db.Store
	kr    *keyring.Keyring
	exec  Executor

	mu     sync.Mutex
	jobs   map[int64]*jobRun
	closed bool
	wg     sync.WaitGroup
}

// NewRunner returns a runner. A nil exec uses SSH (NewSSHExecutor).
func NewRunner(store *db.Store, kr *keyring.Keyring, exec Executor) *Runner {
	if exec == nil {
		exec = NewSSHExecutor(store)
	}
	return &Runner{store: store, kr: kr, exec: exec, jobs: map[int64]*jobRun{}}
}

type jobRun struct {
	id     int64
	spec   *Spec
	hub    *Hub
	cancel context.CancelFunc
	ctx    context.Context

	settings db.Settings
	pw       []byte

	userCancel atomic.Bool
	stopOnce   sync.Once
	stopReason atomic.Value // string
}

// HasRunning reports if a job is running.
func (r *Runner) HasRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.jobs) > 0
}

// Hub returns the event hub of a running job, or nil.
func (r *Runner) Hub(id int64) *Hub {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j := r.jobs[id]; j != nil {
		return j.hub
	}
	return nil
}

// Cancel cancels a running job. It returns false when the job is not running.
func (r *Runner) Cancel(id int64) bool {
	r.mu.Lock()
	j := r.jobs[id]
	r.mu.Unlock()
	if j == nil {
		return false
	}
	j.userCancel.Store(true)
	j.cancel()
	return true
}

// Close cancels all jobs and waits for them.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	for _, j := range r.jobs {
		j.userCancel.Store(true)
		j.cancel()
	}
	r.mu.Unlock()
	r.wg.Wait()
}

// Start checks the request, saves the job and starts it in the background.
// Errors: *ValidationError, *NotFoundError, *LockedError.
func (r *Runner) Start(ctx context.Context, req Request) (int64, error) {
	params, err := normalizeParams(req)
	if err != nil {
		return 0, err
	}
	spec, hosts, err := r.load(ctx, req, params)
	if err != nil {
		return 0, err
	}
	pw, err := r.kr.Get(req.ManageID)
	if err != nil {
		if errors.Is(err, keyring.ErrLocked) {
			return 0, &LockedError{AccountID: req.ManageID}
		}
		return 0, err
	}
	settings, err := r.store.LoadSettings(ctx)
	if err != nil {
		keyring.Wipe(pw)
		return 0, err
	}
	if p := params.GetPush(); p != nil {
		if spec.BytesTotal, err = localSize(p.GetSources()); err != nil {
			keyring.Wipe(pw)
			return 0, invalidf("cannot read the sources: %v", err)
		}
	}
	paramsJSON, err := protojson.Marshal(params)
	if err != nil {
		keyring.Wipe(pw)
		return 0, err
	}

	var job sqlc.Job
	err = r.store.Tx(ctx, func(q *sqlc.Queries) error {
		p := sqlc.InsertJobParams{
			Kind: kindToDB(req.Kind), ClassroomID: &req.ClassroomID, ManageAccountID: &req.ManageID, ParamsJson: string(paramsJSON),
		}
		if req.TargetID != 0 {
			p.TargetAccountID = &req.TargetID
		}
		job, err = q.InsertJob(ctx, p)
		if err != nil {
			return err
		}
		for _, h := range hosts {
			hid := h.ID
			if err := q.UpsertJobHost(ctx, sqlc.UpsertJobHostParams{
				JobID: job.ID, HostID: &hid, Hostname: h.Hostname, Status: "pending",
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		keyring.Wipe(pw)
		return 0, fmt.Errorf("save job: %w", err)
	}
	spec.JobID = job.ID
	spec.Created = parseTime(job.CreatedAt)
	if spec.Kind == rcmv1.JobKind_JOB_KIND_COLLECT {
		root, err := settings.ExpandCollectRoot()
		if err != nil {
			root = settings.CollectRoot
		}
		spec.CollectDir = collectDir(root, spec.Classroom.Name, spec.Created, job.ID)
	}

	jctx, cancel := context.WithCancel(context.Background())
	jr := &jobRun{id: job.ID, spec: spec, hub: NewHub(job.ID, nil), cancel: cancel, ctx: jctx, settings: settings, pw: pw}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		cancel()
		keyring.Wipe(pw)
		_ = r.store.Write(context.WithoutCancel(ctx), func(q *sqlc.Queries) error {
			return q.FinishJob(ctx, sqlc.FinishJobParams{Status: "failed", ID: job.ID})
		})
		return 0, errors.New("runner is closed")
	}
	r.jobs[job.ID] = jr
	r.wg.Add(1)
	r.mu.Unlock()

	for _, h := range hosts {
		hid := h.ID
		jr.hub.Publish(&rcmv1.JobEvent{
			Hostname: h.Hostname, HostId: &hid, State: rcmv1.JobHostState_JOB_HOST_STATE_PENDING,
		})
	}
	go r.run(jr, hosts)
	return job.ID, nil
}

// load reads and checks classroom, accounts and hosts.
func (r *Runner) load(ctx context.Context, req Request, params *rcmv1.JobParams) (*Spec, []sqlc.Host, error) {
	spec := &Spec{Kind: req.Kind, Params: params}
	var hosts []sqlc.Host
	err := r.store.Read(ctx, func(q *sqlc.Queries) error {
		var err error
		if spec.Classroom, err = q.GetClassroom(ctx, req.ClassroomID); err != nil {
			if db.IsNotFound(err) {
				return &NotFoundError{"classroom"}
			}
			return err
		}
		if spec.Manage, err = q.GetAccount(ctx, req.ManageID); err != nil {
			if db.IsNotFound(err) {
				return &NotFoundError{"manage account"}
			}
			return err
		}
		if spec.Manage.Role != "manage" {
			return invalidf("account %q is not a manage account", spec.Manage.Label)
		}
		if req.TargetID != 0 {
			t, err := q.GetAccount(ctx, req.TargetID)
			if err != nil {
				if db.IsNotFound(err) {
					return &NotFoundError{"target account"}
				}
				return err
			}
			if t.Role != "target" {
				return invalidf("account %q is not a target account", t.Label)
			}
			spec.Target = &t
		}
		ids := slices.Clone(req.HostIDs)
		slices.Sort(ids)
		ids = slices.Compact(ids)
		hosts, err = q.ListHostsByIDs(ctx, sqlc.ListHostsByIDsParams{ClassroomID: req.ClassroomID, Ids: ids})
		if err != nil {
			return err
		}
		if len(hosts) != len(ids) {
			return invalidf("some hosts are not in this classroom")
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(hosts) == 0 {
		return nil, nil, invalidf("select at least one host")
	}
	for _, h := range hosts {
		if h.Enabled == 0 {
			return nil, nil, invalidf("host %s is disabled", h.Hostname)
		}
	}
	if spec.Target == nil && needsTarget(params) {
		return nil, nil, invalidf("this job needs a target account")
	}
	return spec, hosts, nil
}

func (j *jobRun) stop(reason string) {
	j.stopOnce.Do(func() {
		j.stopReason.Store(reason)
		j.cancel()
	})
}

func (j *jobRun) reason() string {
	s, _ := j.stopReason.Load().(string)
	return s
}

func (r *Runner) run(jr *jobRun, hosts []sqlc.Host) {
	defer r.wg.Done()
	defer keyring.Wipe(jr.pw)
	defer jr.cancel()

	workers := min(max(jr.settings.Concurrency, 1), MaxConcurrency, len(hosts))
	ch := make(chan sqlc.Host)
	var wg sync.WaitGroup
	var counts struct{ failed, cancelled atomic.Int32 }
	for range workers {
		wg.Go(func() {
			for h := range ch {
				switch r.runHost(jr, h) {
				case rcmv1.JobHostState_JOB_HOST_STATE_FAILED:
					counts.failed.Add(1)
				case rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED:
					counts.cancelled.Add(1)
				}
			}
		})
	}
	for _, h := range hosts {
		ch <- h
	}
	close(ch)
	wg.Wait()

	status := "done"
	switch {
	case jr.userCancel.Load() && counts.cancelled.Load() > 0:
		status = "cancelled"
	case counts.failed.Load() > 0 || counts.cancelled.Load() > 0:
		status = "failed"
	}
	ctx := context.WithoutCancel(jr.ctx)
	if err := r.store.Write(ctx, func(q *sqlc.Queries) error {
		return q.FinishJob(ctx, sqlc.FinishJobParams{Status: status, ID: jr.id})
	}); err != nil {
		slog.Error("finish job", "job", jr.id, "err", err)
	}
	if _, err := r.store.PruneJobs(ctx, KeepJobs); err != nil {
		slog.Warn("prune jobs", "err", err)
	}
	jr.hub.Finish(statusFromDB(status), time.Now())
	r.mu.Lock()
	delete(r.jobs, jr.id)
	r.mu.Unlock()
}

func hostTimeout(jr *jobRun) time.Duration {
	if e := jr.spec.Params.GetExec(); e != nil {
		return time.Duration(jr.settings.SSHTimeoutS+int(e.GetTimeoutS()))*time.Second + 5*time.Second
	}
	return time.Duration(jr.settings.JobTimeoutS) * time.Second
}

// runHost runs one host and saves the result. It returns the final state.
func (r *Runner) runHost(jr *jobRun, h sqlc.Host) rcmv1.JobHostState {
	hid := h.ID
	event := func(state rcmv1.JobHostState, msg, code string, done, total int64) {
		jr.hub.Publish(&rcmv1.JobEvent{
			Hostname: h.Hostname, HostId: &hid, State: state,
			BytesDone: done, BytesTotal: total, Message: msg, ErrorCode: code,
		})
	}
	save := func(status string, exit *int, errText string, stdout, stderr string, bytes int64, started, finished time.Time) {
		ctx := context.WithoutCancel(jr.ctx)
		p := sqlc.UpsertJobHostParams{
			JobID: jr.id, HostID: &hid, Hostname: h.Hostname, Status: status,
			Stdout: &stdout, Stderr: &stderr, Bytes: &bytes,
		}
		if exit != nil {
			e := int64(*exit)
			p.ExitCode = &e
		}
		if errText != "" {
			p.Error = &errText
		}
		if !started.IsZero() {
			s := formatTime(started)
			p.StartedAt = &s
		}
		if !finished.IsZero() {
			s := formatTime(finished)
			p.FinishedAt = &s
		}
		if err := r.store.Write(ctx, func(q *sqlc.Queries) error { return q.UpsertJobHost(ctx, p) }); err != nil {
			slog.Error("save job host", "job", jr.id, "host", h.Hostname, "err", err)
		}
	}

	if jr.ctx.Err() != nil {
		reason := jr.reason()
		if reason == "" {
			reason = "job was cancelled"
		}
		now := time.Now()
		save("cancelled", nil, string(sshx.CodeCancelled)+": "+reason, "", "", 0, time.Time{}, now)
		event(rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED, reason, string(sshx.CodeCancelled), 0, 0)
		return rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED
	}

	started := time.Now()
	save("running", nil, "", "", "", 0, started, time.Time{})
	event(rcmv1.JobHostState_JOB_HOST_STATE_RUNNING, "connecting", "", 0, jr.spec.BytesTotal)

	limit := jr.settings.OutputCapKB * 1024
	stdout, stderr := &capBuffer{max: limit}, &capBuffer{max: limit}
	task := &HostTask{
		Spec: jr.spec, Host: h, Settings: jr.settings, ManagePW: jr.pw, Stdout: stdout, Stderr: stderr,
		report: func(msg string, done, total int64) {
			event(rcmv1.JobHostState_JOB_HOST_STATE_RUNNING, msg, "", done, total)
		},
	}
	hctx, hcancel := context.WithTimeout(jr.ctx, hostTimeout(jr))
	res := r.exec.Run(hctx, task)
	hcancel()

	finished := time.Now()
	state, status := rcmv1.JobHostState_JOB_HOST_STATE_OK, "ok"
	var errText, code, msg string
	if res.Err != nil {
		code = string(ErrorCode(res.Err))
		errText = FormatError(res.Err)
		msg = errorText(res.Err)
		state, status = rcmv1.JobHostState_JOB_HOST_STATE_FAILED, "failed"
		switch {
		case sshx.IsFatalForJob(res.Err):
			jr.stop(fmt.Sprintf("stopped after %s on host %s", code, h.Hostname))
			r.kr.Lock(jr.spec.Manage.ID)
		case jr.ctx.Err() != nil && slices.Contains([]string{"CANCELLED", "UNREACHABLE", "REMOTE_ERROR"}, code):
			code, errText, msg = string(sshx.CodeCancelled), string(sshx.CodeCancelled)+": cancelled", "cancelled"
			state, status = rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED, "cancelled"
		}
	}
	errText = string(sshx.Redact([]byte(errText), jr.pw))
	msg = string(sshx.Redact([]byte(msg), jr.pw))
	save(status, res.ExitCode, errText, stdout.text(jr.pw), stderr.text(jr.pw), res.Bytes, started, finished)
	if msg == "" {
		msg = "done"
	}
	event(state, msg, code, res.Bytes, max(res.Bytes, jr.spec.BytesTotal))
	return state
}

// ---- conversions ----

func kindToDB(k rcmv1.JobKind) string {
	switch k {
	case rcmv1.JobKind_JOB_KIND_PUSH:
		return "push"
	case rcmv1.JobKind_JOB_KIND_COLLECT:
		return "collect"
	case rcmv1.JobKind_JOB_KIND_EXEC:
		return "exec"
	case rcmv1.JobKind_JOB_KIND_CLEAN:
		return "clean"
	}
	return "verify"
}

// KindFromDB converts a jobs.kind value.
func KindFromDB(s string) rcmv1.JobKind {
	switch s {
	case "push":
		return rcmv1.JobKind_JOB_KIND_PUSH
	case "collect":
		return rcmv1.JobKind_JOB_KIND_COLLECT
	case "exec":
		return rcmv1.JobKind_JOB_KIND_EXEC
	case "clean":
		return rcmv1.JobKind_JOB_KIND_CLEAN
	case "verify":
		return rcmv1.JobKind_JOB_KIND_VERIFY
	}
	return rcmv1.JobKind_JOB_KIND_UNSPECIFIED
}

func statusFromDB(s string) rcmv1.JobStatus {
	switch s {
	case "running":
		return rcmv1.JobStatus_JOB_STATUS_RUNNING
	case "done":
		return rcmv1.JobStatus_JOB_STATUS_DONE
	case "failed":
		return rcmv1.JobStatus_JOB_STATUS_FAILED
	case "cancelled":
		return rcmv1.JobStatus_JOB_STATUS_CANCELLED
	}
	return rcmv1.JobStatus_JOB_STATUS_UNSPECIFIED
}

// StatusFromDB converts a jobs.status value.
func StatusFromDB(s string) rcmv1.JobStatus { return statusFromDB(s) }

// HostStateFromDB converts a job_hosts.status value.
func HostStateFromDB(s string) rcmv1.JobHostState {
	switch s {
	case "pending":
		return rcmv1.JobHostState_JOB_HOST_STATE_PENDING
	case "running":
		return rcmv1.JobHostState_JOB_HOST_STATE_RUNNING
	case "ok":
		return rcmv1.JobHostState_JOB_HOST_STATE_OK
	case "failed":
		return rcmv1.JobHostState_JOB_HOST_STATE_FAILED
	case "skipped":
		return rcmv1.JobHostState_JOB_HOST_STATE_SKIPPED
	case "cancelled":
		return rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED
	}
	return rcmv1.JobHostState_JOB_HOST_STATE_UNSPECIFIED
}

const timeLayout = "2006-01-02T15:04:05.000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) time.Time {
	for _, l := range []string{time.RFC3339Nano, timeLayout} {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	return time.Now()
}

// ParseTimestamp converts a stored time to a protobuf timestamp (nil when
// the text is empty or bad).
func ParseTimestamp(s string) *timestamppb.Timestamp {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	for _, l := range []string{time.RFC3339Nano, timeLayout, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(l, s); err == nil {
			return timestamppb.New(t)
		}
	}
	return nil
}
