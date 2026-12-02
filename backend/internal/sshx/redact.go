package sshx

import (
	"bytes"
	"io"
	"sync"
)

// redactWriter replaces the password in the stream with "***". It holds back
// the last len(pw)-1 bytes so a password split over two writes is also found.
// Call Flush at the end.
type redactWriter struct {
	mu   sync.Mutex
	w    io.Writer
	pw   []byte
	hold []byte
}

func newRedactWriter(w io.Writer, pw []byte) *redactWriter {
	return &redactWriter{w: w, pw: pw}
}

func (r *redactWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.w == nil || len(r.pw) == 0 {
		if r.w == nil {
			return len(p), nil
		}
		return r.w.Write(p)
	}
	buf := append(r.hold, p...)
	buf = bytes.ReplaceAll(buf, r.pw, []byte("***"))
	keep := min(len(r.pw)-1, len(buf))
	out := buf[:len(buf)-keep]
	r.hold = append([]byte(nil), buf[len(buf)-keep:]...)
	if len(out) > 0 {
		if _, err := r.w.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Flush writes the held bytes.
func (r *redactWriter) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.w == nil || len(r.hold) == 0 {
		return nil
	}
	_, err := r.w.Write(r.hold)
	r.hold = nil
	return err
}

// headBuffer keeps the first max bytes written.
type headBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func (h *headBuffer) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if room := h.max - h.buf.Len(); room > 0 {
		h.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (h *headBuffer) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.buf.String()
}
