package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Option changes Dial.
type Option func(*dialOpts)

type dialOpts struct {
	onNewKey func(endpoint, fingerprint string)
}

// WithOnNewHostKey sets a function that is called when a new host key is
// saved (first use). Jobs use it to log the fingerprint.
func WithOnNewHostKey(fn func(endpoint, fingerprint string)) Option {
	return func(o *dialOpts) { o.onNewKey = fn }
}

// Client is one SSH connection. Each command runs in its own session.
type Client struct {
	c        *ssh.Client
	Endpoint Endpoint
	User     string
}

// Dial connects and logs in with password and keyboard-interactive. The
// context cancels the connect and the handshake. timeout limits the TCP
// connect and the handshake.
func Dial(ctx context.Context, ep Endpoint, user string, pw []byte, hk HostKeyStore, timeout time.Duration, opts ...Option) (*Client, error) {
	var o dialOpts
	for _, fn := range opts {
		fn(&o)
	}
	addr := ep.String()
	pwCopy := bytes.Clone(pw)
	defer clear(pwCopy)
	answer := func(_, _ string, questions []string, _ []bool) ([]string, error) {
		out := make([]string, len(questions))
		for i := range out {
			out[i] = string(pwCopy)
		}
		return out, nil
	}
	cfg := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.PasswordCallback(func() (string, error) { return string(pwCopy), nil }),
			ssh.KeyboardInteractive(answer),
		},
		HostKeyCallback: tofuCallback(ctx, hk, addr, o.onNewKey),
		Timeout:         timeout,
	}

	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, ClassifyDial(ctx, err)
	}
	if timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}
	// Close the connection when ctx ends, so the handshake stops.
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()
	sc, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	close(stop)
	<-finished
	if err != nil {
		_ = conn.Close()
		if hke := hostKeyError(err); hke != nil {
			return nil, hke
		}
		return nil, ClassifyDial(ctx, err)
	}
	if ctx.Err() != nil {
		_ = sc.Close()
		return nil, ctxError(ctx)
	}
	_ = conn.SetDeadline(time.Time{})
	return &Client{c: ssh.NewClient(sc, chans, reqs), Endpoint: ep, User: user}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.c.Close() }

// Raw returns the underlying client.
func (c *Client) Raw() *ssh.Client { return c.c }

// Proc is a started remote command with pipes (used by SCP).
type Proc struct {
	sess   *ssh.Session
	Stdin  io.WriteCloser
	Stdout io.Reader
	Stderr io.Reader
}

// Start starts cmd in a new session with stdin/stdout/stderr pipes.
func (c *Client) Start(cmd string) (*Proc, error) {
	s, err := c.c.NewSession()
	if err != nil {
		return nil, &Error{Code: CodeUnreachable, Msg: "cannot open session: " + err.Error(), Err: err}
	}
	p := &Proc{sess: s}
	if p.Stdin, err = s.StdinPipe(); err != nil {
		_ = s.Close()
		return nil, err
	}
	if p.Stdout, err = s.StdoutPipe(); err != nil {
		_ = s.Close()
		return nil, err
	}
	if p.Stderr, err = s.StderrPipe(); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.Start(cmd); err != nil {
		_ = s.Close()
		return nil, &Error{Code: CodeRemoteError, Msg: "cannot start command: " + err.Error(), Err: err}
	}
	return p, nil
}

// Wait waits for the command and returns its exit code. A transport error
// gives an *Error and exit code -1.
func (p *Proc) Wait() (int, error) { return waitResult(p.sess.Wait()) }

// Abort sends a TERM signal and closes the session.
func (p *Proc) Abort() {
	_ = p.sess.Signal(ssh.SIGTERM)
	_ = p.sess.Close()
}

// Close closes the session.
func (p *Proc) Close() error {
	err := p.sess.Close()
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func waitResult(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *ssh.ExitError
	if errors.As(err, &ee) {
		return ee.ExitStatus(), nil
	}
	var me *ssh.ExitMissingError
	if errors.As(err, &me) {
		return -1, &Error{Code: CodeRemoteError, Msg: "command ended without exit status (killed or connection lost)", Err: err}
	}
	return -1, &Error{Code: CodeUnreachable, Msg: "connection lost: " + err.Error(), Err: err}
}

// Run runs cmd in one session. It returns the remote exit code. err is not
// nil only for transport problems, cancel or timeout (an exit code other than
// 0 is not an error). On cancel it sends TERM and closes the session.
func (c *Client) Run(ctx context.Context, cmd string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if ce := ctxError(ctx); ce != nil {
		return -1, ce
	}
	s, err := c.c.NewSession()
	if err != nil {
		if ce := ctxError(ctx); ce != nil {
			return -1, ce
		}
		return -1, &Error{Code: CodeUnreachable, Msg: "cannot open session: " + err.Error(), Err: err}
	}
	defer func() { _ = s.Close() }()
	s.Stdin, s.Stdout, s.Stderr = stdin, stdout, stderr
	if err := s.Start(cmd); err != nil {
		return -1, &Error{Code: CodeRemoteError, Msg: "cannot start command: " + err.Error(), Err: err}
	}
	done := make(chan error, 1)
	go func() { done <- s.Wait() }()
	select {
	case err := <-done:
		return waitResult(err)
	case <-ctx.Done():
		_ = s.Signal(ssh.SIGTERM)
		_ = s.Close()
		select {
		case err := <-done:
			_ = err
		case <-time.After(2 * time.Second):
		}
		return -1, ctxError(ctx)
	}
}

// WrapScript puts "exec </dev/null" in front of script, so the script
// cannot read the sudo password from stdin.
func WrapScript(script string) string { return "exec </dev/null\n" + script }

const sudoCaptureMax = 16 << 10

// Sudo runs script as root: sudo -k -S -p ” -- sh -c <script>. The password
// goes in through stdin only. Output is redacted. Sudo errors become *Error
// (SUDO_BAD_PASSWORD, SUDO_DENIED), with the exit code of sudo.
func (c *Client) Sudo(ctx context.Context, script string, pw []byte, stdout, stderr io.Writer) (int, error) {
	return c.sudo(ctx, "sudo -k -S -p ''", script, pw, stdout, stderr)
}

// SudoAs runs script as user: sudo -k -S -p ” -u <user> -H -- sh -c <script>.
// An unknown user gives TARGET_USER_MISSING.
func (c *Client) SudoAs(ctx context.Context, user, script string, pw []byte, stdout, stderr io.Writer) (int, error) {
	return c.sudo(ctx, "sudo -k -S -p '' -u "+Quote(user)+" -H", script, pw, stdout, stderr)
}

func (c *Client) sudo(ctx context.Context, prefix, script string, pw []byte, stdout, stderr io.Writer) (int, error) {
	cmd := prefix + " -- sh -c " + Quote(WrapScript(script))
	in := make([]byte, 0, len(pw)+1)
	in = append(append(in, pw...), '\n')
	defer clear(in)

	head := &headBuffer{max: sudoCaptureMax}
	errW := newRedactWriter(io.MultiWriter(orDiscard(stderr), head), pw)
	outW := newRedactWriter(stdout, pw)
	exit, err := c.Run(ctx, cmd, bytes.NewReader(in), outW, errW)
	_ = outW.Flush()
	_ = errW.Flush()
	if err != nil {
		return exit, err
	}
	if exit != 0 {
		if code := ClassifySudoStderr(head.String()); code != "" {
			return exit, &Error{Code: code, Msg: sudoMessage(code), Err: nil}
		}
	}
	return exit, nil
}

func sudoMessage(c Code) string {
	switch c {
	case CodeSudoBadPassword:
		return "sudo rejected the password"
	case CodeSudoDenied:
		return "the account is not allowed to use sudo"
	case CodeTargetUserMissing:
		return "target user does not exist"
	}
	return string(c)
}

func orDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

// RunScript runs a script as the login user (no sudo) and returns captured
// stdout and the mapped script error.
func (c *Client) RunScript(ctx context.Context, script string) (stdout string, err error) {
	var out, errb bytes.Buffer
	exit, err := c.Run(ctx, "sh -c "+Quote(WrapScript(script)), nil, &out, &errb)
	if err != nil {
		return out.String(), err
	}
	if me := MapScriptExit(exit, errb.String()); me != nil {
		return out.String(), me
	}
	return out.String(), nil
}

// SudoScript runs a script with sudo and maps its exit code to an error.
// stdout is captured and returned; stderr is returned only inside the error.
func (c *Client) SudoScript(ctx context.Context, script string, pw []byte) (stdout string, err error) {
	var out, errb bytes.Buffer
	exit, err := c.Sudo(ctx, script, pw, &out, &errb)
	if err != nil {
		return out.String(), err
	}
	if me := MapScriptExit(exit, errb.String()); me != nil {
		return out.String(), me
	}
	return out.String(), nil
}

// ResolveHome returns the home folder of user (from getent passwd).
func ResolveHome(ctx context.Context, c *Client, user string) (string, error) {
	var out, errb bytes.Buffer
	exit, err := c.Run(ctx, "getent passwd -- "+Quote(user), nil, &out, &errb)
	if err != nil {
		return "", err
	}
	switch exit {
	case 0:
	case 2:
		return "", &Error{Code: CodeTargetUserMissing, Msg: fmt.Sprintf("user %q does not exist on the host", user)}
	default:
		return "", MapScriptExit(exit, errb.String())
	}
	fields := strings.Split(strings.TrimSpace(out.String()), ":")
	if len(fields) < 6 || !strings.HasPrefix(fields[5], "/") {
		return "", &Error{Code: CodeRemoteError, Msg: "cannot read the home folder of " + user}
	}
	return fields[5], nil
}
