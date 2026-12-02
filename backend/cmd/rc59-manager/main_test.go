package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func parse(t *testing.T, args ...string) options {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return parseFlags(fs, args)
}

func TestParseFlags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want options
	}{
		{"defaults", nil, options{listen: defaultListen}},
		{"all", []string{"-db", "/x/y.db", "-listen", "0.0.0.0:80", "-no-open", "-dev", "-dev-seed", "-i-know-what-i-am-doing", "-version"},
			options{dbPath: "/x/y.db", listen: "0.0.0.0:80", noOpen: true, dev: true, devSeed: true, iKnow: true, showVersion: true}},
		{"double dash", []string{"--db=/z.db", "--no-open"}, options{dbPath: "/z.db", listen: defaultListen, noOpen: true}},
		{"explicit false", []string{"-dev=false"}, options{listen: defaultListen}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parse(t, tc.args...); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseFlagsErrors(t *testing.T) {
	t.Parallel()
	var usage bytes.Buffer
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(&usage)
	_ = parseFlags(fs, []string{"-nope"})
	if !strings.Contains(usage.String(), "-listen") || !strings.Contains(usage.String(), "not defined") {
		t.Errorf("usage text lacks the flags: %q", usage.String())
	}
}

func TestListenWithRetry(t *testing.T) {
	t.Parallel()
	t.Run("free port", func(t *testing.T) {
		t.Parallel()
		ln, err := listenWithRetry("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		if ln.Addr().(*net.TCPAddr).Port == 0 {
			t.Error("no port chosen")
		}
	})
	t.Run("busy port uses a later one", func(t *testing.T) {
		t.Parallel()
		// Hold a block of two adjacent ports to make the first busy.
		first, port := holdPort(t)
		defer first.Close()
		ln, err := listenWithRetry(net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		got := ln.Addr().(*net.TCPAddr).Port
		if got <= port || got > port+portTries {
			t.Errorf("port %d, want in (%d, %d]", got, port, port+portTries)
		}
	})
	t.Run("all busy", func(t *testing.T) {
		t.Parallel()
		var lns []net.Listener
		first, port := holdPort(t)
		lns = append(lns, first)
		for i := 1; i <= portTries; i++ {
			ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port+i)))
			if err != nil {
				t.Skipf("port %d is not free: %v", port+i, err)
			}
			lns = append(lns, ln)
		}
		defer func() {
			for _, l := range lns {
				_ = l.Close()
			}
		}()
		_, err := listenWithRetry(net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil || !errors.Is(err, syscall.EADDRINUSE) {
			t.Errorf("err = %v, want EADDRINUSE", err)
		}
	})
	t.Run("bad addresses", func(t *testing.T) {
		t.Parallel()
		for _, addr := range []string{"", "no-port", "127.0.0.1:abc", "127.0.0.1:-1", "127.0.0.1:70000", "127.0.0.1:"} {
			if ln, err := listenWithRetry(addr); err == nil {
				_ = ln.Close()
				t.Errorf("%q was accepted", addr)
			}
		}
	})
	t.Run("not retried for other errors", func(t *testing.T) {
		t.Parallel()
		// 203.0.113.0/24 is documentation space: not assigned to this host.
		if ln, err := listenWithRetry("203.0.113.1:7459"); err == nil {
			_ = ln.Close()
			t.Error("want error")
		} else if errors.Is(err, syscall.EADDRINUSE) {
			t.Errorf("unexpected EADDRINUSE: %v", err)
		}
	})
}

// holdPort listens on a free port and returns the listener and the port.
func holdPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func TestOpenBrowserWithoutXdgOpen(t *testing.T) {
	// No xdg-open on PATH: the function must only log a warning.
	t.Setenv("PATH", t.TempDir())
	openBrowser("http://127.0.0.1:1/")
}

func TestOpenBrowserStartsProgram(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > " + marker + "\n"
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	openBrowser("http://127.0.0.1:1/?t=abc")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(marker); err == nil && len(b) > 0 {
			if string(b) != "http://127.0.0.1:1/?t=abc" {
				t.Errorf("marker = %q", b)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("xdg-open was not run")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// syncBuffer is a bytes.Buffer that is safe to read while the server writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func newSyncBuffer() *syncBuffer { return &syncBuffer{} }

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

var openRe = regexp.MustCompile(`open: (http://\S+)`)

// startServer runs runCtx and waits for the "open:" line. The returned
// function stops the server and returns its error.
func startServer(t *testing.T, o options) (url string, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := newSyncBuffer()
	done := make(chan error, 1)
	go func() { done <- runCtx(ctx, o, out) }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if m := openRe.FindStringSubmatch(out.String()); m != nil {
			url = m[1]
			break
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("server ended early: %v (output %q)", err, out.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("no open line in %q", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	var once bool
	stop = func() error {
		if once {
			return nil
		}
		once = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(15 * time.Second):
			t.Fatal("server did not stop")
			return nil
		}
	}
	t.Cleanup(func() { _ = stop() })
	return url, stop
}

func TestRunServesAndStops(t *testing.T) {
	t.Setenv("RCM_DEV_TOKEN", "fixed-dev-token")
	dbPath := filepath.Join(t.TempDir(), "rc59.db")
	url, stop := startServer(t, options{dbPath: dbPath, listen: "127.0.0.1:0", noOpen: true, dev: true})
	if !strings.HasSuffix(url, "/?t=fixed-dev-token") || !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Errorf("url = %q", url)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if err := stop(); err != nil {
		t.Errorf("shutdown: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Errorf("database file missing: %v", err)
	}
}

func TestRunRandomTokenWithoutDevMode(t *testing.T) {
	t.Setenv("RCM_DEV_TOKEN", "must-be-ignored")
	url, stop := startServer(t, options{dbPath: filepath.Join(t.TempDir(), "rc59.db"), listen: "127.0.0.1:0", noOpen: true})
	if strings.Contains(url, "must-be-ignored") || !regexp.MustCompile(`/\?t=[A-Za-z0-9_-]{16,}$`).MatchString(url) {
		t.Errorf("url = %q", url)
	}
	_ = stop()
}

func TestRunDevWithoutToken(t *testing.T) {
	t.Setenv("RCM_DEV_TOKEN", "")
	url, stop := startServer(t, options{dbPath: filepath.Join(t.TempDir(), "rc59.db"), listen: "127.0.0.1:0", noOpen: true, dev: true})
	if !regexp.MustCompile(`/\?t=[A-Za-z0-9_-]{16,}$`).MatchString(url) {
		t.Errorf("url = %q", url)
	}
	_ = stop()
}

func TestRunDefaultDatabasePath(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	_, stop := startServer(t, options{listen: "127.0.0.1:0", noOpen: true})
	_ = stop()
	if _, err := os.Stat(filepath.Join(data, "rc59-manager", "rc59.db")); err != nil {
		t.Errorf("default database not made: %v", err)
	}
}

func TestRunNonLoopbackListen(t *testing.T) {
	// Unspecified address: the printed URL uses 127.0.0.1.
	url, stop := startServer(t, options{dbPath: filepath.Join(t.TempDir(), "rc59.db"), listen: "0.0.0.0:0", noOpen: true, iKnow: true})
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Errorf("url = %q", url)
	}
	_ = stop()
}

func TestRunWithOpenBrowser(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir) // no xdg-open: it only logs
	_, stop := startServer(t, options{dbPath: filepath.Join(t.TempDir(), "rc59.db"), listen: "127.0.0.1:0"})
	_ = stop()
}

func TestRunRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name string
		o    options
		want string
	}{
		{"bad listen", options{listen: "nonsense"}, "bad --listen"},
		{"non loopback", options{listen: "0.0.0.0:7459"}, "non-loopback"},
		{"non loopback name", options{listen: "example.com:7459"}, "non-loopback"},
		{"bad port", options{dbPath: filepath.Join(t.TempDir(), "x.db"), listen: "127.0.0.1:99999"}, "bad port"},
		{"database folder is a file", options{dbPath: filepath.Join(writeFile(t, "f"), "sub", "x.db"), listen: "127.0.0.1:0"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := runCtx(ctx, tc.o, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Errorf("output before failure: %q", out.String())
			}
		})
	}
}

func writeFile(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunDevSeed(t *testing.T) {
	dir := t.TempDir()
	hosts := filepath.Join(dir, "hosts.json")
	body := `{"hosts":[{"name":"rc101","host":"127.0.0.1","port":2201}],"manage":{"user":"teacher"},"target":{"user":"student"}}`
	if err := os.WriteFile(hosts, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RCM_TEST_HOSTS", hosts)
	_, stop := startServer(t, options{dbPath: filepath.Join(dir, "rc59.db"), listen: "127.0.0.1:0", noOpen: true, devSeed: true})
	_ = stop()
	// A broken description file stops the start.
	if err := os.WriteFile(hosts, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runCtx(context.Background(), options{dbPath: filepath.Join(dir, "rc59.db"), listen: "127.0.0.1:0", noOpen: true, devSeed: true}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "bad ") {
		t.Errorf("err = %v", err)
	}
}

func TestRunFailsWhenPortsAreBusy(t *testing.T) {
	var lns []net.Listener
	first, port := holdPort(t)
	lns = append(lns, first)
	for i := 1; i <= portTries; i++ {
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port+i)))
		if err != nil {
			t.Skipf("port %d is not free: %v", port+i, err)
		}
		lns = append(lns, ln)
	}
	defer func() {
		for _, l := range lns {
			_ = l.Close()
		}
	}()
	err := runCtx(context.Background(), options{
		dbPath: filepath.Join(t.TempDir(), "rc59.db"), listen: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), noOpen: true,
	}, io.Discard)
	if err == nil || !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("err = %v", err)
	}
}
