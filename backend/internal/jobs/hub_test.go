package jobs

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func ev(host string, state rcmv1.JobHostState, msg string, done int64) *rcmv1.JobEvent {
	return &rcmv1.JobEvent{Hostname: host, State: state, Message: msg, BytesDone: done}
}

const (
	pending = rcmv1.JobHostState_JOB_HOST_STATE_PENDING
	running = rcmv1.JobHostState_JOB_HOST_STATE_RUNNING
	okState = rcmv1.JobHostState_JOB_HOST_STATE_OK
)

func drain(t *testing.T, s *Sub) (events []*rcmv1.JobEvent, fin *rcmv1.JobFinished) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for fin == nil {
		e, f, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("next: %v", err)
		}
		if e != nil {
			events = append(events, e)
		}
		fin = f
	}
	return events, fin
}

func TestHubSnapshotThenEvents(t *testing.T) {
	h := NewHub(7, nil)
	h.Publish(ev("b", pending, "", 0))
	h.Publish(ev("a", pending, "", 0))
	h.Publish(ev("a", running, "connecting", 0))

	snap, sub, fin := h.Subscribe()
	if fin != nil || sub == nil {
		t.Fatal("job is not finished")
	}
	defer sub.Close()
	if len(snap) != 2 || snap[0].Hostname != "a" || snap[0].State != running || snap[1].Hostname != "b" || snap[1].State != pending {
		t.Fatalf("snapshot = %v", snap)
	}
	if snap[0].JobId != 7 {
		t.Errorf("job id = %d", snap[0].JobId)
	}
	h.Publish(ev("a", okState, "done", 5))
	h.Finish(rcmv1.JobStatus_JOB_STATUS_DONE, time.Now())
	events, f := drain(t, sub)
	if len(events) != 1 || events[0].State != okState {
		t.Fatalf("events = %v", events)
	}
	if f.Status != rcmv1.JobStatus_JOB_STATUS_DONE {
		t.Errorf("status = %v", f.Status)
	}

	// A new subscriber of a finished job gets the snapshot and the end at once.
	snap, sub2, fin := h.Subscribe()
	if sub2 != nil || fin == nil || len(snap) != 2 || snap[0].State != okState {
		t.Fatalf("late subscribe: %v %v %v", snap, sub2, fin)
	}
}

func TestHubThrottleKeepsTransitions(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	h := NewHub(1, clock.now)
	_, sub, _ := h.Subscribe()
	defer sub.Close()

	h.Publish(ev("a", running, "connecting", 0))
	h.Publish(ev("a", running, "uploading", 0)) // phase change: not progress
	sent := 0
	for i := 1; i <= 100; i++ { // 100 progress events in 100 ms
		clock.add(time.Millisecond)
		h.Publish(ev("a", running, "uploading", int64(i)))
		sent++
	}
	clock.add(time.Second)
	h.Publish(ev("a", running, "uploading", 1000)) // after the pause: sent again
	h.Publish(ev("a", okState, "done", 1000))
	h.Finish(rcmv1.JobStatus_JOB_STATUS_DONE, clock.now())

	events, _ := drain(t, sub)
	var transitions, progress int
	for _, e := range events {
		if e.State == running && e.Message == "uploading" && e.BytesDone > 0 {
			progress++
		} else {
			transitions++
		}
	}
	if transitions != 3 { // connecting, uploading, ok
		t.Errorf("transitions = %d, events = %v", transitions, events)
	}
	// The sub merges progress per host, so at most one is left unread. The hub
	// itself sent only 2 of 101 (first + after the pause).
	if progress > 2 { // a progress event that was not read is replaced by the next transition
		t.Errorf("progress events = %d (of %d published)", progress, sent+1)
	}
	if last := events[len(events)-1]; last.State != okState {
		t.Errorf("last event = %v", last)
	}
	// The snapshot has the newest values even if events were throttled.
	snap, _, fin := h.Subscribe()
	if fin == nil || snap[0].BytesDone != 1000 {
		t.Errorf("snapshot = %v", snap)
	}
}

func TestHubSlowSubscriberDoesNotBlock(t *testing.T) {
	h := NewHub(1, nil)
	_, slow, _ := h.Subscribe()
	defer slow.Close()
	_, fast, _ := h.Subscribe()
	defer fast.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 200 {
			host := fmt.Sprintf("h%03d", i%20)
			h.Publish(ev(host, running, "a", 0))
			for b := range 100 {
				h.Publish(ev(host, running, "a", int64(b)))
			}
			h.Publish(ev(host, okState, "done", 1))
		}
		h.Finish(rcmv1.JobStatus_JOB_STATUS_DONE, time.Now())
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish is blocked by a subscriber that does not read")
	}
	// The slow one reads later and still sees every transition.
	events, fin := drain(t, slow)
	var ok int
	for _, e := range events {
		if e.State == okState {
			ok++
		}
	}
	if ok != 200 || fin == nil {
		t.Errorf("transitions seen = %d, fin = %v", ok, fin)
	}
	if len(events) > 200*3+20 { // transitions + at most one merged progress per host
		t.Errorf("events = %d, progress was not merged", len(events))
	}
	if _, f := drain(t, fast); f == nil {
		t.Error("fast subscriber got no end")
	}
}

func TestSubNextStopsOnContext(t *testing.T) {
	h := NewHub(1, nil)
	_, sub, _ := h.Subscribe()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := sub.Next(ctx); err == nil {
		t.Fatal("expected a context error")
	}
}
