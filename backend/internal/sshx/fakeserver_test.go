package sshx

import (
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/dusansimic/rc59-manager/backend/internal/sshtest"
)

type (
	execReq     = sshtest.Exec
	execHandler = sshtest.Handler
)

type fakeOpts struct {
	user, password string
	// kbdOnly disables password auth, only keyboard-interactive works.
	kbdOnly bool
}

type fakeServer struct {
	*sshtest.Server
	Endpoint Endpoint
}

func newHostKey(t testing.TB) ssh.Signer { return sshtest.NewHostKey(t) }

func startFakeSSH(t testing.TB, o fakeOpts, h execHandler) *fakeServer {
	t.Helper()
	s := sshtest.Start(t, sshtest.Options{User: o.user, Password: o.password, KbdOnly: o.kbdOnly}, h)
	return &fakeServer{Server: s, Endpoint: Endpoint{Host: s.Host, Port: s.Port}}
}
