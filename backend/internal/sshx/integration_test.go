//go:build integration

package sshx_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
	"github.com/dusansimic/rc59-manager/backend/internal/testenv"
)

const timeout = 10 * time.Second

func ep(h testenv.Host) sshx.Endpoint { return sshx.Endpoint{Host: h.Host, Port: h.Port} }

func dial(t *testing.T, h testenv.Host, c testenv.Cred, hk sshx.HostKeyStore) *sshx.Client {
	t.Helper()
	cl, err := sshx.Dial(context.Background(), ep(h), c.User, []byte(c.Password), hk, timeout)
	if err != nil {
		t.Fatalf("dial %s as %s: %v", h.Name, c.User, err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	return cl
}

func run(t *testing.T, c *sshx.Client, cmd string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	exit, err := c.Run(context.Background(), cmd, nil, &o, &e)
	if err != nil {
		t.Fatalf("run %q: %v", cmd, err)
	}
	return exit, o.String(), e.String()
}

func TestDialAndRun(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	exit, out, _ := run(t, c, "id -un")
	if exit != 0 || strings.TrimSpace(out) != "teacher" {
		t.Fatalf("exit=%d out=%q", exit, out)
	}
	exit, _, _ = run(t, c, "exit 7")
	if exit != 7 {
		t.Fatalf("exit = %d", exit)
	}
	// stdin
	var o bytes.Buffer
	exit, err := c.Run(context.Background(), "cat", strings.NewReader("data"), &o, nil)
	if err != nil || exit != 0 || o.String() != "data" {
		t.Fatalf("stdin: %d %q %v", exit, o.String(), err)
	}
}

func TestAuthFailed(t *testing.T) {
	env := testenv.Load(t)
	_, err := sshx.Dial(context.Background(), ep(env.Hosts[0]), env.Manage.User, []byte("wrong"), &sshx.MemHostKeys{}, timeout)
	if sshx.CodeOf(err) != sshx.CodeAuthFailed || !sshx.IsFatalForJob(err) {
		t.Fatalf("got %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	// Nothing listens on port 1 on loopback.
	_, err := sshx.Dial(context.Background(), sshx.Endpoint{Host: "127.0.0.1", Port: 1}, "x", []byte("x"), &sshx.MemHostKeys{}, 2*time.Second)
	if sshx.CodeOf(err) != sshx.CodeUnreachable {
		t.Fatalf("got %v", err)
	}
}

func TestDialCancel(t *testing.T) {
	env := testenv.Load(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := sshx.Dial(ctx, ep(env.Hosts[0]), env.Manage.User, []byte(env.Manage.Password), &sshx.MemHostKeys{}, timeout)
	if sshx.CodeOf(err) != sshx.CodeCancelled {
		t.Fatalf("got %v", err)
	}
}

func TestTOFU(t *testing.T) {
	env := testenv.Load(t)
	store, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hk := sshx.DBHostKeys{Store: store}
	h := env.Hosts[0]
	addr := ep(h).String()

	var fps []string
	c, err := sshx.Dial(context.Background(), ep(h), env.Manage.User, []byte(env.Manage.Password), hk, timeout,
		sshx.WithOnNewHostKey(func(_, fp string) { fps = append(fps, fp) }))
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if len(fps) != 1 || !strings.HasPrefix(fps[0], "SHA256:") {
		t.Fatalf("new key callback: %v", fps)
	}
	stored, err := hk.Get(context.Background(), addr)
	if err != nil || stored == nil || stored.Fingerprint != fps[0] {
		t.Fatalf("stored: %+v %v", stored, err)
	}

	// Same key again: accepted, no new-key callback.
	c, err = sshx.Dial(context.Background(), ep(h), env.Manage.User, []byte(env.Manage.Password), hk, timeout,
		sshx.WithOnNewHostKey(func(_, fp string) { t.Errorf("unexpected new key %s", fp) }))
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()

	// Another container has another key: this is the "changed" case.
	other := env.Hosts[1]
	other2 := sshx.Endpoint{Host: other.Host, Port: other.Port}
	c, err = sshx.Dial(context.Background(), other2, env.Manage.User, []byte(env.Manage.Password), hk, timeout)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	otherKey, _ := hk.Get(context.Background(), other2.String())
	if otherKey.Fingerprint == stored.Fingerprint {
		t.Fatal("containers must have different host keys")
	}

	// Tamper with the stored key of host 0.
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	sp, _ := ssh.NewPublicKey(pub)
	fake := sshx.StoredKey{Type: sp.Type(), KeyB64: base64.StdEncoding.EncodeToString(sp.Marshal()), Fingerprint: ssh.FingerprintSHA256(sp)}
	if err := hk.Save(context.Background(), addr, fake); err != nil {
		t.Fatal(err)
	}
	_, err = sshx.Dial(context.Background(), ep(h), env.Manage.User, []byte(env.Manage.Password), hk, timeout)
	var se *sshx.Error
	if !errors.As(err, &se) || se.Code != sshx.CodeHostKeyChanged {
		t.Fatalf("got %v", err)
	}
	if se.OldFingerprint != fake.Fingerprint || se.NewFingerprint != stored.Fingerprint {
		t.Errorf("fingerprints: old=%s new=%s", se.OldFingerprint, se.NewFingerprint)
	}
	// The stored key was not replaced.
	again, _ := hk.Get(context.Background(), addr)
	if again.Fingerprint != fake.Fingerprint {
		t.Error("changed key must not be saved")
	}
}

func TestSudo(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	var o, e bytes.Buffer
	exit, err := c.Sudo(context.Background(), "id -u", []byte(env.Manage.Password), &o, &e)
	if err != nil || exit != 0 || strings.TrimSpace(o.String()) != "0" {
		t.Fatalf("sudo id: %d %q %q %v", exit, o.String(), e.String(), err)
	}
	// The script cannot read the password from stdin.
	o.Reset()
	_, err = c.Sudo(context.Background(), "cat; echo end", []byte(env.Manage.Password), &o, &e)
	if err != nil || strings.TrimSpace(o.String()) != "end" {
		t.Fatalf("stdin leak: %q %v", o.String(), err)
	}
	// A script that prints its own error code gets it back.
	exit, err = c.Sudo(context.Background(), "exit 3", []byte(env.Manage.Password), nil, nil)
	if err != nil || exit != 3 {
		t.Fatalf("exit 3: %d %v", exit, err)
	}
}

func TestSudoBadPassword(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	var e bytes.Buffer
	_, err := c.Sudo(context.Background(), "id -u", []byte("not-the-password"), nil, &e)
	if sshx.CodeOf(err) != sshx.CodeSudoBadPassword || !sshx.IsFatalForJob(err) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(e.String(), "not-the-password") {
		t.Error("password leaked in stderr")
	}
}

func TestSudoDenied(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.NoSudo, &sshx.MemHostKeys{})
	_, err := c.Sudo(context.Background(), "id -u", []byte(env.NoSudo.Password), nil, nil)
	if sshx.CodeOf(err) != sshx.CodeSudoDenied {
		t.Fatalf("got %v", err)
	}
}

func TestSudoAs(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	var o bytes.Buffer
	exit, err := c.SudoAs(context.Background(), env.Target.User, "id -un; echo $HOME", []byte(env.Manage.Password), &o, nil)
	if err != nil || exit != 0 || o.String() != "student\n/home/student\n" {
		t.Fatalf("sudo -u: %d %q %v", exit, o.String(), err)
	}
	_, err = c.SudoAs(context.Background(), "nosuchuser", "id", []byte(env.Manage.Password), nil, nil)
	if sshx.CodeOf(err) != sshx.CodeTargetUserMissing {
		t.Fatalf("missing user: %v", err)
	}
}

func TestRunCancel(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Run(ctx, "sleep 30", nil, nil, nil)
	if sshx.CodeOf(err) != sshx.CodeTimeout || time.Since(start) > 5*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel2)
	_, err = c.Run(ctx2, "sleep 30", nil, nil, nil)
	if sshx.CodeOf(err) != sshx.CodeCancelled {
		t.Fatalf("got %v", err)
	}
	// The connection still works after a cancelled session.
	if exit, _, _ := run(t, c, "true"); exit != 0 {
		t.Fatal("connection broken after cancel")
	}
}

func TestResolveHomeAndVerify(t *testing.T) {
	env := testenv.Load(t)
	c := dial(t, env.Hosts[0], env.Manage, &sshx.MemHostKeys{})
	home, err := sshx.ResolveHome(context.Background(), c, "student")
	if err != nil || home != "/home/student" {
		t.Fatalf("home: %q %v", home, err)
	}
	if _, err := sshx.ResolveHome(context.Background(), c, "nosuchuser"); sshx.CodeOf(err) != sshx.CodeTargetUserMissing {
		t.Fatalf("missing: %v", err)
	}
	if err := c.Verify(context.Background(), "student"); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(context.Background(), "nosuchuser"); sshx.CodeOf(err) != sshx.CodeTargetUserMissing {
		t.Fatalf("verify missing: %v", err)
	}
	// A path with quotes goes through ExpandPath + Quote safely.
	p, err := sshx.ExpandPath("{home}/it's $HOME", home, "student", "h")
	if err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, c, "printf %s "+sshx.Quote(p))
	if out != "/home/student/it's $HOME" {
		t.Fatalf("quoted path: %q", out)
	}
}
