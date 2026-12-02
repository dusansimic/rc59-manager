package api

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

const (
	defaultGrid = 6
	defaultDest = "{home}/Desktop"
)

type classroomServer struct {
	store *db.Store
}

// ---- converters ----

func toHost(h sqlc.Host) *rcmv1.Host {
	return &rcmv1.Host{
		Id:          h.ID,
		ClassroomId: h.ClassroomID,
		Hostname:    h.Hostname,
		Address:     h.Address,
		Port:        int32(h.Port),
		Label:       h.Label,
		GridRow:     ptrConv[int64, int32](h.GridRow),
		GridCol:     ptrConv[int64, int32](h.GridCol),
		Enabled:     h.Enabled != 0,
	}
}

func markKindToDB(k rcmv1.MarkKind) (string, bool) {
	switch k {
	case rcmv1.MarkKind_MARK_KIND_TEACHER:
		return "teacher", true
	case rcmv1.MarkKind_MARK_KIND_AISLE:
		return "aisle", true
	case rcmv1.MarkKind_MARK_KIND_DOOR:
		return "door", true
	case rcmv1.MarkKind_MARK_KIND_LABEL:
		return "label", true
	}
	return "", false
}

func markKindFromDB(s string) rcmv1.MarkKind {
	switch s {
	case "teacher":
		return rcmv1.MarkKind_MARK_KIND_TEACHER
	case "aisle":
		return rcmv1.MarkKind_MARK_KIND_AISLE
	case "door":
		return rcmv1.MarkKind_MARK_KIND_DOOR
	case "label":
		return rcmv1.MarkKind_MARK_KIND_LABEL
	}
	return rcmv1.MarkKind_MARK_KIND_UNSPECIFIED
}

func toClassroom(c sqlc.Classroom, hostCount int, hosts []sqlc.Host, marks []sqlc.LayoutMark) *rcmv1.Classroom {
	out := &rcmv1.Classroom{
		Id:              c.ID,
		Name:            c.Name,
		GridRows:        int32(c.GridRows),
		GridCols:        int32(c.GridCols),
		ManageAccountId: c.ManageAccountID,
		TargetAccountId: c.TargetAccountID,
		DefaultDest:     c.DefaultDest,
		UpdatedAt:       parseTS(c.UpdatedAt),
		HostCount:       int32(hostCount),
	}
	for _, h := range hosts {
		out.Hosts = append(out.Hosts, toHost(h))
	}
	for _, m := range marks {
		text := ""
		if m.Text != nil {
			text = *m.Text
		}
		out.Marks = append(out.Marks, &rcmv1.LayoutMark{
			Row: int32(m.GridRow), Col: int32(m.GridCol), Kind: markKindFromDB(m.Kind), Text: text,
		})
	}
	return out
}

// loadClassroom reads a classroom with hosts and marks.
func loadClassroom(ctx context.Context, q *sqlc.Queries, id int64) (*rcmv1.Classroom, error) {
	c, err := q.GetClassroom(ctx, id)
	if err != nil {
		return nil, err
	}
	hosts, err := q.ListHostsByClassroom(ctx, id)
	if err != nil {
		return nil, err
	}
	marks, err := q.ListMarks(ctx, id)
	if err != nil {
		return nil, err
	}
	return toClassroom(c, len(hosts), hosts, marks), nil
}

func (s *classroomServer) readClassroom(ctx context.Context, op string, id int64) (*rcmv1.Classroom, error) {
	var out *rcmv1.Classroom
	err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		out, err = loadClassroom(ctx, q, id)
		return err
	})
	if db.IsNotFound(err) {
		return nil, notFound("classroom")
	}
	if err != nil {
		return nil, internalErr(ctx, op, err)
	}
	return out, nil
}

// ---- validation helpers ----

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return "", invalid("name must have 1 to 64 characters")
	}
	return s, nil
}

// checkAccount checks that an optional account id exists and has the role.
func checkAccount(ctx context.Context, q *sqlc.Queries, id *int64, role, what string) error {
	if id == nil {
		return nil
	}
	a, err := q.GetAccount(ctx, *id)
	if db.IsNotFound(err) {
		return invalid(what + " account does not exist")
	}
	if err != nil {
		return err
	}
	if a.Role != role {
		return invalid(what + " account must have role " + role)
	}
	return nil
}

func validPort(p int32) (int64, error) {
	if p == 0 {
		return 22, nil
	}
	if p < 1 || p > 65535 {
		return 0, invalid("port must be between 1 and 65535")
	}
	return int64(p), nil
}

func validAddress(p *string) (*string, error) {
	a := cleanOptional(p)
	if a != nil && !ValidAddress(*a) {
		return nil, invalid("address is not valid")
	}
	return a, nil
}

func validHostLabel(p *string) (*string, error) {
	l := cleanOptional(p)
	if l != nil && len(*l) > 32 {
		return nil, invalid("label must have at most 32 characters")
	}
	return l, nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// ---- classrooms ----

func (s *classroomServer) ListClassrooms(ctx context.Context, _ *connect.Request[rcmv1.ListClassroomsRequest]) (*connect.Response[rcmv1.ListClassroomsResponse], error) {
	var rows []sqlc.ListClassroomsRow
	if err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		rows, err = q.ListClassrooms(ctx)
		return err
	}); err != nil {
		return nil, internalErr(ctx, "ListClassrooms", err)
	}
	out := make([]*rcmv1.Classroom, 0, len(rows))
	for _, r := range rows {
		out = append(out, toClassroom(sqlc.Classroom{
			ID: r.ID, Name: r.Name, GridRows: r.GridRows, GridCols: r.GridCols,
			ManageAccountID: r.ManageAccountID, TargetAccountID: r.TargetAccountID,
			DefaultDest: r.DefaultDest, UpdatedAt: r.UpdatedAt,
		}, int(r.HostCount), nil, nil))
	}
	return connect.NewResponse(&rcmv1.ListClassroomsResponse{Classrooms: out}), nil
}

func (s *classroomServer) GetClassroom(ctx context.Context, req *connect.Request[rcmv1.GetClassroomRequest]) (*connect.Response[rcmv1.GetClassroomResponse], error) {
	c, err := s.readClassroom(ctx, "GetClassroom", req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.GetClassroomResponse{Classroom: c}), nil
}

func (s *classroomServer) CreateClassroom(ctx context.Context, req *connect.Request[rcmv1.CreateClassroomRequest]) (*connect.Response[rcmv1.CreateClassroomResponse], error) {
	m := req.Msg
	name, err := cleanName(m.GetName())
	if err != nil {
		return nil, err
	}
	rows, cols := m.GetGridRows(), m.GetGridCols()
	if rows == 0 {
		rows = defaultGrid
	}
	if cols == 0 {
		cols = defaultGrid
	}
	if rows < 1 || rows > maxGridSize || cols < 1 || cols > maxGridSize {
		return nil, invalid("grid size must be between 1 and 30")
	}
	dest := strings.TrimSpace(m.GetDefaultDest())
	if dest == "" {
		dest = defaultDest
	}
	var out *rcmv1.Classroom
	err = s.store.Tx(ctx, func(q *sqlc.Queries) error {
		if err := checkAccount(ctx, q, m.ManageAccountId, "manage", "manage"); err != nil {
			return err
		}
		if err := checkAccount(ctx, q, m.TargetAccountId, "target", "target"); err != nil {
			return err
		}
		c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{
			Name: name, GridRows: int64(rows), GridCols: int64(cols),
			ManageAccountID: m.ManageAccountId, TargetAccountID: m.TargetAccountId, DefaultDest: dest,
		})
		if err != nil {
			return err
		}
		out = toClassroom(c, 0, nil, nil)
		return nil
	})
	if err != nil {
		return nil, classroomWriteErr(ctx, "CreateClassroom", err)
	}
	return connect.NewResponse(&rcmv1.CreateClassroomResponse{Classroom: out}), nil
}

func classroomWriteErr(ctx context.Context, op string, err error) error {
	var ce *connect.Error
	switch {
	case asConnect(err, &ce):
		return ce
	case db.IsNotFound(err):
		return notFound("classroom")
	case db.IsUnique(err):
		return connect.NewError(connect.CodeAlreadyExists, errString("this name or hostname exists already"))
	case db.IsConstraint(err):
		return invalid("the data breaks a database rule")
	default:
		return internalErr(ctx, op, err)
	}
}

func asConnect(err error, target **connect.Error) bool {
	ce, ok := err.(*connect.Error) //nolint:errorlint // connect errors are returned unwrapped here
	if ok {
		*target = ce
	}
	return ok
}

func (s *classroomServer) UpdateClassroom(ctx context.Context, req *connect.Request[rcmv1.UpdateClassroomRequest]) (*connect.Response[rcmv1.UpdateClassroomResponse], error) {
	m := req.Msg
	name, err := cleanName(m.GetName())
	if err != nil {
		return nil, err
	}
	dest := strings.TrimSpace(m.GetDefaultDest())
	if dest == "" {
		dest = defaultDest
	}
	var out *rcmv1.Classroom
	err = s.store.Tx(ctx, func(q *sqlc.Queries) error {
		if err := checkAccount(ctx, q, m.ManageAccountId, "manage", "manage"); err != nil {
			return err
		}
		if err := checkAccount(ctx, q, m.TargetAccountId, "target", "target"); err != nil {
			return err
		}
		if _, err := q.UpdateClassroom(ctx, sqlc.UpdateClassroomParams{
			Name: name, ManageAccountID: m.ManageAccountId, TargetAccountID: m.TargetAccountId,
			DefaultDest: dest, ID: m.GetId(),
		}); err != nil {
			return err
		}
		out, err = loadClassroom(ctx, q, m.GetId())
		return err
	})
	if err != nil {
		return nil, classroomWriteErr(ctx, "UpdateClassroom", err)
	}
	return connect.NewResponse(&rcmv1.UpdateClassroomResponse{Classroom: out}), nil
}

func (s *classroomServer) DeleteClassroom(ctx context.Context, req *connect.Request[rcmv1.DeleteClassroomRequest]) (*connect.Response[rcmv1.DeleteClassroomResponse], error) {
	var n int64
	if err := s.store.Write(ctx, func(q *sqlc.Queries) (err error) {
		n, err = q.DeleteClassroom(ctx, req.Msg.GetId())
		return err
	}); err != nil {
		return nil, internalErr(ctx, "DeleteClassroom", err)
	}
	if n == 0 {
		return nil, notFound("classroom")
	}
	return connect.NewResponse(&rcmv1.DeleteClassroomResponse{}), nil
}

// ---- generator ----

func (s *classroomServer) GenerateHosts(ctx context.Context, req *connect.Request[rcmv1.GenerateHostsRequest]) (*connect.Response[rcmv1.GenerateHostsResponse], error) {
	m := req.Msg
	if m.GetMode() == nil {
		return nil, invalid("sequence or row_col is required")
	}
	resp := &rcmv1.GenerateHostsResponse{}

	// plan reads the current state with q and plans the hosts.
	plan := func(q *sqlc.Queries) (sqlc.Classroom, []GenHost, int32, int32, error) {
		c, err := q.GetClassroom(ctx, m.GetClassroomId())
		if err != nil {
			return c, nil, 0, 0, err
		}
		hosts, err := q.ListHostsByClassroom(ctx, c.ID)
		if err != nil {
			return c, nil, 0, 0, err
		}
		marks, err := q.ListMarks(ctx, c.ID)
		if err != nil {
			return c, nil, 0, 0, err
		}
		existing := make(map[string]bool, len(hosts))
		occupied := map[Cell]bool{}
		for _, h := range hosts {
			existing[h.Hostname] = true
			if h.GridRow != nil && h.GridCol != nil {
				occupied[Cell{int32(*h.GridRow), int32(*h.GridCol)}] = true
			}
		}
		for _, mk := range marks {
			occupied[Cell{int32(mk.GridRow), int32(mk.GridCol)}] = true
		}
		var planned []GenHost
		switch mode := m.GetMode().(type) {
		case *rcmv1.GenerateHostsRequest_Sequence:
			sp := mode.Sequence
			sp.Prefix = normalizePrefix(sp.GetPrefix())
			planned, err = PlanSequence(sp, existing)
		case *rcmv1.GenerateHostsRequest_RowCol:
			sp := mode.RowCol
			sp.Prefix = normalizePrefix(sp.GetPrefix())
			planned, err = PlanRowCol(sp, existing, occupied)
		}
		if err != nil {
			return c, nil, 0, 0, invalid(err.Error())
		}
		rows, cols := GridFor(planned, int32(c.GridRows), int32(c.GridCols))
		return c, planned, rows, cols, nil
	}

	fill := func(planned []GenHost) {
		for _, h := range planned {
			resp.Hosts = append(resp.Hosts, &rcmv1.GeneratedHost{Hostname: h.Hostname, Row: h.Row, Col: h.Col, Exists: h.Exists})
			if h.Exists {
				resp.Skipped++
			}
		}
	}

	if m.GetPreview() {
		err := s.store.Read(ctx, func(q *sqlc.Queries) error {
			_, planned, _, _, err := plan(q)
			fill(planned)
			return err
		})
		if err != nil {
			return nil, classroomWriteErr(ctx, "GenerateHosts", err)
		}
		return connect.NewResponse(resp), nil
	}

	err := s.store.Tx(ctx, func(q *sqlc.Queries) error {
		c, planned, rows, cols, err := plan(q)
		if err != nil {
			return err
		}
		fill(planned)
		if rows != int32(c.GridRows) || cols != int32(c.GridCols) {
			if _, err := q.UpdateClassroomGrid(ctx, sqlc.UpdateClassroomGridParams{GridRows: int64(rows), GridCols: int64(cols), ID: c.ID}); err != nil {
				return err
			}
		}
		for _, h := range planned {
			if h.Exists {
				continue
			}
			if _, err := q.CreateHost(ctx, sqlc.CreateHostParams{
				ClassroomID: c.ID, Hostname: h.Hostname, Port: 22, Enabled: 1,
				GridRow: ptrConv[int32, int64](h.Row), GridCol: ptrConv[int32, int64](h.Col),
			}); err != nil {
				return fmt.Errorf("create host %s: %w", h.Hostname, err)
			}
			resp.Created++
		}
		if resp.Created > 0 {
			if err := q.TouchClassroom(ctx, c.ID); err != nil {
				return err
			}
		}
		cl, err := loadClassroom(ctx, q, c.ID)
		resp.Classroom = cl
		return err
	})
	if err != nil {
		return nil, classroomWriteErr(ctx, "GenerateHosts", err)
	}
	return connect.NewResponse(resp), nil
}

// ---- hosts ----

func (s *classroomServer) CreateHost(ctx context.Context, req *connect.Request[rcmv1.CreateHostRequest]) (*connect.Response[rcmv1.CreateHostResponse], error) {
	m := req.Msg
	name := strings.TrimSpace(m.GetHostname())
	if !ValidHostname(name) {
		return nil, invalid("hostname is not valid")
	}
	addr, err := validAddress(m.Address)
	if err != nil {
		return nil, err
	}
	label, err := validHostLabel(m.Label)
	if err != nil {
		return nil, err
	}
	port, err := validPort(m.GetPort())
	if err != nil {
		return nil, err
	}
	var h sqlc.Host
	err = s.store.Tx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.GetClassroom(ctx, m.GetClassroomId()); err != nil {
			return err
		}
		h, err = q.CreateHost(ctx, sqlc.CreateHostParams{
			ClassroomID: m.GetClassroomId(), Hostname: name, Address: addr, Port: port,
			Label: label, Enabled: boolInt(m.GetEnabled()),
		})
		if err != nil {
			return err
		}
		return q.TouchClassroom(ctx, m.GetClassroomId())
	})
	if err != nil {
		return nil, classroomWriteErr(ctx, "CreateHost", err)
	}
	return connect.NewResponse(&rcmv1.CreateHostResponse{Host: toHost(h)}), nil
}

func (s *classroomServer) UpdateHost(ctx context.Context, req *connect.Request[rcmv1.UpdateHostRequest]) (*connect.Response[rcmv1.UpdateHostResponse], error) {
	m := req.Msg
	name := strings.TrimSpace(m.GetHostname())
	if !ValidHostname(name) {
		return nil, invalid("hostname is not valid")
	}
	addr, err := validAddress(m.Address)
	if err != nil {
		return nil, err
	}
	label, err := validHostLabel(m.Label)
	if err != nil {
		return nil, err
	}
	port, err := validPort(m.GetPort())
	if err != nil {
		return nil, err
	}
	var h sqlc.Host
	err = s.store.Tx(ctx, func(q *sqlc.Queries) error {
		h, err = q.UpdateHost(ctx, sqlc.UpdateHostParams{
			Hostname: name, Address: addr, Port: port, Label: label,
			Enabled: boolInt(m.GetEnabled()), ID: m.GetId(),
		})
		if err != nil {
			return err
		}
		return q.TouchClassroom(ctx, h.ClassroomID)
	})
	if err != nil {
		if db.IsNotFound(err) {
			return nil, notFound("host")
		}
		return nil, classroomWriteErr(ctx, "UpdateHost", err)
	}
	return connect.NewResponse(&rcmv1.UpdateHostResponse{Host: toHost(h)}), nil
}

func (s *classroomServer) DeleteHosts(ctx context.Context, req *connect.Request[rcmv1.DeleteHostsRequest]) (*connect.Response[rcmv1.DeleteHostsResponse], error) {
	m := req.Msg
	if len(m.GetHostIds()) == 0 {
		return connect.NewResponse(&rcmv1.DeleteHostsResponse{}), nil
	}
	var n int64
	err := s.store.Tx(ctx, func(q *sqlc.Queries) (err error) {
		n, err = q.DeleteHostsByIDs(ctx, sqlc.DeleteHostsByIDsParams{ClassroomID: m.GetClassroomId(), Ids: m.GetHostIds()})
		if err != nil || n == 0 {
			return err
		}
		return q.TouchClassroom(ctx, m.GetClassroomId())
	})
	if err != nil {
		return nil, internalErr(ctx, "DeleteHosts", err)
	}
	return connect.NewResponse(&rcmv1.DeleteHostsResponse{Deleted: int32(n)}), nil
}

// ---- layout ----

// validateLayout checks bounds, duplicates and overlaps, and returns the DB values.
func validateLayout(m *rcmv1.SaveLayoutRequest) ([]db.HostPos, []db.Mark, error) {
	rows, cols := m.GetRows(), m.GetCols()
	if rows < 1 || rows > maxGridSize || cols < 1 || cols > maxGridSize {
		return nil, nil, invalid("grid size must be between 1 and 30")
	}
	inGrid := func(r, c int32) bool { return r >= 0 && r < rows && c >= 0 && c < cols }
	used := map[Cell]string{}
	seenHost := map[int64]bool{}
	pos := make([]db.HostPos, 0, len(m.GetPositions()))
	for _, p := range m.GetPositions() {
		if seenHost[p.GetHostId()] {
			return nil, nil, invalid(fmt.Sprintf("host %d is listed twice", p.GetHostId()))
		}
		seenHost[p.GetHostId()] = true
		if (p.Row == nil) != (p.Col == nil) {
			return nil, nil, invalid(fmt.Sprintf("host %d needs both row and col or none", p.GetHostId()))
		}
		if p.Row != nil {
			if !inGrid(*p.Row, *p.Col) {
				return nil, nil, invalid(fmt.Sprintf("host %d is outside the grid", p.GetHostId()))
			}
			cell := Cell{*p.Row, *p.Col}
			if used[cell] != "" {
				return nil, nil, invalid(fmt.Sprintf("cell (%d,%d) is used twice", cell.Row, cell.Col))
			}
			used[cell] = "host"
		}
		pos = append(pos, db.HostPos{HostID: p.GetHostId(), Row: ptrConv[int32, int64](p.Row), Col: ptrConv[int32, int64](p.Col)})
	}
	marks := make([]db.Mark, 0, len(m.GetMarks()))
	for _, mk := range m.GetMarks() {
		kind, ok := markKindToDB(mk.GetKind())
		if !ok {
			return nil, nil, invalid("mark kind is not valid")
		}
		if !inGrid(mk.GetRow(), mk.GetCol()) {
			return nil, nil, invalid("mark is outside the grid")
		}
		cell := Cell{mk.GetRow(), mk.GetCol()}
		if used[cell] != "" {
			return nil, nil, invalid(fmt.Sprintf("cell (%d,%d) is used twice", cell.Row, cell.Col))
		}
		used[cell] = "mark"
		text := strings.TrimSpace(mk.GetText())
		if len(text) > 100 {
			return nil, nil, invalid("mark text must have at most 100 characters")
		}
		var tp *string
		if text != "" {
			tp = &text
		}
		marks = append(marks, db.Mark{Row: int64(mk.GetRow()), Col: int64(mk.GetCol()), Kind: kind, Text: tp})
	}
	return pos, marks, nil
}

func (s *classroomServer) SaveLayout(ctx context.Context, req *connect.Request[rcmv1.SaveLayoutRequest]) (*connect.Response[rcmv1.SaveLayoutResponse], error) {
	m := req.Msg
	pos, marks, err := validateLayout(m)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveLayout(ctx, m.GetClassroomId(), int64(m.GetRows()), int64(m.GetCols()), pos, marks); err != nil {
		if db.IsNotFound(err) {
			if strings.Contains(err.Error(), "host") {
				return nil, invalid("a host is not in this classroom")
			}
			return nil, notFound("classroom")
		}
		return nil, classroomWriteErr(ctx, "SaveLayout", err)
	}
	c, err := s.readClassroom(ctx, "SaveLayout", m.GetClassroomId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.SaveLayoutResponse{Classroom: c}), nil
}
