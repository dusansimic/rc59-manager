package jobs

import (
	"bytes"
	"sync"
	"testing"

	"github.com/dusansimic/rc59-manager/backend/internal/sshtest"
)

const (
	fakeUser = "teacher"
	fakePass = "secret-pw"
)

type (
	fakeExec = sshtest.Exec
	fakeSSH  = sshtest.Server
)

// startFakeSSH starts a fake host where fakeUser can log in with fakePass.
// fn returns the exit status of each command.
func startFakeSSH(t testing.TB, fn func(*fakeExec) int) *fakeSSH {
	t.Helper()
	return sshtest.Start(t, sshtest.Options{User: fakeUser, Password: fakePass}, fn)
}

// sudoOK reads the sudo password line and reports if it is the right one.
func sudoOK(e *fakeExec) bool { return sshtest.SudoPassword(e, fakePass) }

func isSudo(cmd string) bool { return sshtest.IsSudo(cmd) }

// syncBuf is a bytes.Buffer safe for concurrent use.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
