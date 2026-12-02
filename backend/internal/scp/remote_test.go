package scp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/sshtest"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

const (
	testUser = "teacher"
	testPass = "pw"
)

// scpMode changes how the fake remote scp behaves.
type scpMode int

const (
	modeNormal      scpMode = iota
	modeMissing             // exit 127, "scp: command not found"
	modeRemoteError         // answers with an error line after the first ack
	modeExit3               // runs the protocol, then exits with 3
	modeBlock               // waits for a signal
)

// unquote reverses sshx.Quote for simple paths.
func unquote(s string) string {
	s = strings.TrimPrefix(s, "'")
	s = strings.TrimSuffix(s, "'")
	return strings.ReplaceAll(s, `'\''`, "'")
}

// scpHandler plays a remote scp: -t is a sink under the folder, -f a source
// of the path. It uses the package protocol code on both sides.
func scpHandler(mode scpMode) sshtest.Handler {
	return func(e *sshtest.Exec) int {
		switch mode {
		case modeMissing:
			_, _ = io.WriteString(e.Stderr, "sh: 1: scp: not found\n")
			return 127
		case modeRemoteError:
			if strings.Contains(e.Cmd, " -f ") {
				_, _ = io.ReadFull(e.Stdin, make([]byte, 1)) // the sink starts with an ack
			}
			_, _ = io.WriteString(e.Stdout, "\x01scp: remote says no\n")
			return 1
		case modeBlock:
			<-e.Signal
			return -1
		}
		code := 0
		switch {
		case strings.HasPrefix(e.Cmd, "scp -r -p -t -- "):
			dir := unquote(strings.TrimPrefix(e.Cmd, "scp -r -p -t -- "))
			root, err := os.OpenRoot(dir)
			if err != nil {
				_, _ = io.WriteString(e.Stderr, "scp: "+dir+": No such file or directory\n")
				return 1
			}
			defer root.Close()
			if err := runSink(e.Stdin, e.Stdout, root, nil); err != nil {
				_, _ = io.WriteString(e.Stderr, "scp: "+err.Error()+"\n")
				code = 1
			}
		case strings.HasPrefix(e.Cmd, "scp -r -p -f -- "):
			path := unquote(strings.TrimPrefix(e.Cmd, "scp -r -p -f -- "))
			if err := runSource(e.Stdin, e.Stdout, []string{path}, nil); err != nil {
				_, _ = io.WriteString(e.Stderr, "scp: "+err.Error()+"\n")
				code = 1
			}
		default:
			return 2
		}
		if mode == modeExit3 {
			return 3
		}
		return code
	}
}

func dialScp(t *testing.T, mode scpMode) *sshx.Client {
	t.Helper()
	srv := sshtest.Start(t, sshtest.Options{User: testUser, Password: testPass}, scpHandler(mode))
	c, err := sshx.Dial(context.Background(), sshx.Endpoint{Host: srv.Host, Port: srv.Port}, testUser, []byte(testPass),
		&sshx.MemHostKeys{}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func sameTree(t *testing.T, want, got string) {
	t.Helper()
	w, g := snapshot(t, want), snapshot(t, got)
	if len(w) != len(g) {
		t.Fatalf("entries: want %d got %d\n%v\n%v", len(w), len(g), w, g)
	}
	for k, v := range w {
		if k == "." {
			continue // the mtime of the folder itself is not copied
		}
		if g[k] != v {
			t.Errorf("%s:\n want %q\n got  %q", k, v, g[k])
		}
	}
}

func TestSendAndReceiveOverSSH(t *testing.T) {
	t.Parallel()
	c := dialScp(t, modeNormal)
	src := t.TempDir()
	makeTree(t, src)
	paths := []string{filepath.Join(src, "tree"), filepath.Join(src, "single.txt")}

	remote := t.TempDir()
	var last int64
	var mu sync.Mutex
	if err := Send(context.Background(), c, paths, remote, func(n int64) { mu.Lock(); last = n; mu.Unlock() }); err != nil {
		t.Fatalf("send: %v", err)
	}
	total, err := TotalSize(paths)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if last != total {
		t.Errorf("progress ended at %d, want %d", last, total)
	}
	mu.Unlock()
	sameTree(t, src, remote)

	// Download the folder again, to a folder that does not exist yet.
	back := filepath.Join(t.TempDir(), "new", "dir")
	if err := Receive(context.Background(), c, filepath.Join(remote, "tree"), back, nil); err != nil {
		t.Fatalf("receive: %v", err)
	}
	got := snapshot(t, filepath.Join(back, "tree"))
	want := snapshot(t, filepath.Join(src, "tree"))
	for k, v := range want {
		if k != "." && got[k] != v {
			t.Errorf("%s:\n want %q\n got  %q", k, v, got[k])
		}
	}
	// And one file.
	if err := ReceiveOptions(context.Background(), c, filepath.Join(remote, "single.txt"), back, &Options{}); err != nil {
		t.Fatalf("receive file: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(back, "single.txt")); err != nil || string(b) != "one" {
		t.Errorf("file: %q %v", b, err)
	}
}

func TestSendSkippedCallback(t *testing.T) {
	t.Parallel()
	c := dialScp(t, modeNormal)
	base := t.TempDir()
	src := filepath.Join(base, "d")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nothing", filepath.Join(src, "broken")); err != nil {
		t.Fatal(err)
	}
	var skipped []string
	remote := t.TempDir()
	err := SendOptions(context.Background(), c, []string{src}, remote, &Options{
		Skipped: func(p, why string) { skipped = append(skipped, filepath.Base(p)+": "+why) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || !strings.HasPrefix(skipped[0], "broken: ") {
		t.Errorf("skipped = %v", skipped)
	}
	if b, err := os.ReadFile(filepath.Join(remote, "d", "ok.txt")); err != nil || string(b) != "ok" {
		t.Errorf("ok.txt: %q %v", b, err)
	}
}

func TestSendErrors(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	file := filepath.Join(src, "a.txt")
	if err := os.WriteFile(file, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	t.Run("remote folder is missing", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeNormal)
		err := Send(ctx, c, []string{file}, filepath.Join(t.TempDir(), "nope"), nil)
		if sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "No such file") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("scp missing", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeMissing)
		if err := Send(ctx, c, []string{file}, "/x", nil); sshx.CodeOf(err) != sshx.CodeSCPMissing {
			t.Errorf("send: %v", err)
		}
		if err := Receive(ctx, c, "/x", t.TempDir(), nil); sshx.CodeOf(err) != sshx.CodeSCPMissing {
			t.Errorf("receive: %v", err)
		}
	})
	t.Run("remote error message", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeRemoteError)
		err := Send(ctx, c, []string{file}, "/x", nil)
		var se *sshx.Error
		var re *RemoteError
		if !errors.As(err, &se) || se.Code != sshx.CodeRemoteError || se.Msg != "scp: remote says no" || !errors.As(err, &re) {
			t.Errorf("send: %#v", err)
		}
		if err := Receive(ctx, c, "/x", t.TempDir(), nil); sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "remote says no") {
			t.Errorf("receive: %v", err)
		}
	})
	t.Run("exit code without protocol error", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeExit3)
		err := Send(ctx, c, []string{file}, t.TempDir(), nil)
		if sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "code 3") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("local source is missing", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeNormal)
		err := Send(ctx, c, []string{filepath.Join(src, "missing")}, t.TempDir(), nil)
		if sshx.CodeOf(err) != sshx.CodeRemoteError || !strings.Contains(err.Error(), "missing") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("context already done", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeNormal)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if err := Send(cctx, c, []string{file}, t.TempDir(), nil); sshx.CodeOf(err) != sshx.CodeCancelled {
			t.Errorf("cancelled: %v", err)
		}
		dctx, cancel2 := context.WithTimeout(ctx, 0)
		defer cancel2()
		<-dctx.Done()
		if err := Receive(dctx, c, "/x", t.TempDir(), nil); sshx.CodeOf(err) != sshx.CodeTimeout {
			t.Errorf("timeout: %v", err)
		}
	})
	t.Run("cancel while waiting", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeBlock)
		cctx, cancel := context.WithCancel(ctx)
		go cancel()
		if err := Send(cctx, c, []string{file}, "/x", nil); sshx.CodeOf(err) != sshx.CodeCancelled {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("timeout while waiting", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeBlock)
		cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := Receive(cctx, c, "/x", t.TempDir(), nil); sshx.CodeOf(err) != sshx.CodeTimeout {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("closed connection", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeNormal)
		_ = c.Close()
		if err := Send(ctx, c, []string{file}, "/x", nil); sshx.CodeOf(err) != sshx.CodeUnreachable {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("local folder cannot be made", func(t *testing.T) {
		t.Parallel()
		c := dialScp(t, modeNormal)
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Receive(ctx, c, "/x", filepath.Join(blocker, "sub"), nil); err == nil || !strings.Contains(err.Error(), "create local folder") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestReceiveMissingRemotePath(t *testing.T) {
	t.Parallel()
	c := dialScp(t, modeNormal)
	err := Receive(context.Background(), c, filepath.Join(t.TempDir(), "gone"), t.TempDir(), nil)
	if sshx.CodeOf(err) != sshx.CodeRemoteError {
		t.Errorf("err = %v", err)
	}
}

func TestCtxErr(t *testing.T) {
	t.Parallel()
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if sshx.CodeOf(ctxErr(c)) != sshx.CodeCancelled {
		t.Error("cancel")
	}
	d, cancel2 := context.WithTimeout(context.Background(), 0)
	defer cancel2()
	<-d.Done()
	if sshx.CodeOf(ctxErr(d)) != sshx.CodeTimeout {
		t.Error("timeout")
	}
}

func TestRemoteErrorMessage(t *testing.T) {
	t.Parallel()
	if got := (&RemoteError{Msg: "boom"}).Error(); got != "scp: remote error: boom" {
		t.Errorf("got %q", got)
	}
}

func TestReadLineAndAck(t *testing.T) {
	t.Parallel()
	br := func(s string) *bufio.Reader { return bufio.NewReaderSize(strings.NewReader(s), 16) }

	if l, err := readLine(br("hello\nrest")); err != nil || l != "hello" {
		t.Errorf("line: %q %v", l, err)
	}
	if _, err := readLine(br("no newline")); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("unterminated: %v", err)
	}
	if _, err := readLine(br("")); !errors.Is(err, io.EOF) {
		t.Errorf("empty: %v", err)
	}
	if _, err := readLine(br(strings.Repeat("x", 100) + "\n")); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("long: %v", err)
	}

	if err := readAck(br("\x00")); err != nil {
		t.Errorf("ack ok: %v", err)
	}
	if err := readAck(br("")); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("ack eof: %v", err)
	}
	var re *RemoteError
	if err := readAck(br("\x01warn\n")); !errors.As(err, &re) || re.Fatal || re.Msg != "warn" {
		t.Errorf("ack warning: %v", err)
	}
	if err := readAck(br("\x02fatal\n")); !errors.As(err, &re) || !re.Fatal || re.Msg != "fatal" {
		t.Errorf("ack fatal: %v", err)
	}
}

// errAfter fails every write after n bytes.
type errAfter struct{ n int }

func (e *errAfter) Write(p []byte) (int, error) {
	if e.n <= 0 {
		return 0, errors.New("broken pipe")
	}
	e.n -= len(p)
	return len(p), nil
}

func TestSinkProtocolErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{"unknown byte", "Zfoo\n", "unexpected message byte"},
		{"bad time", "Tx y z w\n", "bad time"},
		{"time without newline", "T1 0 1 0", ""},
		{"bad C header", "C0644 x name\n", ""},
		{"short file data", "C0644 10 a\nabc", ""},
		{"bad end byte", "C0644 1 a\nxY", "bad end of file data"},
		{"D without newline", "D0755 0 a", ""},
		{"E without newline", "E", ""},
		{"long line", "C" + strings.Repeat("0", 70000), "too long"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := sinkRun(t, t.TempDir(), tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("ack write fails", func(t *testing.T) {
		t.Parallel()
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := runSink(strings.NewReader(""), &errAfter{}, root, nil); err == nil {
			t.Error("want error")
		}
		if err := runSink(strings.NewReader("T1 0 1 0\n"), &errAfter{n: 1}, root, nil); err == nil {
			t.Error("want error on second ack")
		}
	})
}

func TestSinkWritesTimesAndModes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	in := "T1600000000 0 1600000000 0\nD0750 0 sub\n" +
		"T1500000000 0 1500000000 0\nC0600 3 f.txt\nabc\x00" +
		"E\n"
	if err := sinkRun(t, dir, in); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "sub"))
	if err != nil || fi.Mode().Perm() != 0o750 || fi.ModTime().Unix() != 1600000000 {
		t.Errorf("folder: %v %v", fi, err)
	}
	fi, err = os.Stat(filepath.Join(dir, "sub", "f.txt"))
	if err != nil || fi.Mode().Perm() != 0o600 || fi.ModTime().Unix() != 1500000000 || fi.Size() != 3 {
		t.Errorf("file: %v %v", fi, err)
	}
	// A second run overwrites the file and reuses the folder, also when it is read only.
	if err := os.Chmod(filepath.Join(dir, "sub"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := sinkRun(t, dir, "D0755 0 sub\nC0644 2 f.txt\nzz\x00E\n"); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "sub", "f.txt")); string(b) != "zz" {
		t.Errorf("content = %q", b)
	}
	// A file where a folder is expected.
	if err := os.WriteFile(filepath.Join(dir, "plain"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sinkRun(t, dir, "D0755 0 plain\n"); err == nil || !strings.Contains(err.Error(), "create folder") {
		t.Errorf("folder over file: %v", err)
	}
	// A folder where a file is expected.
	if err := sinkRun(t, dir, "C0644 1 sub\nx\x00"); err == nil || !strings.Contains(err.Error(), "create file") {
		t.Errorf("file over folder: %v", err)
	}
}

func TestSourceProtocolErrors(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	file := filepath.Join(src, "a")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(src, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Acks: first one ok, then the sink fails at step n.
	for _, tc := range []struct {
		name  string
		paths []string
		acks  string
	}{
		{"first ack missing", []string{file}, ""},
		{"fail at time message", []string{file}, "\x00\x01no\n"},
		{"fail at header", []string{file}, "\x00\x00\x01no\n"},
		{"fail after data", []string{file}, "\x00\x00\x00\x01no\n"},
		{"dir time message", []string{filepath.Join(src, "d")}, "\x00\x01no\n"},
		{"dir header", []string{filepath.Join(src, "d")}, "\x00\x00\x01no\n"},
		{"dir end", []string{filepath.Join(src, "d")}, "\x00\x00\x00\x01no\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := runSource(strings.NewReader(tc.acks), io.Discard, tc.paths, nil); err == nil {
				t.Error("want error")
			}
		})
	}
	t.Run("write fails", func(t *testing.T) {
		t.Parallel()
		if err := runSource(strings.NewReader("\x00\x00\x00\x00"), &errAfter{n: 5}, []string{file}, nil); err == nil {
			t.Error("want error")
		}
	})
	t.Run("all acks ok", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := runSource(strings.NewReader("\x00\x00\x00\x00\x00\x00\x00"), &out, []string{file}, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "C0644 5 a\nhello\x00") || !strings.HasPrefix(out.String(), "T") {
			t.Errorf("output = %q", out.String())
		}
	})
	t.Run("missing source", func(t *testing.T) {
		t.Parallel()
		if err := runSource(strings.NewReader("\x00"), io.Discard, []string{filepath.Join(src, "gone")}, nil); err == nil {
			t.Error("want error")
		}
	})
}

func TestWalkSkips(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "d")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new\nline"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	var skipped []string
	v := &recVisitor{skipped: &skipped}
	if err := walkTop(root, v); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(skipped, "|")
	if !strings.Contains(joined, "name has a newline") || !strings.Contains(joined, "not a regular file or folder") {
		t.Errorf("skipped = %q", joined)
	}
	if strings.Join(v.files, ",") != "ok" {
		t.Errorf("files = %v", v.files)
	}
	// The size counts only what is sent.
	n, err := TotalSize([]string{root, filepath.Join(root, "ok")})
	if err != nil || n != 10 {
		t.Errorf("TotalSize = %d %v", n, err)
	}
	if _, err := TotalSize([]string{filepath.Join(dir, "nope")}); err == nil {
		t.Error("missing path: want error")
	}
	if n, err := TotalSize(nil); n != 0 || err != nil {
		t.Errorf("empty: %d %v", n, err)
	}
	// A top-level symlink is followed.
	link := filepath.Join(dir, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if n, err := TotalSize([]string{link}); err != nil || n != 5 {
		t.Errorf("top symlink: %d %v", n, err)
	}
	// An unreadable file is skipped by the source, not fatal.
	if os.Geteuid() != 0 {
		secret := filepath.Join(root, "secret")
		if err := os.WriteFile(secret, []byte("s"), 0o000); err != nil {
			t.Fatal(err)
		}
		var got []string
		err := runSource(strings.NewReader(strings.Repeat("\x00", 20)), io.Discard, []string{secret},
			&Options{Skipped: func(p, why string) { got = append(got, why) }})
		if err != nil || len(got) != 1 || !strings.HasPrefix(got[0], "cannot open") {
			t.Errorf("unreadable: %v %v", err, got)
		}
	}
}

type recVisitor struct {
	skipped *[]string
	files   []string
}

func (r *recVisitor) dir(string, string, os.FileInfo) error { return nil }
func (r *recVisitor) endDir() error                         { return nil }
func (r *recVisitor) file(_, name string, _ os.FileInfo) error {
	r.files = append(r.files, name)
	return nil
}
func (r *recVisitor) skip(_, why string) { *r.skipped = append(*r.skipped, why) }

func TestWithin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		root, p string
		want    bool
	}{
		{"/a", "/a", true},
		{"/a", "/a/b", true},
		{"/a", "/ab", false},
		{"/a/b", "/a", false},
		{"/a", "/a/..b", true},
		{"/a", "/b", false},
	}
	for _, tc := range tests {
		if got := within(tc.root, tc.p); got != tc.want {
			t.Errorf("within(%q, %q) = %v", tc.root, tc.p, got)
		}
	}
}

func TestOptionsNilSafe(t *testing.T) {
	t.Parallel()
	var o *Options
	o.progress(1)
	o.skipped("p", "why")
	(&Options{}).progress(1)
	(&Options{}).skipped("p", "why")
}
