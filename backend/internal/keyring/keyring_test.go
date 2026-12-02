package keyring

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestUnlockGetLock(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	k := New(time.Hour, c.now)
	if _, err := k.Get(1); !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
	pw := []byte("secret")
	k.Unlock(1, pw)
	pw[0] = 'X' // caller buffer change must not leak in
	got, err := k.Get(1)
	if err != nil || string(got) != "secret" {
		t.Fatalf("get = %q %v", got, err)
	}
	st := k.State()
	if len(st) != 1 || st[0].AccountID != 1 || !st[0].ExpiresAt.Equal(c.now().Add(time.Hour)) {
		t.Fatalf("state = %+v", st)
	}
	k.Lock(1)
	if k.Has(1) {
		t.Fatal("still unlocked")
	}
}

func TestIdleExpiryAndTouch(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	k := New(10*time.Minute, c.now)
	k.Unlock(1, []byte("a"))
	k.Unlock(2, []byte("b"))
	c.add(6 * time.Minute)
	if _, err := k.Get(1); err != nil { // touch account 1
		t.Fatal(err)
	}
	c.add(6 * time.Minute) // account 2 idle 12 min, account 1 idle 6 min
	k.Expire()
	if k.Has(2) || !k.Has(1) {
		t.Fatalf("state = %+v", k.State())
	}
	if _, err := k.Get(2); !errors.Is(err, ErrLocked) {
		t.Fatal("2 should be locked")
	}
	k.SetIdle(time.Minute) // shorter idle applies at once
	if k.Has(1) {
		t.Fatal("1 should be expired after SetIdle")
	}
}

func TestWipe(t *testing.T) {
	k := New(time.Hour, nil)
	k.Unlock(1, []byte("secret"))
	k.mu.Lock()
	inner := k.entries[1].pw
	k.mu.Unlock()
	k.LockAll()
	if !bytes.Equal(inner, make([]byte, 6)) {
		t.Fatalf("not wiped: %q", inner)
	}
}

func TestBackgroundExpire(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	k := New(time.Minute, c.now)
	k.Unlock(1, []byte("a"))
	k.Start(5 * time.Millisecond)
	defer k.Close()
	c.add(2 * time.Minute)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		k.mu.Lock()
		n := len(k.entries)
		k.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("entry was not removed by the goroutine")
}
