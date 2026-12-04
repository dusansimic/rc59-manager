package sshx

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// runCheck renders push_check for dest and runs it with the local sh.
func runCheck(t *testing.T, dest string) (int, string) {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	s, err := PushCheckScript(PushCheckParams{Dest: dest, Owner: u.Username})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", s)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatal(err)
	}
	return ee.ExitCode(), string(out)
}

func TestPushCheckWalk(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "blocker")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(folder, filepath.Join(dir, "to-folder")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "to-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		dest string
		exit int
		msg  string
	}{
		{"missing folders", filepath.Join(dir, "new", "deep"), 0, ""},
		{"existing folder", folder, 0, ""},
		{"symlink to folder", filepath.Join(dir, "to-folder", "x"), 0, ""},
		{"file is dest", file, 8, "not a folder: " + file},
		{"file in path", filepath.Join(file, "x", "y"), 8, "not a folder: " + file},
		{"symlink to file", filepath.Join(dir, "to-file", "x"), 8, "not a folder: " + filepath.Join(dir, "to-file")},
		{"dangling symlink", filepath.Join(dir, "dangling", "x"), 8, "not a folder: " + filepath.Join(dir, "dangling")},
	}
	for _, c := range cases {
		exit, out := runCheck(t, c.dest)
		if exit != c.exit || !strings.Contains(out, c.msg) {
			t.Errorf("%s: exit %d, output %q", c.name, exit, out)
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
		t.Errorf("blocking file changed: %q %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "new")); err == nil {
		t.Error("check must not create folders")
	}
}

func TestPushCheckMissingOwner(t *testing.T) {
	s, err := PushCheckScript(PushCheckParams{Dest: "/tmp/x", Owner: "no-such-user-rcm"})
	if err != nil {
		t.Fatal(err)
	}
	err = exec.Command("sh", "-c", s).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 6 {
		t.Errorf("want exit 6, got %v", err)
	}
}

func TestMapScriptExitNotAFolder(t *testing.T) {
	e := MapScriptExit(ExitNotAFolder, " not a folder: /x ")
	if e == nil || e.Code != CodeNotAFolder || e.Msg != "not a folder: /x" {
		t.Errorf("got %v", e)
	}
	if e := MapScriptExit(ExitNotAFolder, ""); e.Msg == "" {
		t.Error("empty default message")
	}
}
