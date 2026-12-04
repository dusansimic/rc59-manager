//go:build integration

package scp_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/scp"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
	"github.com/dusansimic/rc59-manager/backend/internal/testenv"
)

func dial(t *testing.T, env *testenv.Env, i int, c testenv.Cred) *sshx.Client {
	t.Helper()
	h := env.Hosts[i]
	cl, err := sshx.Dial(context.Background(), sshx.Endpoint{Host: h.Host, Port: h.Port}, c.User, []byte(c.Password), &sshx.MemHostKeys{}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	return cl
}

func write(t *testing.T, root, rel string, data []byte, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_650_000_000, 0)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

func makeTree(t *testing.T, root string) {
	t.Helper()
	big := make([]byte, 50<<20)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	write(t, root, "proj/empty.txt", nil, 0o644)
	write(t, root, "proj/with space/čšž ünï 日本.txt", []byte("hello"), 0o640)
	write(t, root, "proj/it's a \"name\" $x/`id`.txt", []byte("quoted"), 0o600)
	write(t, root, "proj/bin/run.sh", []byte("#!/bin/sh\necho hi\n"), 0o750)
	write(t, root, "proj/big.bin", big, 0o640)
	if err := os.MkdirAll(filepath.Join(root, "proj", "empty dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "proj", "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "d " + fi.Mode().Perm().String()
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		out[rel] = "f " + fi.Mode().Perm().String() + " " + string(h.Sum(nil)) + " " + fi.ModTime().UTC().Format(time.RFC3339)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sudo(t *testing.T, c *sshx.Client, pw, script string) string {
	t.Helper()
	out, err := c.SudoScript(context.Background(), script, []byte(pw))
	if err != nil {
		t.Fatalf("sudo script %q: %v", script, err)
	}
	return out
}

func TestRoundTrip(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env, 0, env.Manage)
	ctx := context.Background()
	src, back := t.TempDir(), t.TempDir()
	makeTree(t, src)

	stage, err := sshx.MakeStage(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sshx.RemoveStage(context.Background(), c, stage) }()

	total, err := scp.TotalSize([]string{filepath.Join(src, "proj")})
	if err != nil || total < 50<<20 {
		t.Fatalf("total %d %v", total, err)
	}
	var last int64
	if err := scp.Send(ctx, c, []string{filepath.Join(src, "proj")}, stage, func(n int64) { last = n }); err != nil {
		t.Fatal(err)
	}
	if last != total {
		t.Errorf("send progress %d != %d", last, total)
	}

	last = 0
	if err := scp.Receive(ctx, c, stage+"/proj", back, func(n int64) { last = n }); err != nil {
		t.Fatal(err)
	}
	if last != total {
		t.Errorf("receive progress %d != %d", last, total)
	}
	want, got := snapshot(t, src), snapshot(t, back)
	delete(want, ".")
	delete(got, ".")
	if len(want) != len(got) {
		t.Fatalf("entries want %d got %d", len(want), len(got))
	}
	for k, v := range want {
		if strings.HasPrefix(v, "d ") {
			if got[k] != v {
				t.Errorf("%q: want %q got %q", k, v, got[k])
			}
			continue
		}
		if got[k] != v {
			t.Errorf("%q differs: want %.20q got %.20q", k, v, got[k])
		}
	}
}

func TestReceiveMissing(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env, 0, env.Manage)
	err := scp.Receive(context.Background(), c, "/nonexistent/path", t.TempDir(), nil)
	if sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "No such file") {
		t.Fatalf("got %v", err)
	}
}

func TestSendCancel(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env, 0, env.Manage)
	src := t.TempDir()
	write(t, src, "big", bytes.Repeat([]byte("x"), 200<<20), 0o644)
	stage, err := sshx.MakeStage(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sshx.RemoveStage(context.Background(), c, stage) }()
	ctx, cancel := context.WithCancel(context.Background())
	err = scp.Send(ctx, c, []string{filepath.Join(src, "big")}, stage, func(n int64) {
		if n > 1<<20 {
			cancel()
		}
	})
	if sshx.CodeOf(err) != sshx.CodeCancelled {
		t.Fatalf("got %v", err)
	}
}

func TestPushFinalize(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env, 0, env.Manage)
	ctx := context.Background()
	src := t.TempDir()
	write(t, src, "exam/a.txt", []byte("A"), 0o600)
	write(t, src, "exam/sub dir/b.txt", []byte("B"), 0o640)
	write(t, src, "single file.txt", []byte("S"), 0o644)

	// A unique folder per run: other tests use the same containers.
	base := "/home/student/Desktop/rcm-scp-" + rand.Text()
	t.Cleanup(func() {
		_, _ = c.SudoScript(context.Background(), "rm -rf "+base, []byte(env.Manage.Password))
	})

	stage, err := sshx.MakeStage(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := scp.Send(ctx, c, []string{filepath.Join(src, "exam"), filepath.Join(src, "single file.txt")}, stage, nil); err != nil {
		t.Fatal(err)
	}
	params := sshx.PushParams{
		Stage: stage, Dest: "" + base + "/x", TopItems: []string{"exam", "single file.txt"},
		Owner: "student", Chmod: "u=rX,go=rX",
	}
	script, err := sshx.PushFinalizeScript(params)
	if err != nil {
		t.Fatal(err)
	}
	sudo(t, c, env.Manage.Password, script)

	got := sudo(t, c, env.Manage.Password, `stat -c '%U:%G %a %n' `+base+`/x `+base+`/x/exam `+base+`/x/exam/a.txt "`+base+`/x/single file.txt"; test ! -e `+sshx.Quote(stage)+` && echo stage-gone`)
	// chmod u=rX,go=rX gives read-only files (444) and folders (555).
	want := "student:student 755 " + base + "/x\n" +
		"student:student 555 " + base + "/x/exam\n" +
		"student:student 444 " + base + "/x/exam/a.txt\n" +
		"student:student 444 " + base + "/x/single file.txt\n" +
		"stage-gone\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// Folders created on the way to DEST (Desktop) belong to the owner too.
	if o := sudo(t, c, env.Manage.Password, "stat -c '%U %a' "+base); o != "student 755\n" {
		t.Fatalf("created parent: %q", o)
	}

	// An existing DEST keeps its owner and mode.
	sudo(t, c, env.Manage.Password, "mkdir -p "+base+"/keep && chmod 711 "+base+"/keep")
	stageK, _ := sshx.MakeStage(ctx, c)
	if err := scp.Send(ctx, c, []string{filepath.Join(src, "exam")}, stageK, nil); err != nil {
		t.Fatal(err)
	}
	pk := params
	pk.Stage, pk.Dest, pk.TopItems = stageK, ""+base+"/keep", []string{"exam"}
	script, _ = sshx.PushFinalizeScript(pk)
	sudo(t, c, env.Manage.Password, script)
	if o := sudo(t, c, env.Manage.Password, "stat -c '%U %a' "+base+"/keep"); o != "root 711\n" {
		t.Fatalf("existing dest changed: %q", o)
	}

	// Conflict = fail
	stage2, _ := sshx.MakeStage(ctx, c)
	if err := scp.Send(ctx, c, []string{filepath.Join(src, "exam")}, stage2, nil); err != nil {
		t.Fatal(err)
	}
	p2 := params
	p2.Stage, p2.TopItems, p2.FailOnConflict = stage2, []string{"exam"}, true
	script, _ = sshx.PushFinalizeScript(p2)
	_, err = c.SudoScript(ctx, script, []byte(env.Manage.Password))
	if sshx.CodeOf(err) != sshx.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
	if err := sshx.RemoveStage(ctx, c, stage2); err != nil {
		t.Fatal(err)
	}

	// Unknown owner
	stage3, _ := sshx.MakeStage(ctx, c)
	p3 := params
	p3.Stage, p3.TopItems, p3.Owner = stage3, nil, "nosuchuser"
	script, _ = sshx.PushFinalizeScript(p3)
	_, err = c.SudoScript(ctx, script, []byte(env.Manage.Password))
	if sshx.CodeOf(err) != sshx.CodeTargetUserMissing {
		t.Fatalf("want TARGET_USER_MISSING, got %v", err)
	}
	_ = sshx.RemoveStage(ctx, c, stage3)

	// Collect it back: stage, size limit, receive.
	cs, err := sshx.CollectStageScript(sshx.CollectParams{Src: "" + base + "/x/exam", MaxKB: 1024, Manage: env.Manage.User})
	if err != nil {
		t.Fatal(err)
	}
	out := sudo(t, c, env.Manage.Password, cs)
	cstage, _ := sshx.ParseCollectOutput(out)
	if !strings.HasPrefix(cstage, "/tmp/rcm.") {
		t.Fatalf("collect output %q", out)
	}
	back := t.TempDir()
	// The files are read-only (mode 555/444); make the folder removable for cleanup.
	t.Cleanup(func() {
		_ = filepath.WalkDir(back, func(p string, _ fs.DirEntry, _ error) error { _ = os.Chmod(p, 0o700); return nil })
	})
	if err := scp.Receive(ctx, c, cstage+"/exam", back, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(back, "exam", "sub dir", "b.txt")); err != nil || string(b) != "B" {
		t.Fatalf("collected: %q %v", b, err)
	}
	if err := sshx.RemoveStage(ctx, c, cstage); err != nil {
		t.Fatal(err)
	}
	small, _ := sshx.CollectStageScript(sshx.CollectParams{Src: "" + base + "/x", MaxKB: 0, Manage: env.Manage.User})
	if _, err := c.SudoScript(ctx, small, []byte(env.Manage.Password)); sshx.CodeOf(err) != sshx.CodeTooLarge {
		t.Fatalf("want TOO_LARGE, got %v", err)
	}
	missing, _ := sshx.CollectStageScript(sshx.CollectParams{Src: "/home/student/nothing here", MaxKB: 10, Manage: env.Manage.User})
	if _, err := c.SudoScript(ctx, missing, []byte(env.Manage.Password)); sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing source: %v", err)
	}

	// Clean: unsafe paths first.
	for _, p := range []sshx.CleanParams{
		{Target: "student", Path: "/home/student", Mode: "folder"},
		{Target: "student", Path: "/home/teacher/x", Mode: "contents"},
		{Target: "student", Path: "/home/student/../teacher", Mode: "contents"}, // refused locally
	} {
		s, err := sshx.CleanScript(p)
		if err == nil {
			_, err = c.SudoScript(ctx, s, []byte(env.Manage.Password))
		}
		if sshx.CodeOf(err) != sshx.CodeUnsafePath {
			t.Errorf("%+v: want UNSAFE_PATH, got %v", p, err)
		}
	}
	// A symlink in the home that points out of it.
	sudo(t, c, env.Manage.Password, "ln -sfn /etc /home/student/etclink")
	s, _ := sshx.CleanScript(sshx.CleanParams{Target: "student", Path: "/home/student/etclink", Mode: "contents"})
	if _, err := c.SudoScript(ctx, s, []byte(env.Manage.Password)); sshx.CodeOf(err) != sshx.CodeUnsafePath {
		t.Errorf("symlink: %v", err)
	}
	sudo(t, c, env.Manage.Password, "rm -f /home/student/etclink")

	// Dry run lists entries.
	s, _ = sshx.CleanScript(sshx.CleanParams{Target: "student", Path: "" + base + "/x", Mode: "contents", DryRun: true})
	dry := sudo(t, c, env.Manage.Password, s)
	entries, count := sshx.ParseCleanOutput(dry)
	if count != "2" || len(entries) != 2 {
		t.Fatalf("dry run: count=%s entries=%v\n%s", count, entries, dry)
	}
	if o := sudo(t, c, env.Manage.Password, "ls "+base+"/x | wc -l"); strings.TrimSpace(o) != "2" {
		t.Fatalf("dry run must not delete: %s", o)
	}
	// Real delete of contents, then of folder.
	s, _ = sshx.CleanScript(sshx.CleanParams{Target: "student", Path: "" + base + "/x", Mode: "contents"})
	sudo(t, c, env.Manage.Password, s)
	if o := sudo(t, c, env.Manage.Password, "ls -A "+base+"/x | wc -l"); strings.TrimSpace(o) != "0" {
		t.Fatalf("contents not deleted: %s", o)
	}
	s, _ = sshx.CleanScript(sshx.CleanParams{Target: "student", Path: "" + base + "/x", Mode: "folder"})
	sudo(t, c, env.Manage.Password, s)
	if o := sudo(t, c, env.Manage.Password, "test -e "+base+"/x && echo yes || echo no"); strings.TrimSpace(o) != "no" {
		t.Fatalf("folder not deleted: %s", o)
	}

	// A file in the path gives NOT_A_FOLDER and the file stays as it is.
	sudo(t, c, env.Manage.Password, "printf keep > "+base+"/blocker")
	stageB, _ := sshx.MakeStage(ctx, c)
	if err := scp.Send(ctx, c, []string{filepath.Join(src, "exam")}, stageB, nil); err != nil {
		t.Fatal(err)
	}
	pb := params
	pb.Stage, pb.Dest, pb.TopItems = stageB, base+"/blocker/x", []string{"exam"}
	script, _ = sshx.PushFinalizeScript(pb)
	if _, err := c.SudoScript(ctx, script, []byte(env.Manage.Password)); sshx.CodeOf(err) != sshx.CodeNotAFolder {
		t.Fatalf("want NOT_A_FOLDER, got %v", err)
	}
	if o := sudo(t, c, env.Manage.Password, "cat "+base+"/blocker"); o != "keep" {
		t.Fatalf("blocking file changed: %q", o)
	}
	_ = sshx.RemoveStage(ctx, c, stageB)
}
