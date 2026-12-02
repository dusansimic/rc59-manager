package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

type fixture struct {
	store     *db.Store
	kr        *keyring.Keyring
	classroom int64
	manage    int64
	target    int64
	hosts     []int64
}

func newFixture(t *testing.T, nHosts, concurrency int) *fixture {
	t.Helper()
	ctx := context.Background()
	store, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s := db.DefaultSettings()
	s.Concurrency = concurrency
	if err := store.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	f := &fixture{store: store, kr: keyring.New(time.Hour, nil)}
	err = store.Tx(ctx, func(q *sqlc.Queries) error {
		m, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "T", Username: "teacher", Role: "manage"})
		if err != nil {
			return err
		}
		tg, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "S", Username: "student", Role: "target"})
		if err != nil {
			return err
		}
		c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{Name: "RC1", GridRows: 6, GridCols: 6, DefaultDest: "{home}/Desktop"})
		if err != nil {
			return err
		}
		f.manage, f.target, f.classroom = m.ID, tg.ID, c.ID
		for i := range nHosts {
			h, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: c.ID, Hostname: fmt.Sprintf("h%02d", i), Port: 22, Enabled: 1})
			if err != nil {
				return err
			}
			f.hosts = append(f.hosts, h.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) unlock() { f.kr.Unlock(f.manage, []byte("secret-pw")) }

func (f *fixture) req() Request {
	return Request{
		Kind: rcmv1.JobKind_JOB_KIND_VERIFY, ClassroomID: f.classroom, HostIDs: f.hosts,
		ManageID: f.manage, TargetID: f.target,
	}
}

// wait returns the events of the job and the final message.
func wait(t *testing.T, r *Runner, id int64) (map[string]*rcmv1.JobEvent, *rcmv1.JobFinished) {
	t.Helper()
	hub := r.Hub(id)
	if hub == nil {
		// The job can finish before the test asks for its hub. Read the
		// saved result, like the WatchJob handler does for finished jobs.
		return savedResult(t, r, id)
	}
	snap, sub, fin := hub.Subscribe()
	last := map[string]*rcmv1.JobEvent{}
	for _, e := range snap {
		last[e.Hostname] = e
	}
	if sub == nil {
		return last, fin
	}
	defer sub.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for fin == nil {
		e, f, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the job: %v", err)
		}
		if e != nil {
			last[e.Hostname] = e
		}
		fin = f
	}
	return last, fin
}

// savedResult rebuilds the last host events and the finish message of a
// finished job from the database.
func savedResult(t *testing.T, r *Runner, id int64) (map[string]*rcmv1.JobEvent, *rcmv1.JobFinished) {
	t.Helper()
	ctx := context.Background()
	var (
		j     sqlc.Job
		hosts []sqlc.JobHost
	)
	err := r.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		if j, err = q.GetJob(ctx, id); err != nil {
			return err
		}
		hosts, err = q.ListJobHosts(ctx, id)
		return err
	})
	if err != nil {
		t.Fatalf("read finished job %d: %v", id, err)
	}
	if j.Status == "running" {
		t.Fatalf("job %d has no hub but is still running", id)
	}
	last := map[string]*rcmv1.JobEvent{}
	for _, h := range hosts {
		e := &rcmv1.JobEvent{JobId: id, Hostname: h.Hostname, HostId: h.HostID, State: HostStateFromDB(h.Status)}
		if h.Error != nil {
			e.ErrorCode, e.Message = SplitError(*h.Error)
		}
		last[h.Hostname] = e
	}
	return last, &rcmv1.JobFinished{Status: statusFromDB(j.Status)}
}

func newRunner(t *testing.T, f *fixture, fn ExecutorFunc) *Runner {
	t.Helper()
	r := NewRunner(f.store, f.kr, fn)
	t.Cleanup(r.Close)
	return r
}

func ok(context.Context, *HostTask) HostResult { return HostResult{} }

func TestStartLocked(t *testing.T) {
	f := newFixture(t, 2, 4)
	r := newRunner(t, f, ok)
	_, err := r.Start(context.Background(), f.req())
	var le *LockedError
	if !errors.As(err, &le) || !strings.HasPrefix(err.Error(), "LOCKED") {
		t.Fatalf("err = %v, want LockedError", err)
	}
	if r.HasRunning() {
		t.Error("nothing should run")
	}
	var n int64
	_ = f.store.Read(context.Background(), func(q *sqlc.Queries) (err error) { n, err = q.CountRunningJobs(context.Background()); return })
	if n != 0 {
		t.Error("a job row was saved")
	}
}

func TestStartValidation(t *testing.T) {
	f := newFixture(t, 2, 4)
	f.unlock()
	r := newRunner(t, f, ok)
	ctx := context.Background()
	check := func(name string, mut func(*Request), want any) {
		t.Helper()
		req := f.req()
		mut(&req)
		_, err := r.Start(ctx, req)
		switch want.(type) {
		case *ValidationError:
			var e *ValidationError
			if !errors.As(err, &e) {
				t.Errorf("%s: err = %v, want ValidationError", name, err)
			}
		case *NotFoundError:
			var e *NotFoundError
			if !errors.As(err, &e) {
				t.Errorf("%s: err = %v, want NotFoundError", name, err)
			}
		}
	}
	check("no hosts", func(r *Request) { r.HostIDs = nil }, &ValidationError{})
	check("foreign host", func(r *Request) { r.HostIDs = []int64{9999} }, &ValidationError{})
	check("manage is target", func(r *Request) { r.ManageID = f.target }, &ValidationError{})
	check("target is manage", func(r *Request) { r.TargetID = f.manage }, &ValidationError{})
	check("no target for verify", func(r *Request) { r.TargetID = 0 }, &ValidationError{})
	check("bad classroom", func(r *Request) { r.ClassroomID = 999 }, &NotFoundError{})
	check("bad account", func(r *Request) { r.ManageID = 999 }, &NotFoundError{})

	// disabled host
	err := f.store.Write(ctx, func(q *sqlc.Queries) error {
		_, err := q.UpdateHost(ctx, sqlc.UpdateHostParams{ID: f.hosts[0], Hostname: "h00", Port: 22, Enabled: 0})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	check("disabled host", func(*Request) {}, &ValidationError{})
}

func TestConcurrencyLimit(t *testing.T) {
	f := newFixture(t, 9, 3)
	f.unlock()
	var cur, peak atomic.Int32
	r := newRunner(t, f, func(ctx context.Context, _ *HostTask) HostResult {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		cur.Add(-1)
		return HostResult{}
	})
	id, err := r.Start(context.Background(), f.req())
	if err != nil {
		t.Fatal(err)
	}
	last, fin := wait(t, r, id)
	if fin.Status != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("status = %v", fin.Status)
	}
	if peak.Load() != 3 {
		t.Errorf("peak concurrency = %d, want 3", peak.Load())
	}
	if len(last) != 9 {
		t.Errorf("hosts = %d", len(last))
	}
	for h, e := range last {
		if e.State != okState {
			t.Errorf("%s: %v", h, e.State)
		}
	}
	if r.HasRunning() {
		// the job is removed right after job_finished
		time.Sleep(50 * time.Millisecond)
		if r.HasRunning() {
			t.Error("job is still registered")
		}
	}
	if pw, err := f.kr.Get(f.manage); err != nil {
		t.Errorf("keyring got locked: %v", err)
	} else {
		keyring.Wipe(pw)
	}
}

func TestCancel(t *testing.T) {
	f := newFixture(t, 5, 2)
	f.unlock()
	started := make(chan string, 10)
	r := newRunner(t, f, func(ctx context.Context, t *HostTask) HostResult {
		started <- t.Host.Hostname
		<-ctx.Done()
		return HostResult{Err: &sshx.Error{Code: sshx.CodeCancelled, Msg: "cancelled"}}
	})
	id, err := r.Start(context.Background(), f.req())
	if err != nil {
		t.Fatal(err)
	}
	<-started
	<-started
	if !r.Cancel(id) {
		t.Fatal("cancel returned false")
	}
	last, fin := wait(t, r, id)
	if fin.Status != rcmv1.JobStatus_JOB_STATUS_CANCELLED {
		t.Errorf("status = %v", fin.Status)
	}
	for h, e := range last {
		if e.State != rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED || e.ErrorCode != "CANCELLED" {
			t.Errorf("%s: %v %q", h, e.State, e.ErrorCode)
		}
	}
	if len(last) != 5 {
		t.Errorf("hosts = %d", len(last))
	}
	// saved too
	var rows []sqlc.JobHost
	_ = f.store.Read(context.Background(), func(q *sqlc.Queries) (err error) { rows, err = q.ListJobHosts(context.Background(), id); return })
	for _, row := range rows {
		if row.Status != "cancelled" || row.FinishedAt == nil {
			t.Errorf("row %s: %s", row.Hostname, row.Status)
		}
	}
	if r.Cancel(id) {
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFatalErrorStopsJobAndLocksKeyring(t *testing.T) {
	f := newFixture(t, 6, 1)
	f.unlock()
	var calls atomic.Int32
	r := newRunner(t, f, func(ctx context.Context, t *HostTask) HostResult {
		calls.Add(1)
		if t.Host.Hostname == "h01" {
			return HostResult{Err: &sshx.Error{Code: sshx.CodeAuthFailed, Msg: "login failed"}}
		}
		return HostResult{}
	})
	id, err := r.Start(context.Background(), f.req())
	if err != nil {
		t.Fatal(err)
	}
	last, fin := wait(t, r, id)
	if fin.Status != rcmv1.JobStatus_JOB_STATUS_FAILED {
		t.Errorf("status = %v", fin.Status)
	}
	if calls.Load() != 2 {
		t.Errorf("executor calls = %d, want 2", calls.Load())
	}
	if e := last["h00"]; e.State != okState {
		t.Errorf("h00 = %v", e.State)
	}
	if e := last["h01"]; e.State != rcmv1.JobHostState_JOB_HOST_STATE_FAILED || e.ErrorCode != "AUTH_FAILED" {
		t.Errorf("h01 = %v %q", e.State, e.ErrorCode)
	}
	for _, h := range []string{"h02", "h03", "h04", "h05"} {
		if e := last[h]; e.State != rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED || !strings.Contains(e.Message, "AUTH_FAILED") {
			t.Errorf("%s = %v %q", h, e.State, e.Message)
		}
	}
	if _, err := f.kr.Get(f.manage); !errors.Is(err, keyring.ErrLocked) {
		t.Errorf("keyring not locked: %v", err)
	}
	// A new start needs an unlock again.
	_, err = r.Start(context.Background(), f.req())
	var le *LockedError
	if !errors.As(err, &le) {
		t.Errorf("start after lock: %v", err)
	}
}

func TestResultsSavedAndRedacted(t *testing.T) {
	f := newFixture(t, 2, 2)
	f.unlock()
	r := newRunner(t, f, func(ctx context.Context, t *HostTask) HostResult {
		_, _ = fmt.Fprintf(t.Stdout, "out secret-pw end")
		_, _ = t.Stderr.Write([]byte(strings.Repeat("x", 100<<10)))
		t.Report("working", 5, 10)
		if t.Host.Hostname == "h01" {
			exit := 3
			return HostResult{ExitCode: &exit, Err: sshx.Errorf(sshx.CodeRemoteError, "exit code 3, secret-pw")}
		}
		return HostResult{Bytes: 42}
	})
	id, err := r.Start(context.Background(), f.req())
	if err != nil {
		t.Fatal(err)
	}
	_, fin := wait(t, r, id)
	if fin.Status != rcmv1.JobStatus_JOB_STATUS_FAILED {
		t.Errorf("status = %v", fin.Status)
	}
	var rows []sqlc.JobHost
	_ = f.store.Read(context.Background(), func(q *sqlc.Queries) (err error) { rows, err = q.ListJobHosts(context.Background(), id); return })
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, row := range rows {
		if strings.Contains(*row.Stdout, "secret-pw") || !strings.Contains(*row.Stdout, "out *** end") {
			t.Errorf("stdout not redacted: %q", *row.Stdout)
		}
		if len(*row.Stderr) > 64<<10+100 || !strings.Contains(*row.Stderr, "[output truncated]") {
			t.Errorf("stderr cap: %d bytes", len(*row.Stderr))
		}
		if row.StartedAt == nil || row.FinishedAt == nil {
			t.Errorf("times missing: %+v", row)
		}
	}
	if rows[0].Status != "ok" || *rows[0].Bytes != 42 {
		t.Errorf("h00 = %+v", rows[0])
	}
	h1 := rows[1]
	if h1.Status != "failed" || *h1.ExitCode != 3 || *h1.Error != "REMOTE_ERROR: exit code 3, ***" {
		t.Errorf("h01 = %+v error=%v", h1, h1.Error)
	}
	code, msg := SplitError(*h1.Error)
	if code != "REMOTE_ERROR" || msg != "exit code 3, ***" {
		t.Errorf("split = %q %q", code, msg)
	}
}

func TestHostTimeoutIsFailedNotCancelled(t *testing.T) {
	f := newFixture(t, 1, 1)
	f.unlock()
	s := db.DefaultSettings()
	s.JobTimeoutS = 10
	if err := f.store.SaveSettings(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	var dl time.Duration
	r := newRunner(t, f, func(ctx context.Context, _ *HostTask) HostResult {
		d, _ := ctx.Deadline()
		dl = time.Until(d)
		return HostResult{Err: &sshx.Error{Code: sshx.CodeTimeout, Msg: "timeout"}}
	})
	id, err := r.Start(context.Background(), f.req())
	if err != nil {
		t.Fatal(err)
	}
	last, _ := wait(t, r, id)
	if dl < 8*time.Second || dl > 10*time.Second {
		t.Errorf("deadline = %v, want about 10s", dl)
	}
	if e := last["h00"]; e.State != rcmv1.JobHostState_JOB_HOST_STATE_FAILED || e.ErrorCode != "TIMEOUT" {
		t.Errorf("%v %q", e.State, e.ErrorCode)
	}
}

func TestExecUsesOwnTimeout(t *testing.T) {
	f := newFixture(t, 1, 1)
	f.unlock()
	var dl time.Duration
	r := newRunner(t, f, func(ctx context.Context, _ *HostTask) HostResult {
		d, _ := ctx.Deadline()
		dl = time.Until(d)
		return HostResult{}
	})
	req := f.req()
	req.Kind = rcmv1.JobKind_JOB_KIND_EXEC
	req.Params = &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{Command: "sleep 1000", TimeoutS: 3000}}}
	id, err := r.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, r, id)
	if dl < 3000*time.Second {
		t.Errorf("deadline = %v, want over 3000s (job_timeout_s is 600)", dl)
	}
}

func TestPersistedParamsAndPrune(t *testing.T) {
	f := newFixture(t, 1, 1)
	f.unlock()
	r := newRunner(t, f, ok)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	var seen *Spec
	var mu sync.Mutex
	r2 := newRunner(t, f, func(_ context.Context, t *HostTask) HostResult {
		mu.Lock()
		seen = t.Spec
		mu.Unlock()
		return HostResult{}
	})
	_ = r
	req := f.req()
	req.Kind = rcmv1.JobKind_JOB_KIND_PUSH
	req.Params = &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: &rcmv1.PushParams{Sources: []string{filepath.Join(dir, "a.txt")}}}}
	id, err := r2.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, r2, id)
	mu.Lock()
	defer mu.Unlock()
	p := seen.Params.GetPush()
	if p.Dest != "{home}/Desktop" || p.Owner != rcmv1.PushOwner_PUSH_OWNER_TARGET || p.Mode != rcmv1.PushMode_PUSH_MODE_PRESERVE || seen.BytesTotal != 5 {
		t.Errorf("params = %v total=%d", p, seen.BytesTotal)
	}
	var j sqlc.Job
	_ = f.store.Read(context.Background(), func(q *sqlc.Queries) (err error) { j, err = q.GetJob(context.Background(), id); return })
	if j.Kind != "push" || j.Status != "done" || !strings.Contains(j.ParamsJson, "a.txt") || strings.Contains(j.ParamsJson, "secret") {
		t.Errorf("job row = %+v", j)
	}
}

func TestNormalizeParams(t *testing.T) {
	base := Request{ClassroomID: 1, ManageID: 1, HostIDs: []int64{1}}
	clean := func(path string, mode rcmv1.CleanMode) error {
		r := base
		r.Kind = rcmv1.JobKind_JOB_KIND_CLEAN
		r.Params = &rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: &rcmv1.CleanParams{Path: path, Mode: mode}}}
		_, err := normalizeParams(r)
		return err
	}
	contents := rcmv1.CleanMode_CLEAN_MODE_CONTENTS
	for _, bad := range []string{"/", "/home", "/etc", "/etc/ssh", "/usr/share", "{home}/../teacher", "relative/path", "", "/home/../etc"} {
		if err := clean(bad, contents); err == nil {
			t.Errorf("clean %q was accepted", bad)
		} else if !strings.Contains(err.Error(), "UNSAFE_PATH") && !strings.Contains(err.Error(), "path") {
			t.Errorf("clean %q: %v", bad, err)
		}
	}
	for _, good := range []string{"{home}", "{home}/Desktop", "/home/student/x"} {
		if err := clean(good, contents); err != nil {
			t.Errorf("clean %q: %v", good, err)
		}
	}
	if err := clean("{home}/x", rcmv1.CleanMode_CLEAN_MODE_UNSPECIFIED); err == nil {
		t.Error("mode unspecified accepted")
	}

	push := func(p *rcmv1.PushParams) error {
		r := base
		r.Kind = rcmv1.JobKind_JOB_KIND_PUSH
		r.Params = &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: p}}
		_, err := normalizeParams(r)
		return err
	}
	dir := t.TempDir()
	for name, p := range map[string]*rcmv1.PushParams{
		"nil":          nil,
		"no sources":   {},
		"relative":     {Sources: []string{"x"}},
		"missing":      {Sources: []string{filepath.Join(dir, "nope")}},
		"root":         {Sources: []string{"/"}},
		"dup base":     {Sources: []string{dir, filepath.Join(dir, "..", filepath.Base(dir))}},
		"bad group":    {Sources: []string{dir}, Group: "a b"},
		"bad mode":     {Sources: []string{dir}, Mode: rcmv1.PushMode_PUSH_MODE_CUSTOM, CustomMode: "u=rwx; rm -rf /"},
		"mode dash":    {Sources: []string{dir}, Mode: rcmv1.PushMode_PUSH_MODE_CUSTOM, CustomMode: "-R"},
		"dest dotdot":  {Sources: []string{dir}, Dest: "{home}/../x"},
		"dest relativ": {Sources: []string{dir}, Dest: "Desktop"},
	} {
		if err := push(p); err == nil {
			t.Errorf("push %s was accepted", name)
		}
	}
	if err := push(&rcmv1.PushParams{Sources: []string{dir}, Mode: rcmv1.PushMode_PUSH_MODE_CUSTOM, CustomMode: "u=rwX,go=rX", Group: "students"}); err != nil {
		t.Errorf("good push: %v", err)
	}
}

func TestErrorFormat(t *testing.T) {
	cases := []struct {
		err        error
		code, text string
	}{
		{&sshx.Error{Code: sshx.CodeHostKeyChanged, Msg: "host key of a:22 changed (stored SHA256:x, now SHA256:y)"}, "HOST_KEY_CHANGED", "host key of a:22 changed (stored SHA256:x, now SHA256:y)"},
		{&sshx.Error{Code: sshx.CodeUnreachable, Err: errors.New("boom")}, "UNREACHABLE", "boom"},
		{errors.New("plain"), "REMOTE_ERROR", "plain"},
		{context.DeadlineExceeded, "TIMEOUT", "context deadline exceeded"},
	}
	for _, c := range cases {
		s := FormatError(c.err)
		code, msg := SplitError(s)
		if code != c.code || msg != c.text {
			t.Errorf("%v: %q -> %q %q", c.err, s, code, msg)
		}
	}
	if code, msg := SplitError(""); code != "" || msg != "" {
		t.Error("empty")
	}
	if code, _ := SplitError("no code here"); code != "REMOTE_ERROR" {
		t.Error("no code")
	}
}

func TestFixPerms(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "d")
	_ = os.Mkdir(d, 0o755)
	f := filepath.Join(d, "f")
	x := filepath.Join(d, "x")
	_ = os.WriteFile(f, nil, 0o444)
	_ = os.WriteFile(x, nil, 0o555)
	_ = os.Chmod(d, 0o555)
	if err := fixPerms(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{d, f, x} {
		st, _ := os.Stat(p)
		if st.Mode().Perm()&0o600 != 0o600 {
			t.Errorf("%s: owner cannot read and write: %v", p, st.Mode())
		}
	}
	for p, wantX := range map[string]bool{d: true, f: false, x: true} {
		st, _ := os.Stat(p)
		if gotX := st.Mode().Perm()&0o100 != 0; gotX != wantX {
			t.Errorf("%s: owner x = %v, want %v (%v)", p, gotX, wantX, st.Mode())
		}
	}
}
