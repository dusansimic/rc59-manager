package scp

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestValidName(t *testing.T) {
	for _, n := range []string{"", ".", "..", "a/b", "../x", "/etc", "a\x00b"} {
		if ValidName(n) == nil {
			t.Errorf("%q must be rejected", n)
		}
	}
	for _, n := range []string{"a", "a b", "čšž.txt", "..hidden", "x.", "-rf", "a\\b"} {
		if err := ValidName(n); err != nil {
			t.Errorf("%q rejected: %v", n, err)
		}
	}
}

func TestParseCD(t *testing.T) {
	m, err := parseCD("0644 12 hello world.txt")
	if err != nil || m.mode != 0o644 || m.size != 12 || m.name != "hello world.txt" {
		t.Fatalf("got %+v %v", m, err)
	}
	m, err = parseCD("4755 0 d") // setuid bits are dropped
	if err != nil || m.mode != 0o755 {
		t.Fatalf("got %+v %v", m, err)
	}
	for _, bad := range []string{
		"0644 12 ../x", "0644 12 a/b", "0644 12 ..", "0644 12 ", "0644 12", "0644", "xyz 1 a", "0644 -1 a", "0644 x a", "",
	} {
		if _, err := parseCD(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}

func TestParseT(t *testing.T) {
	ts, err := parseT("1700000000 0 1700000001 0")
	if err != nil || ts.Unix() != 1700000000 {
		t.Fatalf("got %v %v", ts, err)
	}
	for _, bad := range []string{"", "1 0", "a 0 b 0", "-1 0 1 0"} {
		if _, err := parseT(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}

// ---- sink with hostile input ----

func sinkRun(t *testing.T, dir, input string) error {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	return runSink(strings.NewReader(input), io.Discard, root, nil)
}

func TestSinkRejectsTraversal(t *testing.T) {
	for _, in := range []string{
		"C0644 1 ../evil\nx\x00",
		"C0644 1 a/b\nx\x00",
		"D0755 0 ..\n",
		"D0755 0 \n",
		"D0755 0 a/../..\n",
	} {
		base := t.TempDir()
		dir := filepath.Join(base, "in")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := sinkRun(t, dir, in); err == nil {
			t.Errorf("%q: want error", in)
		}
		ents, _ := os.ReadDir(base)
		if len(ents) != 1 {
			t.Errorf("%q: something was written outside: %v", in, ents)
		}
		if e, _ := os.ReadDir(dir); len(e) != 0 {
			t.Errorf("%q: something was written inside: %v", in, e)
		}
	}
}

func TestSinkRemoteError(t *testing.T) {
	err := sinkRun(t, t.TempDir(), "\x01scp: /x: No such file or directory\n")
	var re *RemoteError
	if !errors.As(err, &re) || !strings.Contains(re.Msg, "No such file") {
		t.Fatalf("got %v", err)
	}
}

func TestSinkUnbalancedE(t *testing.T) {
	if err := sinkRun(t, t.TempDir(), "E\n"); err == nil {
		t.Fatal("want error")
	}
	if err := sinkRun(t, t.TempDir(), "D0755 0 a\n"); err == nil {
		t.Fatal("want error for open folder at EOF")
	}
}

func TestSinkSymlinkInTargetNotFollowed(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "in")
	outside := filepath.Join(base, "out")
	_ = os.Mkdir(dir, 0o755)
	_ = os.Mkdir(outside, 0o755)
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	err := sinkRun(t, dir, "D0755 0 link\nC0644 1 f\nx\x00E\n")
	if err == nil {
		t.Fatal("want error: link points outside")
	}
	if e, _ := os.ReadDir(outside); len(e) != 0 {
		t.Fatalf("written through the symlink: %v", e)
	}
}

// ---- round trip through io.Pipe ----

type listing map[string]string // rel path -> "d mode" | "f mode hash"

func snapshot(t *testing.T, root string) listing {
	t.Helper()
	out := listing{}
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
			out[rel] = "d " + fi.Mode().Perm().String() + " " + fi.ModTime().UTC().Format(time.RFC3339)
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

func makeTree(t *testing.T, root string) {
	t.Helper()
	w := func(rel string, data []byte, mode os.FileMode) {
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
		old := time.Unix(1_600_000_000, 0)
		_ = os.Chtimes(p, old, old)
	}
	w("tree/empty.txt", nil, 0o644)
	w("tree/with space/čšž ünï.txt", []byte("hello"), 0o640)
	w("tree/sub/deep/run.sh", []byte("#!/bin/sh\n"), 0o750)
	w("tree/big.bin", bytes.Repeat([]byte("0123456789abcdef"), 100_000), 0o600)
	if err := os.MkdirAll(filepath.Join(root, "tree", "empty dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "tree", "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	w("single.txt", []byte("one"), 0o600)
}

func pipeRoundTrip(t *testing.T, paths []string, dst string, opts *Options) error {
	t.Helper()
	// sink -> source
	sr, sw := io.Pipe() // sink writes acks, source reads
	// source -> sink
	dr, dw := io.Pipe()
	root, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var wg sync.WaitGroup
	var sinkErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		sinkErr = runSink(dr, sw, root, opts)
		_ = sw.Close()
		_ = dr.Close()
	}()
	srcErr := runSource(sr, dw, paths, opts)
	_ = dw.Close()
	wg.Wait()
	return errors.Join(srcErr, sinkErr)
}

func TestRoundTrip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	makeTree(t, src)
	var last int64
	var calls int
	err := pipeRoundTrip(t, []string{filepath.Join(src, "tree"), filepath.Join(src, "single.txt")}, dst, &Options{
		Progress: func(n int64) { last = n; calls++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	want := snapshot(t, src)
	got := snapshot(t, dst)
	// dst holds tree/ and single.txt at top level, same as src.
	delete(want, ".")
	delete(got, ".")
	if len(want) != len(got) {
		t.Fatalf("entries: want %d got %d\n%v\n%v", len(want), len(got), want, got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s:\n want %q\n got  %q", k, v, got[k])
		}
	}
	total, err := TotalSize([]string{filepath.Join(src, "tree"), filepath.Join(src, "single.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if last != total || calls < 2 {
		t.Errorf("progress last=%d total=%d calls=%d", last, total, calls)
	}
}

func TestSymlinks(t *testing.T) {
	base := t.TempDir()
	src, dst := filepath.Join(base, "src"), t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "d", "inner"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "d", "real.txt"), []byte("real"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "secret.txt"), []byte("secret"), 0o644)
	_ = os.Symlink("real.txt", filepath.Join(src, "d", "inside.txt"))
	_ = os.Symlink("../../../secret.txt", filepath.Join(src, "d", "outside.txt"))
	_ = os.Symlink(base, filepath.Join(src, "d", "outdir"))
	_ = os.Symlink("..", filepath.Join(src, "d", "inner", "loop")) // inside root, a loop
	_ = os.Symlink("nothing", filepath.Join(src, "d", "broken"))

	var mu sync.Mutex
	var skipped []string
	err := pipeRoundTrip(t, []string{filepath.Join(src, "d")}, dst, &Options{
		Skipped: func(p, why string) { mu.Lock(); skipped = append(skipped, filepath.Base(p)); mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, "d", "inside.txt"))
	if err != nil || string(b) != "real" {
		t.Fatalf("inside symlink content: %q %v", b, err)
	}
	fi, err := os.Lstat(filepath.Join(dst, "d", "inside.txt"))
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("inside should be a regular file: %v %v", fi, err)
	}
	for _, n := range []string{"outside.txt", "outdir", "broken"} {
		if _, err := os.Lstat(filepath.Join(dst, "d", n)); err == nil {
			t.Errorf("%s must not be copied", n)
		}
	}
	joined := strings.Join(skipped, ",")
	for _, n := range []string{"outside.txt", "outdir", "broken"} {
		if !strings.Contains(joined, n) {
			t.Errorf("%s not reported as skipped: %v", n, skipped)
		}
	}
}

func TestSourceAckError(t *testing.T) {
	// A sink that answers with a fatal error after the first header.
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "a"), []byte("x"), 0o644)
	var out bytes.Buffer
	in := io.MultiReader(strings.NewReader("\x00"), strings.NewReader("\x02scp: no space left\n"))
	err := runSource(in, &out, []string{filepath.Join(src, "a")}, nil)
	var re *RemoteError
	if !errors.As(err, &re) || !re.Fatal {
		t.Fatalf("got %v", err)
	}
}
