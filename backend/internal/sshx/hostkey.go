package sshx

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

// StoredKey is a saved host key.
type StoredKey struct {
	Type        string // for example ssh-ed25519
	KeyB64      string // base64 of the wire format
	Fingerprint string // SHA256:...
}

// HostKeyStore saves host keys by endpoint ("addr:port").
type HostKeyStore interface {
	// Get returns nil, nil when the endpoint is unknown.
	Get(ctx context.Context, endpoint string) (*StoredKey, error)
	Save(ctx context.Context, endpoint string, k StoredKey) error
	// Touch updates last_seen.
	Touch(ctx context.Context, endpoint string) error
}

// Endpoint is the address and port of an SSH server.
type Endpoint struct {
	Host string
	Port int
}

// String returns "host:port" (IPv6 addresses get brackets).
func (e Endpoint) String() string { return net.JoinHostPort(e.Host, strconv.Itoa(e.Port)) }

// DBHostKeys keeps host keys in the known_hosts table.
type DBHostKeys struct{ Store *db.Store }

// Get implements HostKeyStore.
func (d DBHostKeys) Get(ctx context.Context, endpoint string) (*StoredKey, error) {
	var row sqlc.KnownHost
	err := d.Store.Read(ctx, func(q *sqlc.Queries) (err error) {
		row, err = q.GetKnownHost(ctx, endpoint)
		return err
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &StoredKey{Type: row.KeyType, KeyB64: row.KeyB64, Fingerprint: row.Fingerprint}, nil
}

// Save implements HostKeyStore.
func (d DBHostKeys) Save(ctx context.Context, endpoint string, k StoredKey) error {
	return d.Store.Write(ctx, func(q *sqlc.Queries) error {
		return q.InsertKnownHost(ctx, sqlc.InsertKnownHostParams{
			Endpoint: endpoint, KeyType: k.Type, KeyB64: k.KeyB64, Fingerprint: k.Fingerprint,
		})
	})
}

// Touch implements HostKeyStore.
func (d DBHostKeys) Touch(ctx context.Context, endpoint string) error {
	return d.Store.Write(ctx, func(q *sqlc.Queries) error { return q.TouchKnownHost(ctx, endpoint) })
}

// tofuCallback returns an ssh.HostKeyCallback with trust-on-first-use.
// onNew is called (may be nil) when a new key is saved.
func tofuCallback(ctx context.Context, store HostKeyStore, endpoint string, onNew func(endpoint, fingerprint string)) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		stored, err := store.Get(ctx, endpoint)
		if err != nil {
			return fmt.Errorf("read host key: %w", err)
		}
		if stored == nil {
			err := store.Save(ctx, endpoint, StoredKey{
				Type: key.Type(), KeyB64: base64.StdEncoding.EncodeToString(key.Marshal()), Fingerprint: fp,
			})
			if err != nil {
				return fmt.Errorf("save host key: %w", err)
			}
			if onNew != nil {
				onNew(endpoint, fp)
			}
			return nil
		}
		old, derr := base64.StdEncoding.DecodeString(stored.KeyB64)
		if derr == nil && bytes.Equal(old, key.Marshal()) {
			// A failed touch must not block the login.
			_ = store.Touch(ctx, endpoint)
			return nil
		}
		return &Error{
			Code:           CodeHostKeyChanged,
			Msg:            fmt.Sprintf("host key of %s changed (stored %s, now %s)", endpoint, stored.Fingerprint, fp),
			OldFingerprint: stored.Fingerprint,
			NewFingerprint: fp,
		}
	}
}

// hostKeyError extracts a HOST_KEY_CHANGED error from a handshake error.
func hostKeyError(err error) *Error {
	var e *Error
	if errors.As(err, &e) && e.Code == CodeHostKeyChanged {
		return e
	}
	return nil
}

// MemHostKeys is an in-memory HostKeyStore (tests, one-off tools).
type MemHostKeys struct {
	mu   sync.Mutex
	Keys map[string]StoredKey
}

// Get implements HostKeyStore.
func (m *MemHostKeys) Get(_ context.Context, endpoint string) (*StoredKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if k, ok := m.Keys[endpoint]; ok {
		return &k, nil
	}
	return nil, nil
}

// Save implements HostKeyStore.
func (m *MemHostKeys) Save(_ context.Context, endpoint string, k StoredKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Keys == nil {
		m.Keys = map[string]StoredKey{}
	}
	m.Keys[endpoint] = k
	return nil
}

// Touch implements HostKeyStore.
func (m *MemHostKeys) Touch(context.Context, string) error { return nil }
