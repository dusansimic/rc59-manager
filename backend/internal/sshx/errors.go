// Package sshx wraps golang.org/x/crypto/ssh for the jobs: password login
// with TOFU host keys, one session per command, sudo through stdin, quoting,
// remote script templates and error codes.
package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

// Code is an error code shown in the UI (spec 8.8).
type Code string

// Error codes.
const (
	CodeUnreachable       Code = "UNREACHABLE"
	CodeAuthFailed        Code = "AUTH_FAILED"
	CodeHostKeyChanged    Code = "HOST_KEY_CHANGED"
	CodeSudoBadPassword   Code = "SUDO_BAD_PASSWORD" //nolint:gosec // an error code, not a credential
	CodeSudoDenied        Code = "SUDO_DENIED"
	CodeTargetUserMissing Code = "TARGET_USER_MISSING"
	CodeSCPMissing        Code = "SCP_MISSING"
	CodeUnsafePath        Code = "UNSAFE_PATH"
	CodeTooLarge          Code = "TOO_LARGE"
	CodeConflict          Code = "CONFLICT"
	CodeNotAFolder        Code = "NOT_A_FOLDER"
	CodeTimeout           Code = "TIMEOUT"
	CodeCancelled         Code = "CANCELLED"
	CodeRemoteError       Code = "REMOTE_ERROR"
)

// Error is the typed error of this package.
type Error struct {
	Code Code
	Msg  string
	Err  error
	// Set only for HOST_KEY_CHANGED.
	OldFingerprint string
	NewFingerprint string
}

func (e *Error) Error() string {
	s := string(e.Code)
	if e.Msg != "" {
		s += ": " + e.Msg
	}
	if e.Err != nil && e.Msg == "" {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// Errorf makes an *Error with a formatted message.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf returns the code of err, or "" when err holds no *Error.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// IsFatalForJob reports whether the error must stop the whole job (account
// lockout guard): wrong SSH password or wrong sudo password.
func IsFatalForJob(err error) bool {
	c := CodeOf(err)
	return c == CodeAuthFailed || c == CodeSudoBadPassword
}

// ctxError maps a context error. It returns nil if ctx is not done.
func ctxError(ctx context.Context) *Error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Code: CodeTimeout, Msg: "timeout", Err: ctx.Err()}
	case ctx.Err() != nil:
		return &Error{Code: CodeCancelled, Msg: "cancelled", Err: ctx.Err()}
	}
	return nil
}

// ClassifyDial maps an error from the connect step to an *Error.
func ClassifyDial(ctx context.Context, err error) *Error {
	if err == nil {
		return nil
	}
	var se *Error
	if errors.As(err, &se) {
		return se
	}
	if ce := ctxError(ctx); ce != nil {
		return ce
	}
	msg := err.Error()
	var ne net.Error
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return &Error{Code: CodeAuthFailed, Msg: "login failed (wrong user or password)", Err: err}
	case errors.As(err, &ne) && ne.Timeout():
		return &Error{Code: CodeUnreachable, Msg: "connection timed out", Err: err}
	}
	return &Error{Code: CodeUnreachable, Msg: "cannot connect: " + msg, Err: err}
}

// ClassifySudoStderr maps sudo error text to a code. It returns "" if the
// text holds no known sudo failure.
func ClassifySudoStderr(stderr string) Code {
	for _, line := range strings.Split(stderr, "\n") {
		l := strings.ToLower(strings.TrimSpace(line))
		switch {
		case strings.Contains(l, "is not in the sudoers file"),
			strings.Contains(l, "may not run sudo"),
			strings.Contains(l, "is not allowed to run sudo"),
			strings.Contains(l, "is not allowed to execute"):
			return CodeSudoDenied
		case strings.Contains(l, "sudo: unknown user"):
			return CodeTargetUserMissing
		case strings.Contains(l, "incorrect password"),
			strings.HasPrefix(l, "sorry, try again"),
			strings.Contains(l, "a password is required"),
			strings.Contains(l, "no password was provided"):
			return CodeSudoBadPassword
		}
	}
	return ""
}

// Script exit codes (see scripts/*.sh.tmpl).
const (
	ExitConflict    = 3
	ExitUnsafePath  = 4
	ExitTooLarge    = 5
	ExitNoTarget    = 6
	ExitNotFound    = 7
	ExitNotAFolder  = 8
	ExitSCPMissing  = 9
	maxErrTextBytes = 600
)

// MapScriptExit maps the exit code of a template script to an error. It
// returns nil for exit code 0.
func MapScriptExit(exit int, stderr string) *Error {
	stderr = strings.TrimSpace(stderr)
	if len(stderr) > maxErrTextBytes {
		stderr = stderr[:maxErrTextBytes] + "..."
	}
	switch exit {
	case 0:
		return nil
	case ExitConflict:
		return &Error{Code: CodeConflict, Msg: orDefault(stderr, "destination already exists")}
	case ExitUnsafePath:
		return &Error{Code: CodeUnsafePath, Msg: orDefault(stderr, "path is not allowed")}
	case ExitTooLarge:
		return &Error{Code: CodeTooLarge, Msg: orDefault(stderr, "source is too large")}
	case ExitNoTarget:
		return &Error{Code: CodeTargetUserMissing, Msg: orDefault(stderr, "target user does not exist")}
	case ExitNotFound:
		return &Error{Code: CodeRemoteError, Msg: orDefault(stderr, "path does not exist")}
	case ExitNotAFolder:
		return &Error{Code: CodeNotAFolder, Msg: orDefault(stderr, "a part of the destination path is not a folder")}
	case ExitSCPMissing:
		return &Error{Code: CodeSCPMissing, Msg: orDefault(stderr, "scp is not installed on the host")}
	}
	return &Error{Code: CodeRemoteError, Msg: fmt.Sprintf("exit code %d: %s", exit, stderr)}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Redact replaces every copy of pw in b with "***". It returns a new slice.
func Redact(b, pw []byte) []byte {
	if len(pw) == 0 {
		return bytes.Clone(b)
	}
	return bytes.ReplaceAll(b, pw, []byte("***"))
}
