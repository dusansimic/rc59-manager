package jobs

import (
	"bytes"
	"sync"

	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

// capBuffer keeps the first max bytes written to it.
type capBuffer struct {
	mu        sync.Mutex
	max       int
	buf       bytes.Buffer
	truncated bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	room := c.max - c.buf.Len()
	if room < len(p) {
		c.truncated = true
	}
	if room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// text returns the content with the password replaced by ***.
func (c *capBuffer) text(pw []byte) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := string(sshx.Redact(c.buf.Bytes(), pw))
	if c.truncated {
		s += "\n[output truncated]\n"
	}
	return s
}
