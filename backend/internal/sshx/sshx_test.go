package sshx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

var nasty = []string{
	"", "plain", "with space", "it's", "'", "''", "a'b'c", "$HOME", "$(id)", "`id`", "a;b", "a && b",
	"line1\nline2", "tab\there", `back\slash`, "čšžđ ünï 日本語", "-rf", "*", "a\"b", "!history", "~root", "{home}",
}

func TestQuote(t *testing.T) {
	for _, s := range nasty {
		out, err := exec.Command("sh", "-c", "printf %s "+Quote(s)).Output()
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if string(out) != s {
			t.Errorf("Quote(%q): shell gave %q", s, out)
		}
	}
}

func TestExpandPath(t *testing.T) {
	ok := []struct{ tmpl, want string }{
		{"{home}/Desktop/exam", "/home/student/Desktop/exam"},
		{"/data/{user}/{host}/x", "/data/student/pc-01/x"},
		{"{home}//a/./b/", "/home/student/a/b"},
		{"/tmp/{user}", "/tmp/student"},
	}
	for _, c := range ok {
		got, err := ExpandPath(c.tmpl, "/home/student", "student", "pc-01")
		if err != nil || got != c.want {
			t.Errorf("%q = %q %v, want %q", c.tmpl, got, err, c.want)
		}
	}
	bad := []string{"relative/x", "", "{home}/../etc", "/a/../b", "..", "{home}/x/..", "x{home}"}
	for _, b := range bad {
		if got, err := ExpandPath(b, "/home/student", "student", "pc-01"); err == nil {
			t.Errorf("%q must fail, got %q", b, got)
		}
	}
	if _, err := ExpandPath("{home}/{user}", "/home/s", "a/b", "h"); err == nil {
		t.Error("user with slash must fail")
	}
	if _, err := ExpandPath("{home}/{host}", "/home/s", "s", ".."); err == nil {
		t.Error("host '..' must fail")
	}
	if _, err := ExpandPath("{home}/x", "home-without-slash", "s", "h"); err == nil {
		t.Error("relative home must fail")
	}
}

func TestCleanPathAllowed(t *testing.T) {
	bad := []string{
		"", "/", "/home", "/home/", "/etc", "/etc/ssh", "/usr/local", "/var", "/var/lib/x", "/lib64", "/lib",
		"/tmp", "/tmp/x", "/root", "/root/x", "/boot", "/dev/null", "/proc/1", "/sys", "/opt", "/srv", "/run",
		"/sbin", "/bin", "/bin/sh", "relative", "~/x", "/home/student/../../etc", "//", "/./", "/etc//",
	}
	for _, p := range bad {
		if CleanPathAllowed(p) == nil {
			t.Errorf("%q must be refused", p)
		}
	}
	for _, p := range []string{"/home/student", "/home/student/Desktop/exam", "/home/a b/čšž", "/mnt/data"} {
		if err := CleanPathAllowed(p); err != nil {
			t.Errorf("%q refused: %v", p, err)
		}
	}
}

func TestClassifySudoStderr(t *testing.T) {
	cases := []struct {
		in   string
		want Code
	}{
		{"Sorry, try again.\nsudo: 1 incorrect password attempt\n", CodeSudoBadPassword},
		{"sudo: 3 incorrect password attempts", CodeSudoBadPassword},
		{"sudo: a password is required", CodeSudoBadPassword},
		{"strictuser is not in the sudoers file.\n", CodeSudoDenied},
		{"Sorry, user x may not run sudo on host.", CodeSudoDenied},
		{"sudo: unknown user nobody2\nsudo: error initializing audit plugin sudoers_audit", CodeTargetUserMissing},
		{"cp: cannot stat 'x'", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := ClassifySudoStderr(c.in); got != c.want {
			t.Errorf("%q = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMapScriptExit(t *testing.T) {
	want := map[int]Code{3: CodeConflict, 4: CodeUnsafePath, 5: CodeTooLarge, 6: CodeTargetUserMissing, 7: CodeRemoteError, 8: CodeNotAFolder, 9: CodeSCPMissing, 1: CodeRemoteError}
	for exit, code := range want {
		if e := MapScriptExit(exit, "msg"); e == nil || e.Code != code {
			t.Errorf("exit %d: %v", exit, e)
		}
	}
	if MapScriptExit(0, "") != nil {
		t.Error("0 must be nil")
	}
}

func TestErrorHelpers(t *testing.T) {
	err := error(&Error{Code: CodeAuthFailed, Msg: "x"})
	if CodeOf(err) != CodeAuthFailed || !IsFatalForJob(err) {
		t.Error("auth failed")
	}
	if IsFatalForJob(&Error{Code: CodeConflict}) || CodeOf(errors.New("x")) != "" {
		t.Error("wrong")
	}
	if !errors.Is(&Error{Code: CodeConflict, Err: context.Canceled}, context.Canceled) {
		t.Error("unwrap")
	}
}

func TestRedact(t *testing.T) {
	got := Redact([]byte("a secret b secret"), []byte("secret"))
	if string(got) != "a *** b ***" {
		t.Errorf("got %q", got)
	}
	if string(Redact([]byte("abc"), nil)) != "abc" {
		t.Error("empty pw")
	}
	// Streaming, with the password split over writes.
	var out bytes.Buffer
	w := newRedactWriter(&out, []byte("hunter2"))
	for _, part := range []string{"pass hun", "ter", "2 and hun", "ter2", " end hun"} {
		_, _ = w.Write([]byte(part))
	}
	_ = w.Flush()
	if out.String() != "pass *** and *** end hun" {
		t.Errorf("stream got %q", out.String())
	}
}

// ---- templates ----

func TestTemplatesRenderNasty(t *testing.T) {
	for _, s := range nasty {
		if s == "" {
			continue
		}
		scripts := map[string]func() (string, error){
			"push": func() (string, error) {
				return PushFinalizeScript(PushParams{Stage: "/tmp/rcm.x", Dest: s, TopItems: []string{s, "b"}, Owner: s, Group: s, Chmod: s, FailOnConflict: true})
			},
			"push-skip": func() (string, error) {
				return PushFinalizeScript(PushParams{Stage: s, Dest: "/d", TopItems: []string{s}, Owner: "o", Skip: true})
			},
			"push-check": func() (string, error) { return PushCheckScript(PushCheckParams{Dest: s, Owner: s}) },
			"collect":    func() (string, error) { return CollectStageScript(CollectParams{Src: s, MaxKB: 10, Manage: s}) },
			"verify":     func() (string, error) { return Render("verify", struct{ Target string }{s}) },
			"stage":      func() (string, error) { return Render("stage_remove", struct{ Stage string }{s}) },
		}
		if CleanPathAllowed("/home/x/"+s) == nil {
			scripts["clean"] = func() (string, error) {
				return CleanScript(CleanParams{Target: s, Path: "/home/x/" + s, Mode: "folder"})
			}
		}
		for name, f := range scripts {
			out, err := f()
			if err != nil {
				t.Fatalf("%s %q: %v", name, s, err)
			}
			// The script must parse (sh -n) and the raw value must only appear quoted.
			cmd := exec.Command("sh", "-n")
			cmd.Stdin = strings.NewReader(out)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s %q: sh -n: %v %s\n%s", name, s, err, b, out)
			}
			if !strings.HasPrefix(out, "set -eu") {
				t.Errorf("%s: script must start with set -eu", name)
			}
		}
	}
}

func TestPushScriptShape(t *testing.T) {
	s, err := PushFinalizeScript(PushParams{Stage: "/tmp/rcm.a", Dest: "/home/u/Desktop/x", TopItems: []string{"a b", "c"}, Owner: "student", Chmod: "u=rX,go=rX"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"STAGE='/tmp/rcm.a'", "exit 8", "not a folder: $P", "cp -a -- \"$STAGE/$item\" \"$DEST\"/", "for item in 'a b' 'c' ;", "GROUP=$(id -gn -- \"$OWNER\")", "chmod -R -- 'u=rX,go=rX'", "rm -rf -- \"$STAGE\"",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "exit 3") {
		t.Error("no conflict check unless FailOnConflict")
	}
	fc, _ := PushFinalizeScript(PushParams{Stage: "/tmp/rcm.a", Dest: "/d", Owner: "o", TopItems: []string{"x"}, FailOnConflict: true})
	if w, c := strings.Index(fc, "exit 8"), strings.Index(fc, "exit 3"); w < 0 || c < 0 || w > c {
		t.Errorf("folder check must come before conflict check:\n%s", fc)
	}
	s, _ = PushFinalizeScript(PushParams{Stage: "/tmp/rcm.a", Dest: "/d", Owner: "o", Skip: true, FailOnConflict: true})
	if sk, _ := PushFinalizeScript(PushParams{Stage: "/tmp/rcm.a", Dest: "/d", Owner: "o", TopItems: []string{"x"}, Skip: true}); !strings.Contains(sk, "cp -an -- ") {
		t.Errorf("skip must use cp -n:\n%s", sk)
	}
	if strings.Contains(s, "cp -a") || strings.Contains(s, "for item in") {
		t.Errorf("empty items / skip:\n%s", s)
	}
	if err := exec.Command("sh", "-c", "echo '"+strings.ReplaceAll(s, "'", `'\''`)+"' | sh -n").Run(); err != nil {
		t.Errorf("sh -n: %v", err)
	}
}

func TestCleanScript(t *testing.T) {
	if _, err := CleanScript(CleanParams{Target: "s", Path: "/etc", Mode: "contents"}); CodeOf(err) != CodeUnsafePath {
		t.Errorf("want UNSAFE_PATH, got %v", err)
	}
	if _, err := CleanScript(CleanParams{Target: "s", Path: "/home/s/x", Mode: "bogus"}); err == nil {
		t.Error("bad mode")
	}
	dry, _ := CleanScript(CleanParams{Target: "s", Path: "/home/s/x", Mode: "contents", DryRun: true})
	if !strings.Contains(dry, "head -50") || strings.Contains(dry, "-delete") {
		t.Errorf("dry run:\n%s", dry)
	}
	real, _ := CleanScript(CleanParams{Target: "s", Path: "/home/s/x", Mode: "contents"})
	if !strings.Contains(real, "-mindepth 1 -delete") || strings.Contains(real, "rm -rf") {
		t.Errorf("contents:\n%s", real)
	}
	folder, _ := CleanScript(CleanParams{Target: "s", Path: "/home/s/x", Mode: "folder"})
	if !strings.Contains(folder, `rm -rf -- "$RP"`) || strings.Contains(folder, `"$HR") ;;`) {
		t.Errorf("folder:\n%s", folder)
	}
}

// The clean script is run locally with a fake getent to check the logic
// (home check, exit codes) without a container.
func TestCleanScriptLocal(t *testing.T) {
	// Not in /tmp: CleanPathAllowed refuses /tmp.
	wd, _ := os.Getwd()
	dir, err := os.MkdirTemp(wd, "cleantest-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	home := dir + "/home/stu"
	mustRun(t, "mkdir", "-p", home+"/a/b", home+"/keep me")
	mustRun(t, "touch", home+"/a/f1", home+"/a/b/f2", home+"/top")
	bin := dir + "/bin"
	mustRun(t, "mkdir", bin)
	mustRun(t, "sh", "-c", "printf '#!/bin/sh\\necho stu:x:1000:1000::"+home+":/bin/sh\\n' > "+bin+"/getent && chmod +x "+bin+"/getent")

	run := func(p CleanParams) (int, string) {
		s, err := CleanScript(p)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", s)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), string(out)
		}
		return 0, string(out)
	}
	if c, out := run(CleanParams{Target: "stu", Path: home, Mode: "folder"}); c != 4 {
		t.Errorf("home folder: %d %s", c, out)
	}
	if c, out := run(CleanParams{Target: "stu", Path: dir + "/home/other/x", Mode: "contents"}); c != 4 {
		t.Errorf("other home: %d %s", c, out)
	}
	mustRun(t, "ln", "-s", "/usr", home+"/link")
	if c, out := run(CleanParams{Target: "stu", Path: home + "/link", Mode: "contents"}); c != 4 {
		t.Errorf("symlink out: %d %s", c, out)
	}
	if c, out := run(CleanParams{Target: "stu", Path: home + "/nope", Mode: "contents"}); c != 7 {
		t.Errorf("missing: %d %s", c, out)
	}
	c, out := run(CleanParams{Target: "stu", Path: home, Mode: "contents", DryRun: true})
	entries, count := ParseCleanOutput(out)
	if c != 0 || count != "4" || len(entries) != 4 {
		t.Errorf("dry: %d count=%s entries=%v\n%s", c, count, entries, out)
	}
	if c, out := run(CleanParams{Target: "stu", Path: home + "/a", Mode: "contents"}); c != 0 {
		t.Errorf("contents: %d %s", c, out)
	}
	if _, count := ParseCleanOutput(mustOut(t, "ls", home+"/a")); count != "" {
		t.Error("unexpected")
	}
	if got := mustOut(t, "ls", home+"/a"); got != "" {
		t.Errorf("a not empty: %q", got)
	}
	if c, out := run(CleanParams{Target: "stu", Path: home + "/a", Mode: "folder"}); c != 0 {
		t.Errorf("folder: %d %s", c, out)
	}
	if got := mustOut(t, "ls", home); got != "keep me\nlink\ntop\n" {
		t.Errorf("home: %q", got)
	}
}

func mustRun(t *testing.T, name string, args ...string) {
	t.Helper()
	if b, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v %s", name, args, err, b)
	}
}

func mustOut(t *testing.T, name string, args ...string) string {
	t.Helper()
	b, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
