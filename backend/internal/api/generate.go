package api

import (
	"fmt"
	"strings"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

// maxGenerate is the largest number of hosts one generate call may produce.
const maxGenerate = 1000

// maxGridSize is the largest grid side.
const maxGridSize = 30

// GenHost is one planned host.
type GenHost struct {
	Hostname string
	// Row and Col are set when the host will be placed on the grid.
	Row, Col *int32
	// Exists is true when the hostname is already in the classroom.
	Exists bool
}

// Cell is a grid position.
type Cell struct{ Row, Col int32 }

// PlanSequence plans hostnames prefix + from..to padded with zeros.
// Hosts are not placed. existing holds the hostnames already in the classroom.
func PlanSequence(sp *rcmv1.SequenceSpec, existing map[string]bool) ([]GenHost, error) {
	if sp == nil {
		return nil, fmt.Errorf("sequence is required")
	}
	if sp.GetFrom() < 0 || sp.GetTo() < sp.GetFrom() {
		return nil, fmt.Errorf("range must have 0 <= from <= to")
	}
	if sp.GetPad() < 0 || sp.GetPad() > 9 {
		return nil, fmt.Errorf("pad must be between 0 and 9")
	}
	if n := int64(sp.GetTo()) - int64(sp.GetFrom()) + 1; n > maxGenerate {
		return nil, fmt.Errorf("at most %d hosts can be generated at once", maxGenerate)
	}
	out := make([]GenHost, 0, sp.GetTo()-sp.GetFrom()+1)
	for n := sp.GetFrom(); n <= sp.GetTo(); n++ {
		name := fmt.Sprintf("%s%0*d", sp.GetPrefix(), int(sp.GetPad()), n)
		if !ValidHostname(name) {
			return nil, fmt.Errorf("hostname %q is not valid", name)
		}
		out = append(out, GenHost{Hostname: name, Exists: existing[name]})
	}
	return out, nil
}

// PlanRowCol plans hostnames prefix + row digit + col digit. A new host is
// placed at (row-row_from, col-col_from) unless that cell is in occupied (a
// host or mark is there). Existing hosts are skipped and never moved.
func PlanRowCol(sp *rcmv1.RowColSpec, existing map[string]bool, occupied map[Cell]bool) ([]GenHost, error) {
	if sp == nil {
		return nil, fmt.Errorf("row_col is required")
	}
	if sp.GetRowFrom() < 0 || sp.GetRowTo() > 9 || sp.GetRowTo() < sp.GetRowFrom() {
		return nil, fmt.Errorf("rows must be a range inside 0..9")
	}
	if sp.GetColFrom() < 0 || sp.GetColTo() > 9 || sp.GetColTo() < sp.GetColFrom() {
		return nil, fmt.Errorf("cols must be a range inside 0..9")
	}
	taken := make(map[Cell]bool, len(occupied))
	for c := range occupied {
		taken[c] = true
	}
	var out []GenHost
	for r := sp.GetRowFrom(); r <= sp.GetRowTo(); r++ {
		for c := sp.GetColFrom(); c <= sp.GetColTo(); c++ {
			name := fmt.Sprintf("%s%d%d", sp.GetPrefix(), r, c)
			if !ValidHostname(name) {
				return nil, fmt.Errorf("hostname %q is not valid", name)
			}
			h := GenHost{Hostname: name, Exists: existing[name]}
			if !h.Exists {
				cell := Cell{r - sp.GetRowFrom(), c - sp.GetColFrom()}
				if !taken[cell] {
					taken[cell] = true
					h.Row, h.Col = ptr(cell.Row), ptr(cell.Col)
				}
			}
			out = append(out, h)
		}
	}
	return out, nil
}

// GridFor returns the grid size needed to show all placed hosts: the
// current size, grown when needed (never above maxGridSize, never smaller).
func GridFor(hosts []GenHost, rows, cols int32) (int32, int32) {
	for _, h := range hosts {
		if h.Row != nil && *h.Row+1 > rows {
			rows = *h.Row + 1
		}
		if h.Col != nil && *h.Col+1 > cols {
			cols = *h.Col + 1
		}
	}
	return min(rows, maxGridSize), min(cols, maxGridSize)
}

// normalizePrefix trims blanks around a prefix.
func normalizePrefix(s string) string { return strings.TrimSpace(s) }
