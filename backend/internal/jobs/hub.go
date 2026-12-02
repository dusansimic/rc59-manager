package jobs

import (
	"context"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

// progressEvery is the minimum time between two progress events of one host.
const progressEvery = 250 * time.Millisecond

// Hub is the event hub of one job. It keeps the latest event of every host
// and sends events to the subscribers. Publish never blocks: a subscriber
// that reads slowly gets merged progress events, but it never misses a
// state transition.
type Hub struct {
	jobID int64
	now   func() time.Time

	mu       sync.Mutex
	latest   map[string]*rcmv1.JobEvent
	lastSent map[string]time.Time
	subs     map[*Sub]struct{}
	finished *rcmv1.JobFinished
}

// NewHub returns an empty hub. now may be nil.
func NewHub(jobID int64, now func() time.Time) *Hub {
	if now == nil {
		now = time.Now
	}
	return &Hub{
		jobID:    jobID,
		now:      now,
		latest:   map[string]*rcmv1.JobEvent{},
		lastSent: map[string]time.Time{},
		subs:     map[*Sub]struct{}{},
	}
}

// isProgress reports whether e only updates the byte counters of a running host.
func isProgress(prev, e *rcmv1.JobEvent) bool {
	return prev != nil &&
		prev.GetState() == rcmv1.JobHostState_JOB_HOST_STATE_RUNNING &&
		e.GetState() == rcmv1.JobHostState_JOB_HOST_STATE_RUNNING &&
		prev.GetMessage() == e.GetMessage()
}

// Publish records e as the latest event of its host and sends it to the
// subscribers. Progress events are sent at most 4 times per second per host
// (the latest one is always kept for snapshots).
func (h *Hub) Publish(e *rcmv1.JobEvent) {
	e.JobId = h.jobID
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finished != nil {
		return
	}
	prev := h.latest[e.GetHostname()]
	h.latest[e.GetHostname()] = e
	now := h.now()
	if isProgress(prev, e) && now.Sub(h.lastSent[e.GetHostname()]) < progressEvery {
		return
	}
	h.lastSent[e.GetHostname()] = now
	progress := isProgress(prev, e)
	for s := range h.subs {
		s.push(e, progress)
	}
}

// Finish sets the final job status. Subscribers get job_finished after all
// events they have not read yet.
func (h *Hub) Finish(status rcmv1.JobStatus, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finished != nil {
		return
	}
	h.finished = &rcmv1.JobFinished{Status: status, FinishedAt: timestamppb.New(at)}
	for s := range h.subs {
		s.finish(h.finished)
	}
}

// Subscribe returns the latest event of every host (sorted by host name) and
// a subscription for the events after them. When the job is already
// finished, sub is nil and fin is set.
func (h *Hub) Subscribe() (snapshot []*rcmv1.JobEvent, sub *Sub, fin *rcmv1.JobFinished) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.latest {
		snapshot = append(snapshot, proto.Clone(e).(*rcmv1.JobEvent))
	}
	slices.SortFunc(snapshot, func(a, b *rcmv1.JobEvent) int {
		switch {
		case a.GetHostname() < b.GetHostname():
			return -1
		case a.GetHostname() > b.GetHostname():
			return 1
		}
		return 0
	})
	if h.finished != nil {
		return snapshot, nil, h.finished
	}
	sub = &Sub{hub: h, notify: make(chan struct{}, 1), progress: map[string]*rcmv1.JobEvent{}}
	h.subs[sub] = struct{}{}
	return snapshot, sub, nil
}

// Sub is one subscription. All methods are safe for concurrent use.
type Sub struct {
	hub    *Hub
	notify chan struct{}

	mu       sync.Mutex
	queue    []*rcmv1.JobEvent          // transitions, in order
	progress map[string]*rcmv1.JobEvent // newest progress event per host
	order    []string                   // host order of progress
	fin      *rcmv1.JobFinished
}

func (s *Sub) wake() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Sub) push(e *rcmv1.JobEvent, progress bool) {
	s.mu.Lock()
	host := e.GetHostname()
	if progress {
		if _, ok := s.progress[host]; !ok {
			s.order = append(s.order, host)
		}
		s.progress[host] = e
	} else {
		// A transition replaces a progress event of the same host that was not read.
		if _, ok := s.progress[host]; ok {
			delete(s.progress, host)
			s.order = slices.DeleteFunc(s.order, func(x string) bool { return x == host })
		}
		s.queue = append(s.queue, e)
	}
	s.mu.Unlock()
	s.wake()
}

func (s *Sub) finish(f *rcmv1.JobFinished) {
	s.mu.Lock()
	s.fin = f
	s.mu.Unlock()
	s.wake()
}

// next returns the next item without blocking.
func (s *Sub) next() (ev *rcmv1.JobEvent, fin *rcmv1.JobFinished, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) > 0 {
		ev, s.queue = s.queue[0], s.queue[1:]
		return ev, nil, true
	}
	if len(s.order) > 0 {
		host := s.order[0]
		s.order = s.order[1:]
		ev = s.progress[host]
		delete(s.progress, host)
		return ev, nil, true
	}
	if s.fin != nil {
		return nil, s.fin, true
	}
	return nil, nil, false
}

// Next blocks until there is an event (ev set), the job is finished (fin
// set), or ctx is done (err set). After fin is returned the stream is over.
func (s *Sub) Next(ctx context.Context) (ev *rcmv1.JobEvent, fin *rcmv1.JobFinished, err error) {
	for {
		if e, f, ok := s.next(); ok {
			return e, f, nil
		}
		select {
		case <-s.notify:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
}

// Close removes the subscription.
func (s *Sub) Close() {
	s.hub.mu.Lock()
	delete(s.hub.subs, s)
	s.hub.mu.Unlock()
}
