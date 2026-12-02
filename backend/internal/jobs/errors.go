package jobs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/dusansimic/rc59-manager/backend/internal/scp"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

// LockedError means the keyring has no password for the account.
type LockedError struct{ AccountID int64 }

func (e *LockedError) Error() string {
	return fmt.Sprintf("LOCKED: the password of account %d is not unlocked", e.AccountID)
}

// ValidationError is a bad start request.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// NotFoundError means a classroom, account or host does not exist.
type NotFoundError struct{ What string }

func (e *NotFoundError) Error() string { return e.What + " not found" }

func invalidf(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// ErrorCode returns the error code of err (REMOTE_ERROR when it has none).
func ErrorCode(err error) sshx.Code {
	if c := sshx.CodeOf(err); c != "" {
		return c
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return sshx.CodeTimeout
	case errors.Is(err, context.Canceled):
		return sshx.CodeCancelled
	}
	return sshx.CodeRemoteError
}

// errorText returns the readable text of err, without the code.
func errorText(err error) string {
	var se *sshx.Error
	if errors.As(err, &se) {
		switch {
		case se.Msg != "":
			return se.Msg
		case se.Err != nil:
			return se.Err.Error()
		}
		return string(se.Code)
	}
	var re *scp.RemoteError
	if errors.As(err, &re) {
		return re.Msg
	}
	return err.Error()
}

// FormatError returns the text stored in job_hosts.error: "CODE: message".
func FormatError(err error) string {
	return string(ErrorCode(err)) + ": " + errorText(err)
}

var codeRe = regexp.MustCompile(`^([A-Z][A-Z_]+): `)

// SplitError splits a stored error text into the code and the message.
func SplitError(s string) (code, msg string) {
	if m := codeRe.FindStringSubmatch(s); m != nil {
		return m[1], strings.TrimPrefix(s, m[0])
	}
	if s == "" {
		return "", ""
	}
	return string(sshx.CodeRemoteError), s
}
