// Package status probes the SSH port of the hosts of a classroom. A probe
// ticker runs only while at least one subscriber watches the classroom.
package status

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// DialTimeout is the TCP connect timeout of one probe.
	DialTimeout = 1500 * time.Millisecond
	// MaxParallel is the number of probes at the same time.
	MaxParallel = 32
)

// Prober probes the hosts and tells the subscribers about changes.
type Prober struct {
	store *db.Store
	// Dial opens a TCP connection to addr (host:port). It is a field for tests.
	Dial func(ctx context.Context, addr string) error
	// Interval returns the time between two rounds. It is a field for tests.
	Interval func(ctx context.Context) time.Duration

	mu      sync.Mutex
	rooms   map[int64]*room
	closed  bool
	wg      sync.WaitGroup
	rootCtx context.Context
	cancel  context.CancelFunc
}

// New returns a prober.
func New(store *db.Store) *Prober {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Prober{store: store, rooms: map[int64]*room{}, rootCtx: ctx, cancel: cancel}
	p.Dial = func(ctx context.Context, addr string) error {
		d := net.Dialer{Timeout: DialTimeout}
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return c.Close()
	}
	p.Interval = func(ctx context.Context) time.Duration {
		s, err := store.LoadSettings(ctx)
		if err != nil || s.StatusIntervalS < 1 {
			return 15 * time.Second
		}
		return time.Duration(s.StatusIntervalS) * time.Second
	}
	return p
}

// Close stops all tickers and waits for them.
func (p *Prober) Close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.cancel()
	p.wg.Wait()
}

type room struct {
	id     int64
	cancel context.CancelFunc
	done   chan struct{}

	mu    sync.Mutex
	state map[int64]*rcmv1.HostStatus
	subs  map[*Sub]struct{}
}

// Subscribe returns the known state of all hosts of the classroom (the hosts
// that were not probed yet are UNKNOWN) and a subscription for the changes.
// It starts the ticker when this is the first subscriber. The caller must
// call Close on the subscription. ErrNotFound is returned for an unknown classroom.
func (p *Prober) Subscribe(ctx context.Context, classroomID int64) ([]*rcmv1.HostStatus, *Sub, error) {
	hosts, err := p.hosts(ctx, classroomID)
	if err != nil {
		return nil, nil, err
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, nil, errors.New("prober is closed")
	}
	r := p.rooms[classroomID]
	var rctx context.Context
	created := r == nil
	if created {
		var cancel context.CancelFunc
		rctx, cancel = context.WithCancel(p.rootCtx)
		r = &room{id: classroomID, cancel: cancel, done: make(chan struct{}),
			state: map[int64]*rcmv1.HostStatus{}, subs: map[*Sub]struct{}{}}
		p.rooms[classroomID] = r
	}
	sub := &Sub{p: p, r: r, notify: make(chan struct{}, 1), pending: map[int64]*rcmv1.HostStatus{}}
	r.mu.Lock()
	r.subs[sub] = struct{}{}
	snap := make([]*rcmv1.HostStatus, 0, len(hosts))
	now := timestamppb.Now()
	for _, h := range hosts {
		if st, ok := r.state[h.ID]; ok {
			snap = append(snap, cloneStatus(st))
		} else {
			snap = append(snap, &rcmv1.HostStatus{HostId: h.ID, State: rcmv1.HostState_HOST_STATE_UNKNOWN, CheckedAt: now})
		}
	}
	r.mu.Unlock()
	// Start the ticker only after the new subscriber is registered, so the
	// first probe round cannot broadcast before the subscriber exists.
	if created {
		p.wg.Go(func() {
			defer close(r.done)
			p.loop(rctx, r)
		})
	}
	p.mu.Unlock()
	return snap, sub, nil
}

// ErrNotFound means the classroom does not exist.
var ErrNotFound = errors.New("classroom not found")

func (p *Prober) hosts(ctx context.Context, classroomID int64) ([]sqlc.Host, error) {
	var hosts []sqlc.Host
	err := p.store.Read(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetClassroom(ctx, classroomID); err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}
			return err
		}
		var err error
		hosts, err = q.ListHostsByClassroom(ctx, classroomID)
		return err
	})
	return hosts, err
}

func cloneStatus(s *rcmv1.HostStatus) *rcmv1.HostStatus {
	return &rcmv1.HostStatus{HostId: s.HostId, State: s.State, CheckedAt: s.CheckedAt}
}

// Watching reports how many subscribers watch the classroom (for tests).
func (p *Prober) Watching(classroomID int64) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.rooms[classroomID]; r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.subs)
	}
	return 0
}

func (p *Prober) loop(ctx context.Context, r *room) {
	for {
		p.round(ctx, r)
		t := time.NewTimer(p.Interval(ctx))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// round probes all hosts of the classroom once.
func (p *Prober) round(ctx context.Context, r *room) {
	hosts, err := p.hosts(ctx, r.id)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("status: read hosts", "classroom", r.id, "err", err)
		}
		return
	}
	type result struct {
		id    int64
		state rcmv1.HostState
		at    time.Time
	}
	results := make(chan result, len(hosts))
	sem := make(chan struct{}, MaxParallel)
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			ep := jobs.EndpointOf(h)
			state := rcmv1.HostState_HOST_STATE_ONLINE
			if err := p.Dial(ctx, net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port))); err != nil {
				if ctx.Err() != nil {
					return
				}
				state = rcmv1.HostState_HOST_STATE_OFFLINE
			}
			results <- result{h.ID, state, time.Now()}
		})
	}
	wg.Wait()
	close(results)
	if ctx.Err() != nil {
		return
	}

	present := map[int64]bool{}
	r.mu.Lock()
	defer r.mu.Unlock()
	var changes []*rcmv1.HostStatus
	for res := range results {
		present[res.id] = true
		old := r.state[res.id]
		st := &rcmv1.HostStatus{HostId: res.id, State: res.state, CheckedAt: timestamppb.New(res.at)}
		r.state[res.id] = st
		if old == nil || old.State != res.state {
			changes = append(changes, st)
		}
	}
	for id := range r.state {
		if !present[id] {
			delete(r.state, id) // the host is gone
		}
	}
	if len(changes) == 0 {
		return
	}
	slices.SortFunc(changes, func(a, b *rcmv1.HostStatus) int { return int(a.HostId - b.HostId) })
	for s := range r.subs {
		s.push(changes)
	}
}

// Sub is one subscription.
type Sub struct {
	p      *Prober
	r      *room
	notify chan struct{}

	mu      sync.Mutex
	pending map[int64]*rcmv1.HostStatus
}

func (s *Sub) push(changes []*rcmv1.HostStatus) {
	s.mu.Lock()
	for _, c := range changes {
		s.pending[c.HostId] = cloneStatus(c)
	}
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// Next blocks until there are changes (merged per host) or ctx is done.
func (s *Sub) Next(ctx context.Context) ([]*rcmv1.HostStatus, error) {
	for {
		s.mu.Lock()
		if len(s.pending) > 0 {
			out := make([]*rcmv1.HostStatus, 0, len(s.pending))
			for _, v := range s.pending {
				out = append(out, v)
			}
			clear(s.pending)
			s.mu.Unlock()
			slices.SortFunc(out, func(a, b *rcmv1.HostStatus) int { return int(a.HostId - b.HostId) })
			return out, nil
		}
		s.mu.Unlock()
		select {
		case <-s.notify:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Close removes the subscription. The ticker stops with the last one.
func (s *Sub) Close() {
	p := s.p
	p.mu.Lock()
	defer p.mu.Unlock()
	s.r.mu.Lock()
	delete(s.r.subs, s)
	empty := len(s.r.subs) == 0
	s.r.mu.Unlock()
	if empty {
		s.r.cancel()
		if p.rooms[s.r.id] == s.r {
			delete(p.rooms, s.r.id)
		}
	}
}
