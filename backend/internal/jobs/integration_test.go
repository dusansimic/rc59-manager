//go:build integration

package jobs

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
	"github.com/dusansimic/rc59-manager/backend/internal/testenv"
)

type real struct {
	*fixture
	env     *testenv.Env
	runner  *Runner
	collect string
}

// newReal makes a classroom with the 3 test containers. The manage password is unlocked.
func newReal(t *testing.T, concurrency int) *real {
	t.Helper()
	env := testenv.Load(t)
	ctx := context.Background()
	store, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	collect := t.TempDir()
	s := db.DefaultSettings()
	s.Concurrency = concurrency
	s.CollectRoot = collect
	if err := store.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	f := &fixture{store: store, kr: keyring.New(time.Hour, nil)}
	err = store.Tx(ctx, func(q *sqlc.Queries) error {
		m, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "T", Username: env.Manage.User, Role: "manage"})
		if err != nil {
			return err
		}
		tg, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "S", Username: env.Target.User, Role: "target"})
		if err != nil {
			return err
		}
		c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{Name: "RC1", GridRows: 3, GridCols: 3, DefaultDest: "{home}/Desktop"})
		if err != nil {
			return err
		}
		f.manage, f.target, f.classroom = m.ID, tg.ID, c.ID
		for _, h := range env.Hosts {
			addr := h.Host
			row, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: c.ID, Hostname: h.Name, Address: &addr, Port: int64(h.Port), Enabled: 1})
			if err != nil {
				return err
			}
			f.hosts = append(f.hosts, row.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.kr.Unlock(f.manage, []byte(env.Manage.Password))
	r := NewRunner(store, f.kr, nil)
	t.Cleanup(r.Close)
	return &real{fixture: f, env: env, runner: r, collect: collect}
}

// run starts a job and waits for the end. It returns the status and the saved host rows by host name.
func (e *real) run(t *testing.T, req Request) (rcmv1.JobStatus, map[string]sqlc.JobHost, int64) {
	t.Helper()
	id, err := e.runner.Start(context.Background(), req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	_, fin := wait(t, e.runner, id)
	var rows []sqlc.JobHost
	if err := e.store.Read(context.Background(), func(q *sqlc.Queries) (err error) {
		rows, err = q.ListJobHosts(context.Background(), id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out := map[string]sqlc.JobHost{}
	for _, r := range rows {
		out[r.Hostname] = r
	}
	return fin.Status, out, id
}

func (e *real) request(kind rcmv1.JobKind, params *rcmv1.JobParams) Request {
	r := e.req()
	r.Kind, r.Params = kind, params
	return r
}

func (e *real) exec(t *testing.T, cmd string, runAs rcmv1.ExecRunAs) map[string]sqlc.JobHost {
	t.Helper()
	st, rows, _ := e.run(t, e.request(rcmv1.JobKind_JOB_KIND_EXEC, &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{Command: cmd, RunAs: runAs}}}))
	for h, r := range rows {
		if r.Status != "ok" {
			t.Fatalf("exec %q on %s: %s %v (%v)", cmd, h, r.Status, deref(r.Error), deref(r.Stderr))
		}
	}
	if st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("exec status %v", st)
	}
	return rows
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (e *real) noStage(t *testing.T) {
	t.Helper()
	for h, r := range e.exec(t, "ls -d /tmp/rcm.* 2>/dev/null | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE) {
		if strings.TrimSpace(deref(r.Stdout)) != "0" {
			t.Errorf("%s: stage folders left: %s", h, deref(r.Stdout))
		}
	}
}

func hashTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel+"/"] = "dir"
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		out[rel] = hex.EncodeToString(h.Sum(nil))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func makeDemo(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "demo")
	for rel, data := range map[string]string{
		"a.txt":                    "alpha",
		"sub/b.txt":                strings.Repeat("beta ", 1000),
		"sub/deeper/čšž space.txt": "unicode",
		"empty.txt":                "",
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 5<<20)
	_, _ = rand.Read(big)
	if err := os.WriteFile(filepath.Join(root, "sub", "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func pushReq(e *real, p *rcmv1.PushParams) Request {
	return e.request(rcmv1.JobKind_JOB_KIND_PUSH, &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: p}})
}

func TestIntegrationPushCollectClean(t *testing.T) {
	e := newReal(t, 8)
	demo := makeDemo(t)
	want := hashTree(t, demo)

	// verify first: also saves the host keys
	st, rows, _ := e.run(t, e.request(rcmv1.JobKind_JOB_KIND_VERIFY, &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}))
	if st != rcmv1.JobStatus_JOB_STATUS_DONE || len(rows) != 3 {
		t.Fatalf("verify: %v %v", st, rows)
	}
	for h, r := range rows {
		if r.Status != "ok" || !strings.Contains(deref(r.Stdout), "new host key saved") || !strings.Contains(deref(r.Stdout), "sudo ok") {
			t.Errorf("verify %s: %s stdout=%q err=%v", h, r.Status, deref(r.Stdout), deref(r.Error))
		}
	}

	// push
	st, rows, _ = e.run(t, pushReq(e, &rcmv1.PushParams{Sources: []string{demo}}))
	if st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("push: %v %+v", st, rows)
	}
	for h, r := range rows {
		if r.Status != "ok" || *r.Bytes < 5<<20 {
			t.Errorf("push %s: %s bytes=%d err=%v", h, r.Status, deref64(r.Bytes), deref(r.Error))
		}
	}
	for h, r := range e.exec(t, "find /home/student/Desktop/demo ! -user student | wc -l; stat -c %U /home/student/Desktop; find /home/student/Desktop/demo | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		lines := strings.Fields(deref(r.Stdout))
		if len(lines) != 3 || lines[0] != "0" || lines[1] != "student" || lines[2] != "9" {
			t.Errorf("%s: owners/count = %q", h, deref(r.Stdout))
		}
	}
	e.noStage(t)

	// exec as each identity
	for as, want := range map[rcmv1.ExecRunAs]string{
		rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET: "student", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE: "teacher", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT: "root",
	} {
		for h, r := range e.exec(t, "whoami", as) {
			// The password of the test user is its name, so the output is redacted.
			if got := strings.TrimSpace(deref(r.Stdout)); (got != want && (as != rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE || got != "***")) || r.ExitCode == nil || *r.ExitCode != 0 {
				t.Errorf("%s whoami as %v = %q", h, as, deref(r.Stdout))
			}
		}
	}
	// exit code is a failure
	st, rows, _ = e.run(t, e.request(rcmv1.JobKind_JOB_KIND_EXEC, &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{Command: "echo out; echo err >&2; exit 3"}}}))
	for h, r := range rows {
		if st != rcmv1.JobStatus_JOB_STATUS_FAILED || r.Status != "failed" || *r.ExitCode != 3 || deref(r.Stdout) != "out\n" || deref(r.Stderr) != "err\n" {
			t.Errorf("exit 3 on %s: %v %+v", h, st, r)
		}
	}
	// exec timeout
	st, rows, _ = e.run(t, e.request(rcmv1.JobKind_JOB_KIND_EXEC, &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{Command: "sleep 30", TimeoutS: 1}}}))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "TIMEOUT") {
			t.Errorf("timeout on %s: %v %v", h, st, deref(r.Error))
		}
	}

	// collect
	st, rows, id := e.run(t, e.request(rcmv1.JobKind_JOB_KIND_COLLECT, &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: &rcmv1.CollectParams{Source: "{home}/Desktop/demo"}}}))
	if st != rcmv1.JobStatus_JOB_STATUS_DONE {
		for h, r := range rows {
			t.Logf("%s: %s %v %v", h, r.Status, deref(r.Error), deref(r.Stderr))
		}
		t.Fatalf("collect: %v", st)
	}
	matches, _ := filepath.Glob(filepath.Join(e.collect, "RC1", "*_"+strconv.FormatInt(id, 10)))
	if len(matches) != 1 {
		t.Fatalf("collect folder: %v", matches)
	}
	for h, r := range rows {
		got := hashTree(t, filepath.Join(matches[0], h, "demo"))
		if len(got) != len(want) {
			t.Errorf("%s: %d entries, want %d", h, len(got), len(want))
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s differs", h, k)
			}
		}
		if !strings.Contains(deref(r.Stdout), matches[0]) {
			t.Errorf("%s: output has no local path: %q", h, deref(r.Stdout))
		}
	}
	// the local copy can be removed by the user (u+rwX)
	e.noStage(t)

	// collect too large and missing
	_, rows, _ = e.run(t, e.request(rcmv1.JobKind_JOB_KIND_COLLECT, &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: &rcmv1.CollectParams{Source: "{home}/Desktop/nothing-here"}}}))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "REMOTE_ERROR") {
			t.Errorf("missing source on %s: %v", h, deref(r.Error))
		}
	}

	// push with conflict=fail
	_, rows, _ = e.run(t, pushReq(e, &rcmv1.PushParams{Sources: []string{demo}, Conflict: rcmv1.PushConflict_PUSH_CONFLICT_FAIL}))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "CONFLICT") {
			t.Errorf("conflict on %s: %v", h, deref(r.Error))
		}
	}
	e.noStage(t)
	// push with read-only mode and owner manage into a new folder
	st, rows, _ = e.run(t, pushReq(e, &rcmv1.PushParams{Sources: []string{demo}, Dest: "{home}/Desktop/ro", Mode: rcmv1.PushMode_PUSH_MODE_READ_ONLY, Owner: rcmv1.PushOwner_PUSH_OWNER_MANAGE}))
	if st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("push ro: %v %+v", st, rows)
	}
	for h, r := range e.exec(t, "stat -c '%a' /home/student/Desktop/ro/demo/a.txt /home/student/Desktop/ro/demo/sub; find /home/student/Desktop/ro -user teacher | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if deref(r.Stdout) != "444\n555\n10\n" {
			t.Errorf("%s: ro stat = %q", h, deref(r.Stdout))
		}
	}

	// push where a file blocks the destination path: NOT_A_FOLDER before upload
	e.exec(t, "printf keep > /home/student/Desktop/blocker", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT)
	_, rows, _ = e.run(t, pushReq(e, &rcmv1.PushParams{Sources: []string{demo}, Dest: "{home}/Desktop/blocker/x"}))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "NOT_A_FOLDER") {
			t.Errorf("blocker on %s: %s %v", h, r.Status, deref(r.Error))
		}
	}
	e.noStage(t)
	for h, r := range e.exec(t, "cat /home/student/Desktop/blocker; rm -f /home/student/Desktop/blocker", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if deref(r.Stdout) != "keep" {
			t.Errorf("%s: blocking file = %q", h, deref(r.Stdout))
		}
	}

	// clean: refused at start
	cleanReq := func(path string, mode rcmv1.CleanMode, dry bool) Request {
		return e.request(rcmv1.JobKind_JOB_KIND_CLEAN, &rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: &rcmv1.CleanParams{Path: path, Mode: mode, DryRun: dry}}})
	}
	for _, p := range []string{"/home", "/etc", "{home}/../teacher", "/"} {
		_, err := e.runner.Start(context.Background(), cleanReq(p, rcmv1.CleanMode_CLEAN_MODE_CONTENTS, true))
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("clean %q: %v", p, err)
		}
	}
	// {home} with mode=folder is refused on the host
	for _, dry := range []bool{true, false} {
		st, rows, _ = e.run(t, cleanReq("{home}", rcmv1.CleanMode_CLEAN_MODE_FOLDER, dry))
		for h, r := range rows {
			if st != rcmv1.JobStatus_JOB_STATUS_FAILED || r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "UNSAFE_PATH") {
				t.Errorf("clean {home} folder dry=%v on %s: %v", dry, h, deref(r.Error))
			}
		}
	}
	// a path that leaves the home through a symlink is refused by the remote check
	e.exec(t, "ln -sfn /etc /home/student/Desktop/etclink", rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET)
	_, rows, _ = e.run(t, cleanReq("{home}/Desktop/etclink", rcmv1.CleanMode_CLEAN_MODE_CONTENTS, false))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "UNSAFE_PATH") {
			t.Errorf("symlink clean on %s: %v", h, deref(r.Error))
		}
	}
	for h, r := range e.exec(t, "ls /etc | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if strings.TrimSpace(deref(r.Stdout)) == "0" {
			t.Errorf("%s: /etc was cleaned", h)
		}
	}

	// dry run lists, deletes nothing
	st, rows, _ = e.run(t, cleanReq("{home}/Desktop/demo", rcmv1.CleanMode_CLEAN_MODE_CONTENTS, true))
	if st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("dry run: %v %+v", st, rows)
	}
	for h, r := range rows {
		out := deref(r.Stdout)
		if !strings.Contains(out, "/home/student/Desktop/demo/a.txt") || !strings.Contains(out, "items in the folder: 4") {
			t.Errorf("dry run %s: %q", h, out)
		}
	}
	for h, r := range e.exec(t, "find /home/student/Desktop/demo | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if strings.TrimSpace(deref(r.Stdout)) != "9" {
			t.Errorf("%s: dry run deleted files: %s", h, deref(r.Stdout))
		}
	}
	// real clean: contents, then folder
	if st, rows, _ = e.run(t, cleanReq("{home}/Desktop/demo", rcmv1.CleanMode_CLEAN_MODE_CONTENTS, false)); st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("clean contents: %v %+v", st, rows)
	}
	for h, r := range e.exec(t, "ls -A /home/student/Desktop/demo | wc -l; test -d /home/student/Desktop/demo && echo kept", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if deref(r.Stdout) != "0\nkept\n" {
			t.Errorf("%s: after contents clean: %q", h, deref(r.Stdout))
		}
	}
	if st, rows, _ = e.run(t, cleanReq("{home}/Desktop/demo", rcmv1.CleanMode_CLEAN_MODE_FOLDER, false)); st != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Fatalf("clean folder: %v %+v", st, rows)
	}
	for h, r := range e.exec(t, "test -e /home/student/Desktop/demo && echo exists || echo gone", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if strings.TrimSpace(deref(r.Stdout)) != "gone" {
			t.Errorf("%s: folder still there", h)
		}
	}
}

func deref64(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestIntegrationCancelPush(t *testing.T) {
	e := newReal(t, 8)
	dir := t.TempDir()
	big := filepath.Join(dir, "huge.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(8 << 30); err != nil { // sparse: reads as zeros
		t.Fatal(err)
	}
	_ = f.Close()

	id, err := e.runner.Start(context.Background(), pushReq(e, &rcmv1.PushParams{Sources: []string{big}, Dest: "{home}/Desktop/cancel-test"}))
	if err != nil {
		t.Fatal(err)
	}
	hub := e.runner.Hub(id)
	_, sub, _ := hub.Subscribe()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	uploading := map[string]bool{}
	for len(uploading) < 3 { // all hosts are in the upload
		ev, fin, err := sub.Next(ctx)
		if err != nil || fin != nil {
			t.Fatalf("waiting for the upload: %v %v", err, fin)
		}
		if ev != nil && ev.Message == "uploading" {
			uploading[ev.Hostname] = true
		}
	}
	sub.Close()
	e.runner.Cancel(id)
	_, fin := wait2(t, e.runner, id)
	if fin != rcmv1.JobStatus_JOB_STATUS_CANCELLED {
		t.Errorf("status = %v", fin)
	}
	var rows []sqlc.JobHost
	_ = e.store.Read(context.Background(), func(q *sqlc.Queries) (err error) { rows, err = q.ListJobHosts(context.Background(), id); return })
	for _, r := range rows {
		if r.Status != "cancelled" || !strings.HasPrefix(deref(r.Error), "CANCELLED") {
			t.Errorf("%s: %s %v", r.Hostname, r.Status, deref(r.Error))
		}
	}
	e.noStage(t)
	for h, r := range e.exec(t, "ls -A /home/student/Desktop/cancel-test 2>/dev/null | wc -l", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT) {
		if strings.TrimSpace(deref(r.Stdout)) != "0" {
			t.Errorf("%s: something was installed: %q", h, deref(r.Stdout))
		}
	}
}

// wait2 waits until the job is gone from the runner (it may be finished already).
func wait2(t *testing.T, r *Runner, id int64) (struct{}, rcmv1.JobStatus) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for r.Hub(id) != nil {
		if time.Now().After(deadline) {
			t.Fatal("job does not end")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var st string
	_ = r.store.Read(context.Background(), func(q *sqlc.Queries) error {
		j, err := q.GetJob(context.Background(), id)
		st = j.Status
		return err
	})
	return struct{}{}, statusFromDB(st)
}

func TestIntegrationWrongPassword(t *testing.T) {
	e := newReal(t, 1) // one at a time: the first host stops the job
	e.kr.Unlock(e.manage, []byte("wrong-password"))
	st, rows, _ := e.run(t, e.request(rcmv1.JobKind_JOB_KIND_VERIFY, &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}))
	if st != rcmv1.JobStatus_JOB_STATUS_FAILED {
		t.Errorf("status = %v", st)
	}
	var failed, cancelled int
	for h, r := range rows {
		switch r.Status {
		case "failed":
			failed++
			if !strings.HasPrefix(deref(r.Error), "AUTH_FAILED") {
				t.Errorf("%s: %v", h, deref(r.Error))
			}
		case "cancelled":
			cancelled++
		default:
			t.Errorf("%s: %s", h, r.Status)
		}
	}
	if failed != 1 || cancelled != 2 {
		t.Errorf("failed=%d cancelled=%d", failed, cancelled)
	}
	if e.kr.Has(e.manage) {
		t.Error("keyring is not locked")
	}
	if _, err := e.runner.Start(context.Background(), e.req()); err == nil || !strings.HasPrefix(err.Error(), "LOCKED") {
		t.Errorf("start after the failure: %v", err)
	}

	// wrong sudo password cannot be made with this setup, but a user that is
	// not in sudoers gives SUDO_DENIED and the job goes on for the other hosts.
	e.kr.Unlock(e.manage, []byte(e.env.NoSudo.Password))
	err := e.store.Write(context.Background(), func(q *sqlc.Queries) error {
		_, err := q.UpdateAccount(context.Background(), sqlc.UpdateAccountParams{ID: e.manage, Label: "T", Username: e.env.NoSudo.User, Role: "manage"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, rows, _ = e.run(t, e.request(rcmv1.JobKind_JOB_KIND_VERIFY, &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}))
	for h, r := range rows {
		if r.Status != "failed" || !strings.HasPrefix(deref(r.Error), "SUDO_DENIED") {
			t.Errorf("nosudo %s: %s %v", h, r.Status, deref(r.Error))
		}
	}
	if !e.kr.Has(e.manage) {
		t.Error("SUDO_DENIED must not lock the account")
	}
}

func TestIntegrationHostKeyChanged(t *testing.T) {
	e := newReal(t, 8)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	h0 := e.env.Hosts[0]
	ep := sshx.Endpoint{Host: h0.Host, Port: h0.Port}
	hk := sshx.DBHostKeys{Store: e.store}
	if err := hk.Save(context.Background(), ep.String(), sshx.StoredKey{Type: sp.Type(), KeyB64: base64.StdEncoding.EncodeToString(sp.Marshal()), Fingerprint: ssh.FingerprintSHA256(sp)}); err != nil {
		t.Fatal(err)
	}
	st, rows, _ := e.run(t, e.request(rcmv1.JobKind_JOB_KIND_VERIFY, &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}))
	if st != rcmv1.JobStatus_JOB_STATUS_FAILED {
		t.Errorf("status = %v", st)
	}
	bad := rows[h0.Name]
	code, msg := SplitError(deref(bad.Error))
	if bad.Status != "failed" || code != "HOST_KEY_CHANGED" || strings.Count(msg, "SHA256:") != 2 || !strings.Contains(msg, ssh.FingerprintSHA256(sp)) {
		t.Errorf("changed key: %s %q", bad.Status, deref(bad.Error))
	}
	for _, h := range e.env.Hosts[1:] {
		if rows[h.Name].Status != "ok" {
			t.Errorf("%s: %s", h.Name, rows[h.Name].Status)
		}
	}
	if !e.kr.Has(e.manage) {
		t.Error("HOST_KEY_CHANGED must not lock the account")
	}
}

func TestIntegrationCheckLogin(t *testing.T) {
	e := newReal(t, 8)
	ctx := context.Background()
	var host sqlc.Host
	var manage, target sqlc.Account
	_ = e.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		if host, err = q.GetHost(ctx, e.hosts[0]); err != nil {
			return err
		}
		if manage, err = q.GetAccount(ctx, e.manage); err != nil {
			return err
		}
		target, err = q.GetAccount(ctx, e.target)
		return err
	})
	if err := CheckLogin(ctx, e.store, host, manage, []byte(e.env.Manage.Password)); err != nil {
		t.Errorf("good manage login: %v", err)
	}
	if err := CheckLogin(ctx, e.store, host, target, []byte(e.env.Target.Password)); err != nil {
		t.Errorf("good target login: %v", err)
	}
	if err := CheckLogin(ctx, e.store, host, manage, []byte("bad")); ErrorCode(err) != sshx.CodeAuthFailed {
		t.Errorf("bad password: %v", err)
	}
	manage.Username = e.env.NoSudo.User
	if err := CheckLogin(ctx, e.store, host, manage, []byte(e.env.NoSudo.Password)); ErrorCode(err) != sshx.CodeSudoDenied {
		t.Errorf("no sudo: %v", err)
	}
	host.Port = 1
	if err := CheckLogin(ctx, e.store, host, manage, []byte("x")); ErrorCode(err) != sshx.CodeUnreachable {
		t.Errorf("unreachable: %v", err)
	}
}
