package status_test

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/status"
)

func setup(t *testing.T, ports ...int) (*db.Store, int64, []int64) {
	t.Helper()
	ctx := context.Background()
	store, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var room int64
	var ids []int64
	err = store.Tx(ctx, func(q *sqlc.Queries) error {
		c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{Name: "RC1", GridRows: 3, GridCols: 3, DefaultDest: "{home}"})
		if err != nil {
			return err
		}
		room = c.ID
		for i, p := range ports {
			addr := "127.0.0.1"
			h, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: c.ID, Hostname: "h" + string(rune('a'+i)), Address: &addr, Port: int64(p), Enabled: 1})
			if err != nil {
				return err
			}
			ids = append(ids, h.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, room, ids
}

func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func next(t *testing.T, s *status.Sub) []*rcmv1.HostStatus {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := s.Next(ctx)
	if err != nil {
		t.Fatalf("waiting for a change: %v", err)
	}
	return c
}

func TestOnlineToOffline(t *testing.T) {
	ln1, p1 := listen(t)
	_, p2 := listen(t)
	// a port that nobody listens on
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	p3 := dead.Addr().(*net.TCPAddr).Port
	_ = dead.Close()

	store, room, ids := setup(t, p1, p2, p3)
	pr := status.New(store)
	t.Cleanup(pr.Close)
	pr.Interval = func(context.Context) time.Duration { return 30 * time.Millisecond }

	snap, sub, err := pr.Subscribe(context.Background(), room)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if len(snap) != 3 {
		t.Fatalf("snapshot = %v", snap)
	}
	for _, s := range snap {
		if s.State != rcmv1.HostState_HOST_STATE_UNKNOWN {
			t.Errorf("snapshot state = %v, want UNKNOWN", s.State)
		}
	}
	// First round: all three are changes from UNKNOWN (merged).
	got := map[int64]rcmv1.HostState{}
	for len(got) < 3 {
		for _, c := range next(t, sub) {
			got[c.HostId] = c.State
		}
	}
	if got[ids[0]] != rcmv1.HostState_HOST_STATE_ONLINE || got[ids[1]] != rcmv1.HostState_HOST_STATE_ONLINE || got[ids[2]] != rcmv1.HostState_HOST_STATE_OFFLINE {
		t.Fatalf("first round = %v", got)
	}

	// No change, no message.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	if c, err := sub.Next(ctx); err == nil {
		t.Fatalf("unexpected change: %v", c)
	}
	cancel()

	_ = ln1.Close()
	c := next(t, sub)
	if len(c) != 1 || c[0].HostId != ids[0] || c[0].State != rcmv1.HostState_HOST_STATE_OFFLINE || c[0].CheckedAt == nil {
		t.Fatalf("change = %v", c)
	}

	// A second subscriber gets the known state at once.
	snap2, sub2, err := pr.Subscribe(context.Background(), room)
	if err != nil {
		t.Fatal(err)
	}
	defer sub2.Close()
	for _, s := range snap2 {
		want := rcmv1.HostState_HOST_STATE_OFFLINE
		if s.HostId == ids[1] {
			want = rcmv1.HostState_HOST_STATE_ONLINE
		}
		if s.State != want {
			t.Errorf("snapshot 2: host %d = %v", s.HostId, s.State)
		}
	}
}

func waitFor(t *testing.T, cond func() bool, format string, args ...any) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf(format, args...)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTickerStopsWithLastSubscriber(t *testing.T) {
	_, p := listen(t)
	store, room, _ := setup(t, p)
	pr := status.New(store)
	t.Cleanup(pr.Close)
	var dials atomic.Int32
	pr.Dial = func(context.Context, string) error { dials.Add(1); return nil }
	pr.Interval = func(context.Context) time.Duration { return 10 * time.Millisecond }

	if dials.Load() != 0 {
		t.Fatal("probe without a subscriber")
	}
	_, a, err := pr.Subscribe(context.Background(), room)
	if err != nil {
		t.Fatal(err)
	}
	_, b, _ := pr.Subscribe(context.Background(), room)
	next(t, a)
	done := status.TickerDone(pr, room)
	if done == nil {
		t.Fatal("no ticker runs")
	}
	waitFor(t, func() bool { return dials.Load() >= 3 }, "ticker does not run: fewer than 3 dials")

	a.Close()
	if pr.Watching(room) != 1 {
		t.Errorf("watching = %d", pr.Watching(room))
	}
	if status.TickerDone(pr, room) != done {
		t.Fatal("ticker changed with one subscriber left")
	}
	select {
	case <-done:
		t.Fatal("ticker stopped with one subscriber left")
	default:
	}
	before := dials.Load()
	waitFor(t, func() bool { return dials.Load() > before }, "ticker stopped with one subscriber left")

	b.Close()
	if pr.Watching(room) != 0 {
		t.Errorf("watching = %d", pr.Watching(room))
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ticker still runs")
	}
	// A round waits for its dial goroutines, so all rounds are finished now.
	stopped := dials.Load()
	if status.TickerDone(pr, room) != nil {
		t.Error("room still registered after ticker exit")
	}
	if dials.Load() != stopped {
		t.Errorf("ticker still runs: %d -> %d", stopped, dials.Load())
	}
}

func TestUnknownClassroom(t *testing.T) {
	store, _, _ := setup(t)
	pr := status.New(store)
	t.Cleanup(pr.Close)
	if _, _, err := pr.Subscribe(context.Background(), 999); !errors.Is(err, status.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestMaxParallelDials(t *testing.T) {
	ports := make([]int, 70)
	for i := range ports {
		ports[i] = 1000 + i
	}
	store, room, _ := setup(t, ports...)
	pr := status.New(store)
	t.Cleanup(pr.Close)
	var cur, peak atomic.Int32
	pr.Dial = func(ctx context.Context, _ string) error {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		cur.Add(-1)
		return nil
	}
	pr.Interval = func(context.Context) time.Duration { return time.Hour }
	_, sub, err := pr.Subscribe(context.Background(), room)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	seen := 0
	for seen < 70 {
		seen += len(next(t, sub))
	}
	if peak.Load() > status.MaxParallel {
		t.Errorf("peak = %d", peak.Load())
	}
}
