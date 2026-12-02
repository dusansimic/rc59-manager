package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

// HostPos is a new host position. Nil Row/Col means unplaced.
type HostPos struct {
	HostID   int64
	Row, Col *int64
}

// Mark is a layout mark.
type Mark struct {
	Row, Col int64
	Kind     string
	Text     *string
}

// SaveLayout writes grid size, all host positions and all marks in one
// transaction. All hosts of the classroom are first set to unplaced, so hosts
// missing from positions become unplaced. On any error nothing changes.
func (s *Store) SaveLayout(ctx context.Context, classroomID, rows, cols int64, positions []HostPos, marks []Mark) error {
	return s.Tx(ctx, func(q *sqlc.Queries) error {
		n, err := q.UpdateClassroomGrid(ctx, sqlc.UpdateClassroomGridParams{GridRows: rows, GridCols: cols, ID: classroomID})
		if err != nil {
			return fmt.Errorf("update grid size: %w", err)
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		if err := q.ClearHostPositions(ctx, classroomID); err != nil {
			return fmt.Errorf("clear positions: %w", err)
		}
		for _, p := range positions {
			if p.Row == nil || p.Col == nil {
				continue
			}
			n, err := q.SetHostPosition(ctx, sqlc.SetHostPositionParams{
				GridRow: p.Row, GridCol: p.Col, ID: p.HostID, ClassroomID: classroomID,
			})
			if err != nil {
				return fmt.Errorf("set position of host %d: %w", p.HostID, err)
			}
			if n != 1 {
				return fmt.Errorf("host %d is not in classroom %d: %w", p.HostID, classroomID, sql.ErrNoRows)
			}
		}
		if err := q.DeleteMarks(ctx, classroomID); err != nil {
			return fmt.Errorf("delete marks: %w", err)
		}
		for _, m := range marks {
			if err := q.InsertMark(ctx, sqlc.InsertMarkParams{
				ClassroomID: classroomID, GridRow: m.Row, GridCol: m.Col, Kind: m.Kind, Text: m.Text,
			}); err != nil {
				return fmt.Errorf("insert mark: %w", err)
			}
		}
		return nil
	})
}
