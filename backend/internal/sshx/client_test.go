package sshx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testUser = "teacher"
	testPass = "s3cret-pw"
)

const dialTimeout = 5 * time.Second

func dialFake(t *testing.T, s *fakeServer, hk HostKeyStore, opts ...Option) *Client {
	t.Helper()
	c, err := Dial(context.Background(), s.Endpoint, testUser, []byte(testPass), hk, dialTimeout, opts...)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// sudoHandler simulates sudo: it reads the password line from stdin and
// checks it.
func sudoHandler(onRun func(*execReq)) execHandler {
	return func(r *execReq) int {
		if !strings.HasPrefix(r.Cmd, "sudo -k -S") {
			return plainHandler(r)
		}
		line, _ := bufio.NewReader(r.Stdin).ReadString('\n')
		if strings.TrimSpace(line) != testPass {
			_, _ = io.WriteString(r.Stderr, "Sorry, try again.\n")
			return 1
		}
		if onRun != nil {
			onRun(r)
		}
		switch {
		case strings.Contains(r.Cmd, "echo-password"):
			_, _ = io.WriteString(r.Stdout, "password is "+testPass+" ok\n")
			_, _ = io.WriteString(r.Stderr, "warn "+testPass+"\n")
			return 0
		case strings.Contains(r.Cmd, "-u 'ghost'"):
			_, _ = io.WriteString(r.Stderr, "sudo: unknown user: ghost\n")
			return 1
		case strings.Contains(r.Cmd, "not-allowed"):
			_, _ = io.WriteString(r.Stderr, "teacher is not in the sudoers file.\n")
			return 1
		case strings.Contains(r.Cmd, "exit-three"):
			_, _ = io.WriteString(r.Stderr, "dest exists")
			return 3
		}
		_, _ = io.WriteString(r.Stdout, "done\n")
		return 0
	}
}

func plainHandler(r *execReq) int {
	switch {
	case strings.HasPrefix(r.Cmd, "getent passwd -- 'alice'"):
		_, _ = io.WriteString(r.Stdout, "alice:x:1001:1001:Alice:/home/alice:/bin/bash\n")
		return 0
	case strings.HasPrefix(r.Cmd, "getent passwd -- 'nobody-here'"):
		return 2
	case strings.HasPrefix(r.Cmd, "getent passwd -- 'weird'"):
		_, _ = io.WriteString(r.Stdout, "weird:x:1:1\n")
		return 0
	case strings.HasPrefix(r.Cmd, "getent passwd -- 'relhome'"):
		_, _ = io.WriteString(r.Stdout, "relhome:x:1:1::home/relhome:/bin/sh\n")
		return 0
	case strings.HasPrefix(r.Cmd, "getent passwd"):
		_, _ = io.WriteString(r.Stderr, "getent broke")
		return 1
	case strings.Contains(r.Cmd, "echo hello"):
		_, _ = io.WriteString(r.Stdout, "hello\n")
		_, _ = io.WriteString(r.Stderr, "to-stderr\n")
		return 0
	case strings.Contains(r.Cmd, "exit-three"):
		_, _ = io.WriteString(r.Stderr, "already there\n")
		return 3
	case strings.Contains(r.Cmd, "mktemp"):
		_, _ = io.WriteString(r.Stdout, "/tmp/rcm.AbCd1234\n")
		return 0
	case strings.Contains(r.Cmd, "bad-stage"):
		_, _ = io.WriteString(r.Stdout, "/etc/evil\n")
		return 0
	case strings.HasPrefix(r.Cmd, "cat"):
		_, _ = io.Copy(r.Stdout, r.Stdin)
		return 0
	case strings.Contains(r.Cmd, "block"):
		<-r.Signal
		return -1
	case strings.Contains(r.Cmd, "no-status"):
		return -1
	case strings.Contains(r.Cmd, "exit-seven"):
		return 7
	}
	return 0
}

func TestDialAndHostKeyTOFU(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	hk := &MemHostKeys{}
	var events []string
	c := dialFake(t, srv, hk, WithOnNewHostKey(func(ep, fp string) { events = append(events, ep+" "+fp) }))
	if c.User != testUser || c.Endpoint != srv.Endpoint || c.Raw() == nil {
		t.Errorf("client fields wrong: %+v", c)
	}
	if len(events) != 1 || !strings.HasPrefix(events[0], srv.Endpoint.String()+" SHA256:") {
		t.Errorf("events = %v", events)
	}
	if k := hk.Keys[srv.Endpoint.String()]; k.Type != "ssh-ed25519" {
		t.Errorf("stored key = %+v", k)
	}
	// Second login with the same key: no new-key event.
	c2 := dialFake(t, srv, hk, WithOnNewHostKey(func(string, string) { t.Error("key is known already") }))
	if err := c2.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}

func TestDialKeyboardInteractive(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass, kbdOnly: true}, plainHandler)
	c := dialFake(t, srv, &MemHostKeys{})
	if code, err := c.Run(context.Background(), "true", nil, nil, nil); err != nil || code != 0 {
		t.Errorf("run: %d %v", code, err)
	}
}

func TestDialFailures(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	ctx := context.Background()

	t.Run("wrong password", func(t *testing.T) {
		t.Parallel()
		_, err := Dial(ctx, srv.Endpoint, testUser, []byte("wrong"), &MemHostKeys{}, dialTimeout)
		if CodeOf(err) != CodeAuthFailed || !IsFatalForJob(err) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("wrong user", func(t *testing.T) {
		t.Parallel()
		_, err := Dial(ctx, srv.Endpoint, "other", []byte(testPass), &MemHostKeys{}, dialTimeout)
		if CodeOf(err) != CodeAuthFailed {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("host key changed", func(t *testing.T) {
		t.Parallel()
		other := newHostKey(t).PublicKey()
		hk := &MemHostKeys{}
		_ = hk.Save(ctx, srv.Endpoint.String(), StoredKey{
			Type: other.Type(), KeyB64: "AAAA", Fingerprint: "SHA256:old",
		})
		_, err := Dial(ctx, srv.Endpoint, testUser, []byte(testPass), hk, dialTimeout)
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeHostKeyChanged || e.OldFingerprint != "SHA256:old" || !strings.HasPrefix(e.NewFingerprint, "SHA256:") {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		t.Parallel()
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		_, err = Dial(ctx, Endpoint{"127.0.0.1", port}, testUser, nil, &MemHostKeys{}, dialTimeout)
		if CodeOf(err) != CodeUnreachable {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("context already cancelled", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := Dial(cctx, srv.Endpoint, testUser, []byte(testPass), &MemHostKeys{}, dialTimeout)
		if CodeOf(err) != CodeCancelled {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("host key store broken", func(t *testing.T) {
		t.Parallel()
		_, err := Dial(ctx, srv.Endpoint, testUser, []byte(testPass), &fakeStore{saveErr: io.ErrClosedPipe}, dialTimeout)
		if err == nil {
			t.Error("want error")
		}
	})
	t.Run("server that does not speak ssh", func(t *testing.T) {
		t.Parallel()
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			c, err := ln.Accept()
			if err == nil {
				_, _ = io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
				_ = c.Close()
			}
		}()
		_, err = Dial(ctx, Endpoint{"127.0.0.1", ln.Addr().(*net.TCPAddr).Port}, testUser, nil, &MemHostKeys{}, dialTimeout)
		if CodeOf(err) != CodeUnreachable {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("cancel during handshake", func(t *testing.T) {
		t.Parallel()
		// The server accepts the TCP connection and never answers.
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		accepted := make(chan net.Conn, 1)
		go func() {
			c, err := ln.Accept()
			if err == nil {
				accepted <- c
			}
		}()
		cctx, cancel := context.WithCancel(ctx)
		go func() {
			c := <-accepted
			defer c.Close()
			cancel()
			_, _ = io.Copy(io.Discard, c) // ends when the client closes
		}()
		_, err = Dial(cctx, Endpoint{"127.0.0.1", ln.Addr().(*net.TCPAddr).Port}, testUser, nil, &MemHostKeys{}, time.Minute)
		if CodeOf(err) != CodeCancelled {
			t.Errorf("err = %v", err)
		}
	})
}

func TestRun(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	c := dialFake(t, srv, &MemHostKeys{})
	ctx := context.Background()

	t.Run("output and exit 0", func(t *testing.T) {
		t.Parallel()
		var out, errb bytes.Buffer
		code, err := c.Run(ctx, "echo hello", nil, &out, &errb)
		if err != nil || code != 0 || out.String() != "hello\n" || errb.String() != "to-stderr\n" {
			t.Errorf("code %d err %v out %q err %q", code, err, out.String(), errb.String())
		}
	})
	t.Run("non-zero exit is no error", func(t *testing.T) {
		t.Parallel()
		code, err := c.Run(ctx, "exit-seven", nil, io.Discard, io.Discard)
		if err != nil || code != 7 {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("stdin", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		code, err := c.Run(ctx, "cat", strings.NewReader("some input"), &out, io.Discard)
		if err != nil || code != 0 || out.String() != "some input" {
			t.Errorf("code %d err %v out %q", code, err, out.String())
		}
	})
	t.Run("no exit status", func(t *testing.T) {
		t.Parallel()
		code, err := c.Run(ctx, "no-status", nil, io.Discard, io.Discard)
		if code != -1 || CodeOf(err) != CodeRemoteError {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("already cancelled", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		code, err := c.Run(cctx, "echo hello", nil, nil, nil)
		if code != -1 || CodeOf(err) != CodeCancelled {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("cancel while running", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			time.Sleep(20 * time.Millisecond) // the handler waits for the signal either way
			cancel()
		}()
		code, err := c.Run(cctx, "block-cancel", nil, io.Discard, io.Discard)
		if code != -1 || CodeOf(err) != CodeCancelled {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("timeout while running", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		code, err := c.Run(cctx, "block-timeout", nil, io.Discard, io.Discard)
		if code != -1 || CodeOf(err) != CodeTimeout {
			t.Errorf("code %d err %v", code, err)
		}
	})
}

func TestRunOnClosedClient(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	c, err := Dial(context.Background(), srv.Endpoint, testUser, []byte(testPass), &MemHostKeys{}, dialTimeout)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if code, err := c.Run(context.Background(), "true", nil, nil, nil); code != -1 || CodeOf(err) != CodeUnreachable {
		t.Errorf("Run: code %d err %v", code, err)
	}
	if _, err := c.Start("true"); CodeOf(err) != CodeUnreachable {
		t.Errorf("Start: %v", err)
	}
	if _, err := c.RunScript(context.Background(), "true"); CodeOf(err) != CodeUnreachable {
		t.Errorf("RunScript: %v", err)
	}
	if _, err := ResolveHome(context.Background(), c, "alice"); CodeOf(err) != CodeUnreachable {
		t.Errorf("ResolveHome: %v", err)
	}
}

func TestStartProc(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	c := dialFake(t, srv, &MemHostKeys{})

	t.Run("pipes and wait", func(t *testing.T) {
		t.Parallel()
		p, err := c.Start("cat")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(p.Stdin, "ping"); err != nil {
			t.Fatal(err)
		}
		_ = p.Stdin.Close()
		got, err := io.ReadAll(p.Stdout)
		if err != nil || string(got) != "ping" {
			t.Errorf("stdout %q err %v", got, err)
		}
		if code, err := p.Wait(); code != 0 || err != nil {
			t.Errorf("wait: %d %v", code, err)
		}
		if err := p.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	t.Run("exit code", func(t *testing.T) {
		t.Parallel()
		p, err := c.Start("exit-seven")
		if err != nil {
			t.Fatal(err)
		}
		_ = p.Stdin.Close()
		_, _ = io.Copy(io.Discard, p.Stdout)
		_, _ = io.Copy(io.Discard, p.Stderr)
		if code, err := p.Wait(); code != 7 || err != nil {
			t.Errorf("wait: %d %v", code, err)
		}
	})
	t.Run("abort", func(t *testing.T) {
		t.Parallel()
		p, err := c.Start("block-abort")
		if err != nil {
			t.Fatal(err)
		}
		p.Abort()
		code, err := p.Wait()
		if code != -1 || err == nil {
			t.Errorf("wait after abort: %d %v", code, err)
		}
	})
}

func TestWaitResult(t *testing.T) {
	t.Parallel()
	if code, err := waitResult(nil); code != 0 || err != nil {
		t.Errorf("nil: %d %v", code, err)
	}
	if code, err := waitResult(io.ErrUnexpectedEOF); code != -1 || CodeOf(err) != CodeUnreachable {
		t.Errorf("other: %d %v", code, err)
	}
}

func TestSudo(t *testing.T) {
	t.Parallel()
	var cmds []string
	var mu sync.Mutex
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, sudoHandler(func(r *execReq) {
		mu.Lock()
		cmds = append(cmds, r.Cmd)
		mu.Unlock()
	}))
	c := dialFake(t, srv, &MemHostKeys{})
	ctx := context.Background()
	pw := []byte(testPass)

	t.Run("output is redacted", func(t *testing.T) {
		var out, errb bytes.Buffer
		code, err := c.Sudo(ctx, "echo-password", pw, &out, &errb)
		if err != nil || code != 0 {
			t.Fatalf("code %d err %v", code, err)
		}
		if strings.Contains(out.String(), testPass) || !strings.Contains(out.String(), "password is *** ok") {
			t.Errorf("stdout not redacted: %q", out.String())
		}
		if strings.Contains(errb.String(), testPass) || !strings.Contains(errb.String(), "warn ***") {
			t.Errorf("stderr not redacted: %q", errb.String())
		}
	})
	t.Run("nil writers", func(t *testing.T) {
		if code, err := c.Sudo(ctx, "true", pw, nil, nil); err != nil || code != 0 {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		code, err := c.Sudo(ctx, "true", []byte("nope"), nil, nil)
		if code != 1 || CodeOf(err) != CodeSudoBadPassword || !IsFatalForJob(err) {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("not allowed", func(t *testing.T) {
		code, err := c.Sudo(ctx, "not-allowed", pw, nil, nil)
		if code != 1 || CodeOf(err) != CodeSudoDenied {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("plain failure has no sudo error", func(t *testing.T) {
		code, err := c.Sudo(ctx, "exit-three", pw, nil, nil)
		if code != 3 || err != nil {
			t.Errorf("code %d err %v", code, err)
		}
	})
	t.Run("sudo as user", func(t *testing.T) {
		var out bytes.Buffer
		code, err := c.SudoAs(ctx, "alice", "true", pw, &out, nil)
		if err != nil || code != 0 || out.String() != "done\n" {
			t.Errorf("code %d err %v out %q", code, err, out.String())
		}
		code, err = c.SudoAs(ctx, "ghost", "true", pw, nil, nil)
		if code != 1 || CodeOf(err) != CodeTargetUserMissing {
			t.Errorf("ghost: code %d err %v", code, err)
		}
	})
	t.Run("command shape", func(t *testing.T) {
		_, _ = c.SudoAs(ctx, "o'neil", "echo hi", pw, nil, nil)
		mu.Lock()
		defer mu.Unlock()
		var found bool
		for _, cmd := range cmds {
			if strings.HasPrefix(cmd, `sudo -k -S -p '' -u 'o'\''neil' -H -- sh -c `) && strings.Contains(cmd, "exec </dev/null") {
				found = true
			}
			if strings.Contains(cmd, testPass) {
				t.Errorf("password must not be in the command line: %q", cmd)
			}
		}
		if !found {
			t.Errorf("no sudo-as command with quoted user in %q", cmds)
		}
	})
	t.Run("context cancelled", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := c.Sudo(cctx, "true", pw, nil, nil); CodeOf(err) != CodeCancelled {
			t.Errorf("err = %v", err)
		}
	})
}

func TestRunScriptAndSudoScript(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, sudoHandler(nil))
	c := dialFake(t, srv, &MemHostKeys{})
	ctx := context.Background()
	pw := []byte(testPass)

	out, err := c.RunScript(ctx, "echo hello")
	if err != nil || out != "hello\n" {
		t.Errorf("RunScript: %q %v", out, err)
	}
	if _, err := c.RunScript(ctx, "exit-three"); CodeOf(err) != CodeConflict || !strings.Contains(err.Error(), "already there") {
		t.Errorf("RunScript exit 3: %v", err)
	}
	if _, err := c.RunScript(ctx, "no-status"); CodeOf(err) != CodeRemoteError {
		t.Errorf("RunScript no status: %v", err)
	}

	out, err = c.SudoScript(ctx, "true", pw)
	if err != nil || out != "done\n" {
		t.Errorf("SudoScript: %q %v", out, err)
	}
	if _, err := c.SudoScript(ctx, "exit-three", pw); CodeOf(err) != CodeConflict || !strings.Contains(err.Error(), "dest exists") {
		t.Errorf("SudoScript exit 3: %v", err)
	}
	if _, err := c.SudoScript(ctx, "true", []byte("bad")); CodeOf(err) != CodeSudoBadPassword {
		t.Errorf("SudoScript bad password: %v", err)
	}
}

func TestResolveHome(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, plainHandler)
	c := dialFake(t, srv, &MemHostKeys{})
	ctx := context.Background()
	tests := []struct {
		user     string
		want     string
		wantCode Code
	}{
		{"alice", "/home/alice", ""},
		{"nobody-here", "", CodeTargetUserMissing},
		{"weird", "", CodeRemoteError},
		{"relhome", "", CodeRemoteError},
		{"broken", "", CodeRemoteError},
	}
	for _, tc := range tests {
		got, err := ResolveHome(ctx, c, tc.user)
		if got != tc.want || CodeOf(err) != tc.wantCode {
			t.Errorf("%s: %q %v, want %q %q", tc.user, got, err, tc.want, tc.wantCode)
		}
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ResolveHome(cctx, c, "alice"); CodeOf(err) != CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestStageAndVerify(t *testing.T) {
	t.Parallel()
	srv := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, func(r *execReq) int {
		switch {
		case strings.Contains(r.Cmd, "'badstage'"):
			_, _ = io.WriteString(r.Stdout, "/etc/evil\n")
			return 0
		case strings.Contains(r.Cmd, "'gone'"):
			return 6
		case strings.Contains(r.Cmd, "'noscp'"):
			return 9
		}
		return plainHandler(r)
	})
	c := dialFake(t, srv, &MemHostKeys{})
	ctx := context.Background()

	stage, err := MakeStage(ctx, c)
	if err != nil || stage != "/tmp/rcm.AbCd1234" {
		t.Errorf("MakeStage: %q %v", stage, err)
	}
	if err := RemoveStage(ctx, c, "/tmp/rcm.AbCd1234"); err != nil {
		t.Errorf("RemoveStage: %v", err)
	}
	if err := c.Verify(ctx, "alice"); err != nil {
		t.Errorf("Verify ok: %v", err)
	}
	if err := c.Verify(ctx, "gone"); CodeOf(err) != CodeTargetUserMissing {
		t.Errorf("Verify gone: %v", err)
	}
	if err := c.Verify(ctx, "noscp"); CodeOf(err) != CodeSCPMissing {
		t.Errorf("Verify noscp: %v", err)
	}
	// MakeStage rejects a path outside /tmp/rcm.* (server prints it for any mktemp).
	bad := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, func(r *execReq) int {
		_, _ = io.WriteString(r.Stdout, "/etc/evil\n")
		return 0
	})
	cb := dialFake(t, bad, &MemHostKeys{})
	if _, err := MakeStage(ctx, cb); CodeOf(err) != CodeRemoteError {
		t.Errorf("MakeStage bad path: %v", err)
	}
	// MakeStage passes errors from the script.
	failing := startFakeSSH(t, fakeOpts{user: testUser, password: testPass}, func(*execReq) int { return 1 })
	cf := dialFake(t, failing, &MemHostKeys{})
	if _, err := MakeStage(ctx, cf); CodeOf(err) != CodeRemoteError {
		t.Errorf("MakeStage failing: %v", err)
	}
}
