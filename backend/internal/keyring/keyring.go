// Package keyring holds account passwords in memory only. Passwords are
// wiped on lock and after an idle time.
package keyring

import (
	"errors"
	"slices"
	"sync"
	"time"
)

// ErrLocked means no password is held for the account.
var ErrLocked = errors.New("keyring: account is locked")

// Clock gives the current time. Tests replace it.
type Clock func() time.Time

type entry struct {
	pw      []byte
	lastUse time.Time
}

// State is the lock state of one unlocked account.
type State struct {
	AccountID int64
	ExpiresAt time.Time
}

// Keyring is safe for concurrent use.
type Keyring struct {
	mu      sync.Mutex
	entries map[int64]*entry
	idle    time.Duration
	now     Clock

	stop chan struct{}
	done chan struct{}
}

// New makes a keyring with the given idle time. A nil clock means time.Now.
func New(idle time.Duration, now Clock) *Keyring {
	if now == nil {
		now = time.Now
	}
	return &Keyring{entries: map[int64]*entry{}, idle: idle, now: now}
}

// SetIdle changes the idle time. It applies to all held passwords.
func (k *Keyring) SetIdle(d time.Duration) {
	k.mu.Lock()
	k.idle = d
	k.mu.Unlock()
}

// Idle returns the idle time.
func (k *Keyring) Idle() time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.idle
}

// Unlock stores a copy of pw. An earlier password of the account is wiped.
func (k *Keyring) Unlock(accountID int64, pw []byte) {
	cp := slices.Clone(pw)
	k.mu.Lock()
	defer k.mu.Unlock()
	if old, ok := k.entries[accountID]; ok {
		wipe(old.pw)
	}
	k.entries[accountID] = &entry{pw: cp, lastUse: k.now()}
}

// Lock wipes the password of one account.
func (k *Keyring) Lock(accountID int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if e, ok := k.entries[accountID]; ok {
		wipe(e.pw)
		delete(k.entries, accountID)
	}
}

// LockAll wipes all passwords.
func (k *Keyring) LockAll() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for id, e := range k.entries {
		wipe(e.pw)
		delete(k.entries, id)
	}
}

// Get returns a copy of the password and resets the idle timer. The caller
// should wipe the copy (Wipe) when it is done. It returns ErrLocked when the
// account is locked or expired.
func (k *Keyring) Get(accountID int64) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.entries[accountID]
	if !ok {
		return nil, ErrLocked
	}
	now := k.now()
	if k.expired(e, now) {
		wipe(e.pw)
		delete(k.entries, accountID)
		return nil, ErrLocked
	}
	e.lastUse = now
	return slices.Clone(e.pw), nil
}

// Has reports whether the account is unlocked. It does not reset the timer.
func (k *Keyring) Has(accountID int64) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.entries[accountID]
	return ok && !k.expired(e, k.now())
}

// State lists the unlocked accounts (sorted by id) with their expiry time.
func (k *Keyring) State() []State {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	out := make([]State, 0, len(k.entries))
	for id, e := range k.entries {
		if k.expired(e, now) {
			continue
		}
		out = append(out, State{AccountID: id, ExpiresAt: e.lastUse.Add(k.idle)})
	}
	slices.SortFunc(out, func(a, b State) int {
		switch {
		case a.AccountID < b.AccountID:
			return -1
		case a.AccountID > b.AccountID:
			return 1
		}
		return 0
	})
	return out
}

func (k *Keyring) expired(e *entry, now time.Time) bool {
	return !now.Before(e.lastUse.Add(k.idle))
}

// Expire wipes all idle entries. The background goroutine calls it.
func (k *Keyring) Expire() {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	for id, e := range k.entries {
		if k.expired(e, now) {
			wipe(e.pw)
			delete(k.entries, id)
		}
	}
}

// Start runs the expiry check every interval (30 s in production) until
// Close. Calling Start twice does nothing.
func (k *Keyring) Start(interval time.Duration) {
	k.mu.Lock()
	if k.stop != nil {
		k.mu.Unlock()
		return
	}
	stop, done := make(chan struct{}), make(chan struct{})
	k.stop, k.done = stop, done
	k.mu.Unlock()
	go func() {
		defer close(done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				k.Expire()
			case <-stop:
				return
			}
		}
	}()
}

// Close stops the expiry goroutine and wipes all passwords.
func (k *Keyring) Close() {
	k.mu.Lock()
	stop, done := k.stop, k.done
	k.stop, k.done = nil, nil
	k.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
	k.LockAll()
}

// Wipe zeroes b.
func Wipe(b []byte) { wipe(b) }

func wipe(b []byte) { clear(b) }
