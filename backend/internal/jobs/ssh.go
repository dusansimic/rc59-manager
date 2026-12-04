package jobs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/scp"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

const cleanupTimeout = 30 * time.Second

// SSHExecutor runs the jobs on real hosts over SSH.
type SSHExecutor struct {
	hk sshx.HostKeyStore
}

// NewSSHExecutor returns an executor that keeps host keys in the database.
func NewSSHExecutor(store *db.Store) *SSHExecutor {
	return &SSHExecutor{hk: sshx.DBHostKeys{Store: store}}
}

// EndpointOf returns the address and port to connect to: the address
// override when set, else the host name.
func EndpointOf(h sqlc.Host) sshx.Endpoint {
	host := h.Hostname
	if h.Address != nil && strings.TrimSpace(*h.Address) != "" {
		host = strings.TrimSpace(*h.Address)
	}
	return sshx.Endpoint{Host: host, Port: int(h.Port)}
}

// Run implements Executor.
func (e *SSHExecutor) Run(ctx context.Context, t *HostTask) HostResult {
	spec := t.Spec
	// Log lines go to stderr for exec, so stdout holds only the command output.
	logw := t.Stdout
	if spec.Kind == rcmv1.JobKind_JOB_KIND_EXEC {
		logw = t.Stderr
	}
	ep := EndpointOf(t.Host)
	c, err := sshx.Dial(ctx, ep, spec.Manage.Username, t.ManagePW, e.hk,
		time.Duration(t.Settings.SSHTimeoutS)*time.Second,
		sshx.WithOnNewHostKey(func(endpoint, fp string) {
			_, _ = fmt.Fprintf(logw, "new host key saved for %s: %s\n", endpoint, fp)
		}))
	if err != nil {
		return HostResult{Err: err}
	}
	defer func() { _ = c.Close() }()

	op := &hostOp{t: t, c: c, ctx: ctx}
	switch spec.Kind {
	case rcmv1.JobKind_JOB_KIND_PUSH:
		return op.push()
	case rcmv1.JobKind_JOB_KIND_COLLECT:
		return op.collect()
	case rcmv1.JobKind_JOB_KIND_EXEC:
		return op.exec()
	case rcmv1.JobKind_JOB_KIND_CLEAN:
		return op.clean()
	case rcmv1.JobKind_JOB_KIND_VERIFY:
		return op.verify()
	}
	return HostResult{Err: sshx.Errorf(sshx.CodeRemoteError, "unknown job kind")}
}

type hostOp struct {
	t   *HostTask
	c   *sshx.Client
	ctx context.Context //nolint:containedctx // one short lived operation per host
}

func (o *hostOp) target() string {
	if o.t.Spec.Target == nil {
		return ""
	}
	return o.t.Spec.Target.Username
}

// home returns the home folder of the target user.
func (o *hostOp) home() (string, error) {
	if o.t.Spec.Target == nil {
		return "", nil
	}
	return sshx.ResolveHome(o.ctx, o.c, o.target())
}

// expand resolves a path template for this host.
func (o *hostOp) expand(tmpl string) (string, error) {
	home := ""
	if strings.Contains(tmpl, "{home}") {
		var err error
		if home, err = o.home(); err != nil {
			return "", err
		}
	}
	p, err := sshx.ExpandPath(tmpl, home, o.target(), o.t.Host.Hostname)
	if err != nil {
		return "", &sshx.Error{Code: sshx.CodeUnsafePath, Msg: err.Error()}
	}
	return p, nil
}

// sudo runs a script with sudo and maps the exit code to an error.
func (o *hostOp) sudo(script string, stdout io.Writer, as string) error {
	var errb bytes.Buffer
	stderr := io.MultiWriter(o.t.Stderr, &errb)
	var exit int
	var err error
	if as != "" {
		exit, err = o.c.SudoAs(o.ctx, as, script, o.t.ManagePW, stdout, stderr)
	} else {
		exit, err = o.c.Sudo(o.ctx, script, o.t.ManagePW, stdout, stderr)
	}
	if err != nil {
		return err
	}
	if me := sshx.MapScriptExit(exit, errb.String()); me != nil {
		return me
	}
	return nil
}

func (o *hostOp) removeStage(stage string) {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	if err := sshx.RemoveStage(ctx, o.c, stage); err != nil {
		_, _ = fmt.Fprintf(o.t.Stderr, "warning: cannot remove %s: %v\n", stage, err)
	}
}

// ---- push ----

func pushChmod(p *rcmv1.PushParams) string {
	switch p.GetMode() {
	case rcmv1.PushMode_PUSH_MODE_READ_ONLY:
		return "u=rX,go=rX"
	case rcmv1.PushMode_PUSH_MODE_PRIVATE:
		return "u=rwX,go="
	case rcmv1.PushMode_PUSH_MODE_CUSTOM:
		return p.GetCustomMode()
	}
	return ""
}

func (o *hostOp) push() HostResult {
	p := o.t.Spec.Params.GetPush()
	total := o.t.Spec.BytesTotal
	o.t.Report("resolving destination", 0, total)
	dest, err := o.expand(p.GetDest())
	if err != nil {
		return HostResult{Err: err}
	}
	owner := "root"
	switch p.GetOwner() {
	case rcmv1.PushOwner_PUSH_OWNER_MANAGE:
		owner = o.t.Spec.Manage.Username
	case rcmv1.PushOwner_PUSH_OWNER_TARGET:
		owner = o.target()
	}
	items := make([]string, len(p.GetSources()))
	for i, s := range p.GetSources() {
		items[i] = filepath.Base(s)
	}
	o.t.Report("checking destination", 0, total)
	check, err := sshx.PushCheckScript(sshx.PushCheckParams{Dest: dest, Owner: owner})
	if err != nil {
		return HostResult{Err: err}
	}
	if err := o.sudo(check, o.t.Stdout, ""); err != nil {
		return HostResult{Err: err}
	}
	o.t.Report("preparing", 0, total)
	stage, err := sshx.MakeStage(o.ctx, o.c)
	if err != nil {
		return HostResult{Err: err}
	}
	defer o.removeStage(stage)

	var done int64
	err = scp.SendOptions(o.ctx, o.c, p.GetSources(), stage, &scp.Options{
		Progress: func(n int64) {
			done = n
			o.t.Report("uploading", n, total)
		},
		Skipped: func(path, why string) {
			_, _ = fmt.Fprintf(o.t.Stdout, "skipped %s: %s\n", path, why)
		},
	})
	if err != nil {
		return HostResult{Err: err, Bytes: done}
	}
	script, err := sshx.PushFinalizeScript(sshx.PushParams{
		Stage: stage, Dest: dest, TopItems: items, Owner: owner, Group: p.GetGroup(), Chmod: pushChmod(p),
		Skip:           p.GetConflict() == rcmv1.PushConflict_PUSH_CONFLICT_SKIP,
		FailOnConflict: p.GetConflict() == rcmv1.PushConflict_PUSH_CONFLICT_FAIL,
	})
	if err != nil {
		return HostResult{Err: err}
	}
	o.t.Report("installing", done, total)
	if err := o.sudo(script, o.t.Stdout, ""); err != nil {
		return HostResult{Err: err, Bytes: done}
	}
	_, _ = fmt.Fprintf(o.t.Stdout, "copied %s to %s\n", strings.Join(items, ", "), dest)
	return HostResult{Bytes: max(done, total)}
}

// ---- collect ----

func (o *hostOp) collect() HostResult {
	p := o.t.Spec.Params.GetCollect()
	o.t.Report("resolving source", 0, 0)
	src, err := o.expand(p.GetSource())
	if err != nil {
		return HostResult{Err: err}
	}
	if src == "/" {
		return HostResult{Err: sshx.Errorf(sshx.CodeUnsafePath, "the whole disk cannot be collected")}
	}
	script, err := sshx.CollectStageScript(sshx.CollectParams{
		Src: src, MaxKB: int64(p.GetMaxMb()) * 1024, Manage: o.t.Spec.Manage.Username,
	})
	if err != nil {
		return HostResult{Err: err}
	}
	o.t.Report("preparing", 0, 0)
	var out bytes.Buffer
	if err := o.sudo(script, &out, ""); err != nil {
		return HostResult{Err: err}
	}
	stage, sizeKB := sshx.ParseCollectOutput(out.String())
	if !strings.HasPrefix(stage, "/tmp/rcm.") {
		return HostResult{Err: sshx.Errorf(sshx.CodeRemoteError, "unexpected stage path")}
	}
	defer o.removeStage(stage)
	kb, _ := strconv.ParseInt(sizeKB, 10, 64)
	total := kb * 1024

	local := filepath.Join(o.t.Spec.CollectDir, safeName(o.t.Host.Hostname))
	var done int64
	err = scp.ReceiveOptions(o.ctx, o.c, stage+"/"+path.Base(src), local, &scp.Options{
		Progress: func(n int64) {
			done = n
			o.t.Report("downloading", n, total)
		},
		Skipped: func(p, why string) { _, _ = fmt.Fprintf(o.t.Stdout, "skipped %s: %s\n", p, why) },
	})
	if err != nil {
		return HostResult{Err: err, Bytes: done}
	}
	if err := fixPerms(local); err != nil {
		return HostResult{Err: sshx.Errorf(sshx.CodeRemoteError, "cannot fix local permissions: %v", err), Bytes: done}
	}
	_, _ = fmt.Fprintf(o.t.Stdout, "saved to %s\n", local)
	o.t.Report("saved to "+local, done, max(done, total))
	return HostResult{Bytes: done}
}

// fixPerms does the same as chmod -R u+rwX: the owner can read and write
// everything, and enter folders.
func fixPerms(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	// The callback runs for a folder before the folder is read, so a folder
	// without the owner bits is fixed first.
	return fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm() | 0o600
		if d.IsDir() || mode&0o111 != 0 {
			mode |= 0o700
		}
		if mode != info.Mode().Perm() {
			return root.Chmod(p, mode)
		}
		return nil
	})
}

// ---- exec ----

func (o *hostOp) exec() HostResult {
	p := o.t.Spec.Params.GetExec()
	timeout := time.Duration(p.GetTimeoutS()) * time.Second
	if timeout <= 0 {
		timeout = time.Duration(o.t.Settings.ExecTimeoutS) * time.Second
	}
	ctx, cancel := context.WithTimeout(o.ctx, timeout)
	defer cancel()
	o.t.Report("running", 0, 0)
	var exit int
	var err error
	switch p.GetRunAs() {
	case rcmv1.ExecRunAs_EXEC_RUN_AS_ROOT:
		exit, err = o.c.Sudo(ctx, p.GetCommand(), o.t.ManagePW, o.t.Stdout, o.t.Stderr)
	case rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET:
		exit, err = o.c.SudoAs(ctx, o.target(), p.GetCommand(), o.t.ManagePW, o.t.Stdout, o.t.Stderr)
	default:
		exit, err = o.c.Run(ctx, "sh -c "+sshx.Quote(sshx.WrapScript(p.GetCommand())), nil, o.t.Stdout, o.t.Stderr)
	}
	if err != nil {
		return HostResult{Err: err}
	}
	res := HostResult{ExitCode: &exit}
	if exit != 0 {
		res.Err = sshx.Errorf(sshx.CodeRemoteError, "exit code %d", exit)
	}
	return res
}

// ---- clean ----

func (o *hostOp) clean() HostResult {
	p := o.t.Spec.Params.GetClean()
	o.t.Report("resolving path", 0, 0)
	target, err := o.expand(p.GetPath())
	if err != nil {
		return HostResult{Err: err}
	}
	if err := sshx.CleanPathAllowed(target); err != nil {
		return HostResult{Err: &sshx.Error{Code: sshx.CodeUnsafePath, Msg: err.Error()}}
	}
	mode := "contents"
	if p.GetMode() == rcmv1.CleanMode_CLEAN_MODE_FOLDER {
		mode = "folder"
		home, err := o.home()
		if err != nil {
			return HostResult{Err: err}
		}
		if path.Clean(home) == target {
			return HostResult{Err: sshx.Errorf(sshx.CodeUnsafePath, "the home folder cannot be deleted")}
		}
	}
	script, err := sshx.CleanScript(sshx.CleanParams{Target: o.target(), Path: target, Mode: mode, DryRun: p.GetDryRun()})
	if err != nil {
		return HostResult{Err: err}
	}
	if p.GetDryRun() {
		o.t.Report("listing", 0, 0)
	} else {
		o.t.Report("deleting", 0, 0)
	}
	var out bytes.Buffer
	if err := o.sudo(script, &out, ""); err != nil {
		return HostResult{Err: err}
	}
	if !p.GetDryRun() {
		_, _ = fmt.Fprintf(o.t.Stdout, "deleted %s of %s\n", mode, target)
		return HostResult{}
	}
	resolved := target
	for _, l := range strings.Split(out.String(), "\n") {
		if v, ok := strings.CutPrefix(l, "RCM_PATH="); ok {
			resolved = v
		}
	}
	entries, count := sshx.ParseCleanOutput(out.String())
	_, _ = fmt.Fprintf(o.t.Stdout, "dry run: %s of %s\n", mode, resolved)
	for _, e := range entries {
		_, _ = fmt.Fprintln(o.t.Stdout, e)
	}
	_, _ = fmt.Fprintf(o.t.Stdout, "items in the folder: %s (first %d shown)\n", count, len(entries))
	return HostResult{}
}

// ---- verify ----

func (o *hostOp) verify() HostResult {
	o.t.Report("checking sudo", 0, 0)
	if err := o.sudo("true", io.Discard, ""); err != nil {
		return HostResult{Err: err}
	}
	_, _ = fmt.Fprintln(o.t.Stdout, "login ok, sudo ok")
	o.t.Report("checking target user", 0, 0)
	if err := o.c.Verify(o.ctx, o.target()); err != nil {
		return HostResult{Err: err}
	}
	_, _ = fmt.Fprintf(o.t.Stdout, "target user %s ok, scp ok\n", o.target())
	return HostResult{}
}

// CheckLogin logs in to the host as the account and checks the password.
// For a manage account it also runs sudo true. It saves a new host key.
func CheckLogin(ctx context.Context, store *db.Store, h sqlc.Host, acc sqlc.Account, pw []byte) error {
	st, err := store.LoadSettings(ctx)
	if err != nil {
		return err
	}
	timeout := time.Duration(st.SSHTimeoutS) * time.Second
	ctx, cancel := context.WithTimeout(ctx, 3*timeout)
	defer cancel()
	c, err := sshx.Dial(ctx, EndpointOf(h), acc.Username, pw, sshx.DBHostKeys{Store: store}, timeout)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if acc.Role == "manage" {
		_, err = c.SudoScript(ctx, "true", pw)
	}
	return err
}
