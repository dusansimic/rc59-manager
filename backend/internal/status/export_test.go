package status

// TickerDone returns the channel that is closed when the ticker of the
// classroom exits, or nil when no ticker runs.
func TickerDone(p *Prober, classroomID int64) <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.rooms[classroomID]; r != nil {
		return r.done
	}
	return nil
}
