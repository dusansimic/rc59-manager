// Package scp implements the legacy SCP protocol over an SSH session (the
// remote scp binary runs in sink or source mode).
package scp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

const progressStep = 256 << 10

// Options are optional callbacks.
type Options struct {
	// Progress gets the number of data bytes done so far (about every 256 KiB).
	Progress func(done int64)
	// Skipped is called for local entries that are not uploaded (symlinks
	// that point outside the source, special files).
	Skipped func(path, reason string)
}

func (o *Options) progress(n int64) {
	if o != nil && o.Progress != nil {
		o.Progress(n)
	}
}

func (o *Options) skipped(p, why string) {
	if o != nil && o.Skipped != nil {
		o.Skipped(p, why)
	}
}

// RemoteError is an error message sent by the remote scp (ack byte 1 or 2).
type RemoteError struct {
	Fatal bool
	Msg   string
}

func (e *RemoteError) Error() string { return "scp: remote error: " + e.Msg }

// ---- message parsing ----

// ValidName checks a file name from a remote scp message. It rejects names
// that could leave the target folder.
func ValidName(name string) error {
	switch {
	case name == "", name == ".", name == "..":
		return fmt.Errorf("scp: unsafe name %q", name)
	case strings.ContainsAny(name, "/\x00"):
		return fmt.Errorf("scp: unsafe name %q", name)
	}
	return nil
}

// msg is a parsed C or D message.
type msg struct {
	mode uint32
	size int64
	name string
}

// parseCD parses "C0644 123 name" / "D0755 0 name" (without the first
// letter and without the newline).
func parseCD(body string) (msg, error) {
	modeStr, rest, ok := strings.Cut(body, " ")
	if !ok || len(modeStr) < 3 || len(modeStr) > 5 {
		return msg{}, fmt.Errorf("scp: bad message %q", body)
	}
	mode, err := strconv.ParseUint(modeStr, 8, 32)
	if err != nil {
		return msg{}, fmt.Errorf("scp: bad mode in %q", body)
	}
	sizeStr, name, ok := strings.Cut(rest, " ")
	if !ok {
		return msg{}, fmt.Errorf("scp: bad message %q", body)
	}
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size < 0 {
		return msg{}, fmt.Errorf("scp: bad size in %q", body)
	}
	if err := ValidName(name); err != nil {
		return msg{}, err
	}
	return msg{mode: uint32(mode) & 0o777, size: size, name: name}, nil
}

// parseT parses "T<mtime> 0 <atime> 0" (without the first letter).
func parseT(body string) (time.Time, error) {
	f := strings.Fields(body)
	if len(f) != 4 {
		return time.Time{}, fmt.Errorf("scp: bad time message %q", body)
	}
	sec, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || sec < 0 {
		return time.Time{}, fmt.Errorf("scp: bad time message %q", body)
	}
	return time.Unix(sec, 0), nil
}

func readLine(br *bufio.Reader) (string, error) {
	b, err := br.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, bufio.ErrBufferFull) {
			return "", errors.New("scp: message line is too long")
		}
		if errors.Is(err, io.EOF) && len(b) > 0 {
			return "", io.ErrUnexpectedEOF
		}
		return "", err
	}
	return string(b[:len(b)-1]), nil
}

// readAck reads one ack byte. 0 = ok. 1 and 2 carry a text line.
func readAck(br *bufio.Reader) error {
	c, err := br.ReadByte()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	if c == 0 {
		return nil
	}
	line, _ := readLine(br)
	return &RemoteError{Fatal: c == 2, Msg: line}
}

// ---- source side (we send) ----

type source struct {
	br   *bufio.Reader
	w    io.Writer
	opts *Options
	done int64
	last int64
}

func (s *source) send(format string, args ...any) error {
	if _, err := fmt.Fprintf(s.w, format, args...); err != nil {
		return err
	}
	return readAck(s.br)
}

func (s *source) times(info fs.FileInfo) error {
	m := info.ModTime().Unix()
	if m < 0 {
		m = 0
	}
	return s.send("T%d 0 %d 0\n", m, m)
}

func (s *source) dir(_, name string, info fs.FileInfo) error {
	if err := s.times(info); err != nil {
		return err
	}
	return s.send("D%04o 0 %s\n", info.Mode().Perm(), name)
}

func (s *source) endDir() error { return s.send("E\n") }

func (s *source) skip(p, why string) { s.opts.skipped(p, why) }

func (s *source) file(path, name string, _ fs.FileInfo) error {
	f, err := os.Open(path)
	if err != nil {
		s.opts.skipped(path, "cannot open: "+err.Error())
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		s.opts.skipped(path, "cannot stat: "+err.Error())
		return nil
	}
	if err := s.times(info); err != nil {
		return err
	}
	size := info.Size()
	if err := s.send("C%04o %d %s\n", info.Mode().Perm(), size, name); err != nil {
		return err
	}
	if _, err := io.CopyN(s.w, &progressReader{r: f, s: s}, size); err != nil {
		return fmt.Errorf("send %s: %w", path, err)
	}
	if _, err := s.w.Write([]byte{0}); err != nil {
		return err
	}
	return readAck(s.br)
}

type progressReader struct {
	r io.Reader
	s *source
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.s.done += int64(n)
	if p.s.done-p.s.last >= progressStep {
		p.s.last = p.s.done
		p.s.opts.progress(p.s.done)
	}
	return n, err
}

// runSource sends localPaths to a sink behind r/w. The sink starts with one
// ack byte.
func runSource(r io.Reader, w io.Writer, localPaths []string, opts *Options) error {
	s := &source{br: bufio.NewReader(r), w: w, opts: opts}
	if err := readAck(s.br); err != nil {
		return err
	}
	for _, p := range localPaths {
		if err := walkTop(p, s); err != nil {
			return err
		}
	}
	opts.progress(s.done)
	return nil
}

// ---- sink side (we receive) ----

type sink struct {
	br   *bufio.Reader
	w    io.Writer
	root *os.Root
	opts *Options
	done int64
	last int64

	stack []string // relative dir names below root
	meta  []dirMeta
}

type dirMeta struct {
	rel   string
	mode  fs.FileMode
	mtime time.Time
	hasT  bool
}

func (s *sink) ack() error { _, err := s.w.Write([]byte{0}); return err }

func (s *sink) rel(name string) string {
	return filepath.Join(append(append([]string{}, s.stack...), name)...)
}

// runSink reads messages from a source behind r and writes under root. It
// ends cleanly when the source closes the stream between messages.
func runSink(r io.Reader, w io.Writer, root *os.Root, opts *Options) error {
	s := &sink{br: bufio.NewReaderSize(r, 64<<10), w: w, root: root, opts: opts}
	if err := s.ack(); err != nil {
		return err
	}
	var (
		mtime time.Time
		hasT  bool
	)
	for {
		c, err := s.br.ReadByte()
		if errors.Is(err, io.EOF) {
			if len(s.stack) != 0 {
				return io.ErrUnexpectedEOF
			}
			opts.progress(s.done)
			return nil
		}
		if err != nil {
			return err
		}
		switch c {
		case 1, 2:
			line, _ := readLine(s.br)
			return &RemoteError{Fatal: c == 2, Msg: line}
		case 'T':
			line, err := readLine(s.br)
			if err != nil {
				return err
			}
			if mtime, err = parseT(line); err != nil {
				return err
			}
			hasT = true
			if err := s.ack(); err != nil {
				return err
			}
		case 'D':
			line, err := readLine(s.br)
			if err != nil {
				return err
			}
			m, err := parseCD(line)
			if err != nil {
				return err
			}
			rel := s.rel(m.name)
			if err := s.mkdir(rel); err != nil {
				return err
			}
			s.stack = append(s.stack, m.name)
			s.meta = append(s.meta, dirMeta{rel: rel, mode: fs.FileMode(m.mode), mtime: mtime, hasT: hasT})
			hasT = false
			if err := s.ack(); err != nil {
				return err
			}
		case 'C':
			line, err := readLine(s.br)
			if err != nil {
				return err
			}
			m, err := parseCD(line)
			if err != nil {
				return err
			}
			if err := s.ack(); err != nil {
				return err
			}
			if err := s.writeFile(m, mtime, hasT); err != nil {
				return err
			}
			hasT = false
			if err := s.ack(); err != nil {
				return err
			}
		case 'E':
			if _, err := readLine(s.br); err != nil {
				return err
			}
			if len(s.stack) == 0 {
				return errors.New("scp: unexpected end of folder")
			}
			d := s.meta[len(s.meta)-1]
			s.stack, s.meta = s.stack[:len(s.stack)-1], s.meta[:len(s.meta)-1]
			if err := s.root.Chmod(d.rel, d.mode); err != nil {
				return err
			}
			if d.hasT {
				if err := s.root.Chtimes(d.rel, d.mtime, d.mtime); err != nil {
					return err
				}
			}
			hasT = false
			if err := s.ack(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("scp: unexpected message byte 0x%02x", c)
		}
	}
}

func (s *sink) mkdir(rel string) error {
	// 0700 while we write; the real mode is set at the end of the folder.
	err := s.root.Mkdir(rel, 0o700)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		if fi, serr := s.root.Lstat(rel); serr == nil && fi.IsDir() {
			// Make sure we can write into an existing folder.
			if fi.Mode().Perm()&0o700 != 0o700 {
				return s.root.Chmod(rel, fi.Mode().Perm()|0o700)
			}
			return nil
		}
	}
	return fmt.Errorf("create folder %s: %w", rel, err)
}

func (s *sink) writeFile(m msg, mtime time.Time, hasT bool) error {
	rel := s.rel(m.name)
	f, err := s.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create file %s: %w", rel, err)
	}
	_, cerr := io.CopyN(f, &countReader{r: s.br, s: s}, m.size)
	if cerr == nil {
		var b byte
		if b, cerr = s.br.ReadByte(); cerr == nil && b != 0 {
			cerr = fmt.Errorf("scp: bad end of file data for %s", rel)
		}
	}
	if err := f.Close(); cerr == nil {
		cerr = err
	}
	if cerr != nil {
		return fmt.Errorf("receive %s: %w", rel, cerr)
	}
	if err := s.root.Chmod(rel, fs.FileMode(m.mode)); err != nil {
		return err
	}
	if hasT {
		if err := s.root.Chtimes(rel, mtime, mtime); err != nil {
			return err
		}
	}
	return nil
}

type countReader struct {
	r io.Reader
	s *sink
}

func (c *countReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.s.done += int64(n)
	if c.s.done-c.s.last >= progressStep {
		c.s.last = c.s.done
		c.s.opts.progress(c.s.done)
	}
	return n, err
}

// ---- remote runners ----

// Send uploads localPaths into the existing remote folder remoteDir. Each
// path arrives as remoteDir/<base name>. Folders go in recursively with
// mode and mtime. progress gets the number of bytes done. Use
// SendOptions to get notice of skipped entries.
func Send(ctx context.Context, c *sshx.Client, localPaths []string, remoteDir string, progress func(done int64)) error {
	return SendOptions(ctx, c, localPaths, remoteDir, &Options{Progress: progress})
}

// SendOptions is Send with all callbacks.
func SendOptions(ctx context.Context, c *sshx.Client, localPaths []string, remoteDir string, opts *Options) error {
	return runRemote(ctx, c, "scp -r -p -t -- "+sshx.Quote(remoteDir), func(p *sshx.Proc) error {
		err := runSource(p.Stdout, p.Stdin, localPaths, opts)
		_ = p.Stdin.Close()
		return err
	})
}

// Receive downloads remotePath into the local folder localDir (made if it
// does not exist). The item arrives as localDir/<base name>. Names from the
// remote are checked; nothing is written outside localDir.
func Receive(ctx context.Context, c *sshx.Client, remotePath, localDir string, progress func(done int64)) error {
	return ReceiveOptions(ctx, c, remotePath, localDir, &Options{Progress: progress})
}

// ReceiveOptions is Receive with all callbacks.
func ReceiveOptions(ctx context.Context, c *sshx.Client, remotePath, localDir string, opts *Options) error {
	if err := os.MkdirAll(localDir, 0o750); err != nil {
		return fmt.Errorf("create local folder: %w", err)
	}
	root, err := os.OpenRoot(localDir)
	if err != nil {
		return fmt.Errorf("open local folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	return runRemote(ctx, c, "scp -r -p -f -- "+sshx.Quote(remotePath), func(p *sshx.Proc) error {
		err := runSink(p.Stdout, p.Stdin, root, opts)
		_ = p.Stdin.Close()
		return err
	})
}

// runRemote starts cmd, runs the protocol on it and maps errors.
func runRemote(ctx context.Context, c *sshx.Client, cmd string, proto func(*sshx.Proc) error) error {
	if ctx.Err() != nil {
		return ctxErr(ctx)
	}
	p, err := c.Start(cmd)
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()

	var errBuf bytes.Buffer
	var errMu sync.Mutex
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		buf := make([]byte, 4096)
		for {
			n, err := p.Stderr.Read(buf)
			errMu.Lock()
			if errBuf.Len() < 8192 {
				errBuf.Write(buf[:n])
			}
			errMu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			p.Abort()
		case <-stop:
		}
	}()

	protoErr := proto(p)
	close(stop)
	<-watcherDone
	if ctx.Err() != nil {
		return ctxErr(ctx)
	}
	exit, werr := p.Wait()
	<-errDone
	errMu.Lock()
	stderr := strings.TrimSpace(errBuf.String())
	errMu.Unlock()

	if exit == 127 || strings.Contains(stderr, "scp: command not found") || strings.Contains(stderr, "scp: not found") {
		return sshx.Errorf(sshx.CodeSCPMissing, "scp is not installed on the host")
	}
	var re *RemoteError
	switch {
	case errors.As(protoErr, &re):
		return &sshx.Error{Code: sshx.CodeRemoteError, Msg: re.Msg, Err: re}
	case protoErr != nil && werr != nil:
		return werr
	case protoErr != nil:
		var se *sshx.Error
		if errors.As(protoErr, &se) {
			return protoErr
		}
		msg := protoErr.Error()
		if stderr != "" {
			msg += " (" + stderr + ")"
		}
		return &sshx.Error{Code: sshx.CodeRemoteError, Msg: msg, Err: protoErr}
	case werr != nil:
		return werr
	case exit != 0:
		return sshx.Errorf(sshx.CodeRemoteError, "scp exited with code %d: %s", exit, stderr)
	}
	return nil
}

func ctxErr(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return sshx.Errorf(sshx.CodeTimeout, "timeout")
	}
	return sshx.Errorf(sshx.CodeCancelled, "cancelled")
}
