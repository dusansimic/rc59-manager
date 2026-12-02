package jobs

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

func TestEndpointOf(t *testing.T) {
	t.Parallel()
	addr := func(s string) *string { return &s }
	tests := []struct {
		name string
		h    sqlc.Host
		want sshx.Endpoint
	}{
		{"host name", sqlc.Host{Hostname: "rc101", Port: 22}, sshx.Endpoint{Host: "rc101", Port: 22}},
		{"address wins", sqlc.Host{Hostname: "rc101", Address: addr("10.0.0.5"), Port: 2222}, sshx.Endpoint{Host: "10.0.0.5", Port: 2222}},
		{"address trimmed", sqlc.Host{Hostname: "rc101", Address: addr(" 10.0.0.5 "), Port: 22}, sshx.Endpoint{Host: "10.0.0.5", Port: 22}},
		{"blank address", sqlc.Host{Hostname: "rc101", Address: addr("  "), Port: 22}, sshx.Endpoint{Host: "rc101", Port: 22}},
	}
	for _, tc := range tests {
		if got := EndpointOf(tc.h); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestPushChmod(t *testing.T) {
	t.Parallel()
	tests := []struct {
		mode   rcmv1.PushMode
		custom string
		want   string
	}{
		{rcmv1.PushMode_PUSH_MODE_PRESERVE, "", ""},
		{rcmv1.PushMode_PUSH_MODE_UNSPECIFIED, "", ""},
		{rcmv1.PushMode_PUSH_MODE_READ_ONLY, "", "u=rX,go=rX"},
		{rcmv1.PushMode_PUSH_MODE_PRIVATE, "", "u=rwX,go="},
		{rcmv1.PushMode_PUSH_MODE_CUSTOM, "g+w", "g+w"},
	}
	for _, tc := range tests {
		if got := pushChmod(&rcmv1.PushParams{Mode: tc.mode, CustomMode: tc.custom}); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.mode, got, tc.want)
		}
	}
}

// sshEnv is a fake host plus the pieces to run one task.
type sshEnv struct {
	srv    *fakeSSH
	store  *db.Store
	exec   *SSHExecutor
	stdout *syncBuf
	stderr *syncBuf
	host   sqlc.Host
}

func newSSHEnv(t *testing.T, fn func(*fakeExec) int) *sshEnv {
	t.Helper()
	f := newFixture(t, 1, 1)
	srv := startFakeSSH(t, fn)
	return &sshEnv{
		srv: srv, store: f.store, exec: NewSSHExecutor(f.store),
		stdout: &syncBuf{}, stderr: &syncBuf{},
		host: sqlc.Host{ID: f.hosts[0], Hostname: "127.0.0.1", Port: int64(srv.Port)},
	}
}

func (e *sshEnv) task(kind rcmv1.JobKind, params *rcmv1.JobParams, pw string) *HostTask {
	settings := db.DefaultSettings()
	settings.SSHTimeoutS = 5
	return &HostTask{
		Spec: &Spec{
			Kind:   kind,
			Manage: sqlc.Account{Username: fakeUser, Role: "manage"},
			Target: &sqlc.Account{Username: "student", Role: "target"},
			Params: params,
		},
		Host: e.host, Settings: settings, ManagePW: []byte(pw), Stdout: e.stdout, Stderr: e.stderr,
	}
}

func execParams(cmd string, runAs rcmv1.ExecRunAs, timeoutS int32) *rcmv1.JobParams {
	return &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{Command: cmd, RunAs: runAs, TimeoutS: timeoutS}}}
}

func cleanParams(path string, mode rcmv1.CleanMode, dry bool) *rcmv1.JobParams {
	return &rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: &rcmv1.CleanParams{Path: path, Mode: mode, DryRun: dry}}}
}

func TestSSHExecutorExec(t *testing.T) {
	t.Parallel()
	env := newSSHEnv(t, func(e *fakeExec) int {
		if isSudo(e.Cmd) {
			if !sudoOK(e) {
				return 1
			}
			switch {
			case strings.Contains(e.Cmd, "-u 'student'"):
				_, _ = io.WriteString(e.Stdout, "as-target\n")
			default:
				_, _ = io.WriteString(e.Stdout, "as-root secret-pw\n")
			}
			return 0
		}
		switch {
		case strings.Contains(e.Cmd, "fail-me"):
			_, _ = io.WriteString(e.Stderr, "nope\n")
			return 5
		}
		_, _ = io.WriteString(e.Stdout, "as-manage\n")
		return 0
	})
	ctx := context.Background()
	run := func(cmd string, runAs rcmv1.ExecRunAs) (HostResult, string, string) {
		env.stdout, env.stderr = &syncBuf{}, &syncBuf{}
		res := env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_EXEC, execParams(cmd, runAs, 0), fakePass))
		return res, env.stdout.String(), env.stderr.String()
	}

	res, out, errOut := run("id", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE)
	if res.Err != nil || res.ExitCode == nil || *res.ExitCode != 0 || out != "as-manage\n" {
		t.Errorf("manage: %+v out %q", res, out)
	}
	// The new host key goes to stderr for exec, so stdout holds only the output.
	if !strings.Contains(errOut, "new host key saved for 127.0.0.1:") {
		t.Errorf("no host key line on stderr: %q", errOut)
	}
	res, out, _ = run("id", rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT)
	if res.Err != nil || out != "as-root ***\n" {
		t.Errorf("root: %+v out %q", res, out)
	}
	res, out, errOut = run("id", rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET)
	if res.Err != nil || out != "as-target\n" {
		t.Errorf("target: %+v out %q", res, out)
	}
	if strings.Contains(errOut, "new host key") {
		t.Errorf("known host key was logged again: %q", errOut)
	}
	res, _, errOut = run("fail-me", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE)
	if res.ExitCode == nil || *res.ExitCode != 5 || sshx.CodeOf(res.Err) != sshx.CodeRemoteError || !strings.Contains(res.Err.Error(), "exit code 5") || errOut != "nope\n" {
		t.Errorf("failing command: %+v stderr %q", res, errOut)
	}
}

func TestSSHExecutorLoginFailures(t *testing.T) {
	t.Parallel()
	env := newSSHEnv(t, func(*fakeExec) int { return 0 })
	ctx := context.Background()

	res := env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_EXEC, execParams("id", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE, 0), "wrong"))
	if sshx.CodeOf(res.Err) != sshx.CodeAuthFailed {
		t.Errorf("wrong password: %v", res.Err)
	}
	// The login works, but sudo rejects the password: fatal for the job.
	rejecting := newSSHEnv(t, func(e *fakeExec) int {
		if isSudo(e.Cmd) {
			_, _ = io.WriteString(e.Stderr, "Sorry, try again.\n")
			return 1
		}
		return 0
	})
	res = rejecting.exec.Run(ctx, rejecting.task(rcmv1.JobKind_JOB_KIND_VERIFY, &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}, fakePass))
	if sshx.CodeOf(res.Err) != sshx.CodeSudoBadPassword || !sshx.IsFatalForJob(res.Err) {
		t.Errorf("verify with bad sudo: %v", res.Err)
	}
	// Unknown job kind.
	res = env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_UNSPECIFIED, nil, fakePass))
	if sshx.CodeOf(res.Err) != sshx.CodeRemoteError {
		t.Errorf("unknown kind: %v", res.Err)
	}
	// Nothing listens: unreachable.
	env.host.Port = 1
	res = env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_EXEC, execParams("id", rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE, 0), fakePass))
	if sshx.CodeOf(res.Err) != sshx.CodeUnreachable {
		t.Errorf("unreachable: %v", res.Err)
	}
}

func TestSSHExecutorVerify(t *testing.T) {
	t.Parallel()
	missing := ""
	env := newSSHEnv(t, func(e *fakeExec) int {
		if isSudo(e.Cmd) {
			if !sudoOK(e) {
				return 1
			}
			return 0
		}
		if strings.Contains(e.Cmd, "scp") && missing == "scp" {
			return 9
		}
		if strings.Contains(e.Cmd, "getent") && missing == "user" {
			return 6
		}
		return 0
	})
	params := &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}
	ctx := context.Background()

	res := env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_VERIFY, params, fakePass))
	if res.Err != nil {
		t.Fatalf("verify: %v", res.Err)
	}
	if out := env.stdout.String(); !strings.Contains(out, "login ok, sudo ok") || !strings.Contains(out, "target user student ok, scp ok") {
		t.Errorf("stdout = %q", out)
	}
	missing = "user"
	res = env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_VERIFY, params, fakePass))
	if sshx.CodeOf(res.Err) != sshx.CodeTargetUserMissing {
		t.Errorf("missing user: %v", res.Err)
	}
}

func TestSSHExecutorClean(t *testing.T) {
	t.Parallel()
	env := newSSHEnv(t, func(e *fakeExec) int {
		switch {
		case isSudo(e.Cmd):
			if !sudoOK(e) {
				return 1
			}
			if strings.Contains(e.Cmd, "RCM_COUNT") {
				_, _ = io.WriteString(e.Stdout, "RCM_PATH=/home/student/Desktop\n/home/student/Desktop/a\n/home/student/Desktop/b\nRCM_COUNT=2\n")
			}
			return 0
		case strings.HasPrefix(e.Cmd, "getent passwd"):
			_, _ = io.WriteString(e.Stdout, "student:x:1001:1001::/home/student:/bin/sh\n")
			return 0
		}
		return 0
	})
	ctx := context.Background()
	contents, folder := rcmv1.CleanMode_CLEAN_MODE_CONTENTS, rcmv1.CleanMode_CLEAN_MODE_FOLDER
	run := func(path string, mode rcmv1.CleanMode, dry bool) (HostResult, string) {
		env.stdout = &syncBuf{}
		res := env.exec.Run(ctx, env.task(rcmv1.JobKind_JOB_KIND_CLEAN, cleanParams(path, mode, dry), fakePass))
		return res, env.stdout.String()
	}

	res, out := run("{home}/Desktop", contents, true)
	if res.Err != nil || !strings.Contains(out, "dry run: contents of /home/student/Desktop") ||
		!strings.Contains(out, "/home/student/Desktop/a\n") || !strings.Contains(out, "items in the folder: 2 (first 2 shown)") {
		t.Errorf("dry run: %v\n%s", res.Err, out)
	}
	res, out = run("{home}/Desktop", contents, false)
	if res.Err != nil || !strings.Contains(out, "deleted contents of /home/student/Desktop") {
		t.Errorf("delete: %v\n%s", res.Err, out)
	}
	res, out = run("{home}/Desktop", folder, false)
	if res.Err != nil || !strings.Contains(out, "deleted folder of /home/student/Desktop") {
		t.Errorf("delete folder: %v\n%s", res.Err, out)
	}
	res, _ = run("{home}", folder, false)
	if sshx.CodeOf(res.Err) != sshx.CodeUnsafePath || !strings.Contains(res.Err.Error(), "home folder") {
		t.Errorf("delete home folder: %v", res.Err)
	}
	for _, bad := range []string{"/etc/ssh", "relative", "{home}/../x"} {
		res, _ = run(bad, contents, false)
		if sshx.CodeOf(res.Err) != sshx.CodeUnsafePath {
			t.Errorf("%q: %v", bad, res.Err)
		}
	}
}

func TestSSHExecutorTargetMissing(t *testing.T) {
	t.Parallel()
	env := newSSHEnv(t, func(e *fakeExec) int {
		if strings.HasPrefix(e.Cmd, "getent passwd") {
			return 2
		}
		return 0
	})
	res := env.exec.Run(context.Background(), env.task(rcmv1.JobKind_JOB_KIND_CLEAN, cleanParams("{home}/x", rcmv1.CleanMode_CLEAN_MODE_CONTENTS, false), fakePass))
	if sshx.CodeOf(res.Err) != sshx.CodeTargetUserMissing {
		t.Errorf("err = %v", res.Err)
	}
}

func TestCheckLogin(t *testing.T) {
	t.Parallel()
	env := newSSHEnv(t, func(e *fakeExec) int {
		if isSudo(e.Cmd) {
			if !sudoOK(e) {
				return 1
			}
		}
		return 0
	})
	ctx := context.Background()
	manage := sqlc.Account{Username: fakeUser, Role: "manage"}
	target := sqlc.Account{Username: fakeUser, Role: "target"}

	if err := CheckLogin(ctx, env.store, env.host, manage, []byte(fakePass)); err != nil {
		t.Errorf("manage login: %v", err)
	}
	if err := CheckLogin(ctx, env.store, env.host, target, []byte(fakePass)); err != nil {
		t.Errorf("target login: %v", err)
	}
	if err := CheckLogin(ctx, env.store, env.host, manage, []byte("wrong")); sshx.CodeOf(err) != sshx.CodeAuthFailed {
		t.Errorf("wrong password: %v", err)
	}
	// The sudo check ran only for the manage account.
	var sudoCalls int
	for _, c := range env.srv.Commands() {
		if isSudo(c) {
			sudoCalls++
		}
	}
	if sudoCalls != 1 {
		t.Errorf("sudo calls = %d, want 1", sudoCalls)
	}
	// Host key was saved by the first login.
	var n int
	_ = env.store.Read(ctx, func(q *sqlc.Queries) error {
		_, err := q.GetKnownHost(ctx, sshx.Endpoint{Host: "127.0.0.1", Port: env.srv.Port}.String())
		if err == nil {
			n = 1
		}
		return err
	})
	if n != 1 {
		t.Error("host key not saved")
	}
	// Closed store: settings cannot be read.
	_ = env.store.Close()
	if err := CheckLogin(ctx, env.store, env.host, manage, []byte(fakePass)); err == nil {
		t.Error("closed store: want error")
	}
}
