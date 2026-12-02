// Package sshtest runs an in-process SSH server on a loopback port for
// tests. It supports password and keyboard-interactive login and "exec"
// requests; a handler function plays the remote commands.
package sshtest

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Exec is one "exec" request.
type Exec struct {
	Cmd    string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Signal is closed when the client sends a signal request.
	Signal <-chan struct{}
}

// Handler plays a remote command and returns its exit status. A negative
// value closes the channel without an exit status.
type Handler func(e *Exec) int

// Options configure the server.
type Options struct {
	User, Password string
	// KbdOnly disables password login: only keyboard-interactive works.
	KbdOnly bool
	// HostKey is the host key. A new ed25519 key is made when nil.
	HostKey ssh.Signer
}

// Server is a running fake SSH server. It stops when the test ends.
type Server struct {
	Host    string
	Port    int
	HostKey ssh.PublicKey

	ln      net.Listener
	wg      sync.WaitGroup
	handler Handler

	mu   sync.Mutex
	cmds []string
}

// NewHostKey makes a new ed25519 host key.
func NewHostKey(t testing.TB) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Start starts a server on 127.0.0.1:0.
func Start(t testing.TB, o Options, h Handler) *Server {
	t.Helper()
	if o.HostKey == nil {
		o.HostKey = NewHostKey(t)
	}
	cfg := &ssh.ServerConfig{}
	cfg.AddHostKey(o.HostKey)
	if !o.KbdOnly {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == o.User && string(pw) == o.Password {
				return nil, nil
			}
			return nil, errors.New("denied")
		}
	}
	cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ch ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		ans, err := ch(c.User(), "", []string{"Password: "}, []bool{false})
		if err != nil {
			return nil, err
		}
		if c.User() == o.User && len(ans) == 1 && ans[0] == o.Password {
			return nil, nil
		}
		return nil, errors.New("denied")
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Host:    "127.0.0.1",
		Port:    ln.Addr().(*net.TCPAddr).Port,
		HostKey: o.HostKey.PublicKey(),
		ln:      ln,
		handler: h,
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.serve(conn, cfg)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

// Commands returns the commands received so far.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.cmds...)
}

func (s *Server) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer func() { _ = sc.Close() }()
	go ssh.DiscardRequests(reqs)
	var wg sync.WaitGroup
	defer wg.Wait()
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.session(ch, creqs)
		}()
	}
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	sig := make(chan struct{})
	var once sync.Once
	for r := range reqs {
		switch r.Type {
		case "signal":
			once.Do(func() { close(sig) })
		case "exec":
			var p struct{ Cmd string }
			if err := ssh.Unmarshal(r.Payload, &p); err != nil {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			s.mu.Lock()
			s.cmds = append(s.cmds, p.Cmd)
			s.mu.Unlock()
			go func() {
				code := s.handler(&Exec{Cmd: p.Cmd, Stdin: ch, Stdout: ch, Stderr: ch.Stderr(), Signal: sig})
				if code >= 0 {
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
				}
				_ = ch.Close()
			}()
		default:
			_ = r.Reply(false, nil)
		}
	}
}

// SudoPassword reads the password line that a sudo -S command gets on stdin
// and reports if it equals want. On failure it writes the sudo error text to
// stderr.
func SudoPassword(e *Exec, want string) bool {
	line, _ := bufio.NewReader(e.Stdin).ReadString('\n')
	if strings.TrimSpace(line) == want {
		return true
	}
	_, _ = io.WriteString(e.Stderr, "Sorry, try again.\n")
	return false
}

// IsSudo reports whether cmd is a sudo -S command made by sshx.
func IsSudo(cmd string) bool { return strings.HasPrefix(cmd, "sudo -k -S") }
