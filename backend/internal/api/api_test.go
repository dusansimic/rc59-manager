package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/dusansimic/rc59-manager/backend/internal/api"
	"github.com/dusansimic/rc59-manager/backend/internal/db"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1/rcmv1connect"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
)

type env struct {
	acc  rcmv1connect.AccountServiceClient
	cls  rcmv1connect.ClassroomServiceClient
	set  rcmv1connect.SettingsServiceClient
	jobs rcmv1connect.JobServiceClient
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	srv := httptest.NewServer(api.New(s, keyring.New(time.Hour, nil)))
	t.Cleanup(srv.Close)
	return &env{
		acc:  rcmv1connect.NewAccountServiceClient(http.DefaultClient, srv.URL),
		cls:  rcmv1connect.NewClassroomServiceClient(http.DefaultClient, srv.URL),
		set:  rcmv1connect.NewSettingsServiceClient(http.DefaultClient, srv.URL),
		jobs: rcmv1connect.NewJobServiceClient(http.DefaultClient, srv.URL),
	}
}

func code(err error) connect.Code { return connect.CodeOf(err) }

func TestAccounts(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	r, err := e.acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "Teacher", Username: "teacher", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE}))
	if err != nil {
		t.Fatal(err)
	}
	id := r.Msg.Account.Id
	if _, err := e.acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "Teacher", Username: "x", Role: rcmv1.AccountRole_ACCOUNT_ROLE_TARGET})); code(err) != connect.CodeAlreadyExists {
		t.Errorf("duplicate label: %v", err)
	}
	if _, err := e.acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "Bad", Username: "a b", Role: rcmv1.AccountRole_ACCOUNT_ROLE_TARGET})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("bad username: %v", err)
	}
	if _, err := e.acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "NoRole", Username: "x"})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("no role: %v", err)
	}
	u, err := e.acc.UpdateAccount(ctx, connect.NewRequest(&rcmv1.UpdateAccountRequest{Id: id, Label: "Teacher 2", Username: "teacher", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE}))
	if err != nil || u.Msg.Account.Label != "Teacher 2" {
		t.Fatalf("update: %v %v", u, err)
	}
	if _, err := e.acc.UpdateAccount(ctx, connect.NewRequest(&rcmv1.UpdateAccountRequest{Id: 999, Label: "x", Username: "x", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE})); code(err) != connect.CodeNotFound {
		t.Errorf("update missing: %v", err)
	}
	l, _ := e.acc.ListAccounts(ctx, connect.NewRequest(&rcmv1.ListAccountsRequest{}))
	if len(l.Msg.Accounts) != 1 {
		t.Errorf("list = %d", len(l.Msg.Accounts))
	}
	if _, err := e.acc.DeleteAccount(ctx, connect.NewRequest(&rcmv1.DeleteAccountRequest{Id: id})); err != nil {
		t.Fatal(err)
	}
	if _, err := e.acc.DeleteAccount(ctx, connect.NewRequest(&rcmv1.DeleteAccountRequest{Id: id})); code(err) != connect.CodeNotFound {
		t.Errorf("delete twice: %v", err)
	}
}

func createClassroom(t *testing.T, e *env, name string) *rcmv1.Classroom {
	t.Helper()
	r, err := e.cls.CreateClassroom(context.Background(), connect.NewRequest(&rcmv1.CreateClassroomRequest{Name: name}))
	if err != nil {
		t.Fatal(err)
	}
	return r.Msg.Classroom
}

func TestClassroomCRUD(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	c := createClassroom(t, e, "RC1")
	if c.GridRows != 6 || c.GridCols != 6 || c.DefaultDest != "{home}/Desktop" {
		t.Errorf("defaults wrong: %+v", c)
	}
	if _, err := e.cls.CreateClassroom(ctx, connect.NewRequest(&rcmv1.CreateClassroomRequest{Name: "RC1"})); code(err) != connect.CodeAlreadyExists {
		t.Errorf("dup: %v", err)
	}
	if _, err := e.cls.CreateClassroom(ctx, connect.NewRequest(&rcmv1.CreateClassroomRequest{Name: "Big", GridRows: 31})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("big grid: %v", err)
	}
	// Account role check.
	tgt, _ := e.acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "S", Username: "student", Role: rcmv1.AccountRole_ACCOUNT_ROLE_TARGET}))
	id := tgt.Msg.Account.Id
	if _, err := e.cls.UpdateClassroom(ctx, connect.NewRequest(&rcmv1.UpdateClassroomRequest{Id: c.Id, Name: "RC1", ManageAccountId: &id})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("target account as manage: %v", err)
	}
	u, err := e.cls.UpdateClassroom(ctx, connect.NewRequest(&rcmv1.UpdateClassroomRequest{Id: c.Id, Name: "RC1b", TargetAccountId: &id, DefaultDest: "{home}/x"}))
	if err != nil || u.Msg.Classroom.Name != "RC1b" || *u.Msg.Classroom.TargetAccountId != id {
		t.Fatalf("update: %v %v", u, err)
	}
	if _, err := e.cls.GetClassroom(ctx, connect.NewRequest(&rcmv1.GetClassroomRequest{Id: 999})); code(err) != connect.CodeNotFound {
		t.Errorf("get missing: %v", err)
	}
	if _, err := e.cls.DeleteClassroom(ctx, connect.NewRequest(&rcmv1.DeleteClassroomRequest{Id: c.Id})); err != nil {
		t.Fatal(err)
	}
}

func TestHosts(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	c := createClassroom(t, e, "RC1")
	addr := " 10.0.0.5 "
	h, err := e.cls.CreateHost(ctx, connect.NewRequest(&rcmv1.CreateHostRequest{ClassroomId: c.Id, Hostname: "rc101", Address: &addr, Enabled: true}))
	if err != nil {
		t.Fatal(err)
	}
	if h.Msg.Host.Port != 22 || *h.Msg.Host.Address != "10.0.0.5" || !h.Msg.Host.Enabled {
		t.Errorf("host = %+v", h.Msg.Host)
	}
	for _, bad := range []*rcmv1.CreateHostRequest{
		{ClassroomId: c.Id, Hostname: "rc101"},              // duplicate
		{ClassroomId: c.Id, Hostname: "bad name"},           // invalid
		{ClassroomId: c.Id, Hostname: "rc102", Port: 70000}, // port
		{ClassroomId: 999, Hostname: "rc102"},               // classroom
	} {
		if _, err := e.cls.CreateHost(ctx, connect.NewRequest(bad)); err == nil {
			t.Errorf("want error for %+v", bad)
		}
	}
	u, err := e.cls.UpdateHost(ctx, connect.NewRequest(&rcmv1.UpdateHostRequest{Id: h.Msg.Host.Id, Hostname: "rc111", Port: 2222, Enabled: false}))
	if err != nil || u.Msg.Host.Port != 2222 || u.Msg.Host.Enabled || u.Msg.Host.Address != nil {
		t.Fatalf("update: %+v %v", u, err)
	}
	d, err := e.cls.DeleteHosts(ctx, connect.NewRequest(&rcmv1.DeleteHostsRequest{ClassroomId: c.Id, HostIds: []int64{h.Msg.Host.Id, 12345}}))
	if err != nil || d.Msg.Deleted != 1 {
		t.Fatalf("delete: %+v %v", d, err)
	}
}

func gen(t *testing.T, e *env, req *rcmv1.GenerateHostsRequest) *rcmv1.GenerateHostsResponse {
	t.Helper()
	r, err := e.cls.GenerateHosts(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return r.Msg
}

func TestGenerateHostsSequence(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	c := createClassroom(t, e, "RC1")
	_, _ = e.cls.CreateHost(ctx, connect.NewRequest(&rcmv1.CreateHostRequest{ClassroomId: c.Id, Hostname: "rc102", Enabled: true}))
	mk := func(preview bool) *rcmv1.GenerateHostsRequest {
		return &rcmv1.GenerateHostsRequest{ClassroomId: c.Id, Preview: preview, Mode: &rcmv1.GenerateHostsRequest_Sequence{Sequence: &rcmv1.SequenceSpec{Prefix: "rc1", From: 1, To: 3, Pad: 2}}}
	}
	p := gen(t, e, mk(true))
	if len(p.Hosts) != 3 || p.Skipped != 1 || p.Created != 0 || !p.Hosts[1].Exists || p.Classroom != nil {
		t.Errorf("preview = %+v", p)
	}
	g, _ := e.cls.GetClassroom(ctx, connect.NewRequest(&rcmv1.GetClassroomRequest{Id: c.Id}))
	if len(g.Msg.Classroom.Hosts) != 1 {
		t.Fatalf("preview wrote data: %d hosts", len(g.Msg.Classroom.Hosts))
	}
	r := gen(t, e, mk(false))
	if r.Created != 2 || r.Skipped != 1 || len(r.Classroom.Hosts) != 3 {
		t.Errorf("create = created %d skipped %d hosts %d", r.Created, r.Skipped, len(r.Classroom.Hosts))
	}
	again := gen(t, e, mk(false))
	if again.Created != 0 || again.Skipped != 3 {
		t.Errorf("second run = %+v", again)
	}
}

func TestGenerateHostsRowColGrowsGrid(t *testing.T) {
	e := newEnv(t)
	r, err := e.cls.CreateClassroom(context.Background(), connect.NewRequest(&rcmv1.CreateClassroomRequest{Name: "Small", GridRows: 2, GridCols: 2}))
	if err != nil {
		t.Fatal(err)
	}
	c := r.Msg.Classroom
	resp := gen(t, e, &rcmv1.GenerateHostsRequest{ClassroomId: c.Id, Mode: &rcmv1.GenerateHostsRequest_RowCol{
		RowCol: &rcmv1.RowColSpec{Prefix: "rc1", RowFrom: 1, RowTo: 5, ColFrom: 1, ColTo: 6},
	}})
	if resp.Created != 30 {
		t.Fatalf("created %d", resp.Created)
	}
	cl := resp.Classroom
	if cl.GridRows != 5 || cl.GridCols != 6 {
		t.Errorf("grid = %dx%d, want 5x6", cl.GridRows, cl.GridCols)
	}
	for _, h := range cl.Hosts {
		if h.GridRow == nil || h.GridCol == nil {
			t.Fatalf("%s not placed", h.Hostname)
		}
		if h.Hostname == "rc135" && (*h.GridRow != 2 || *h.GridCol != 4) {
			t.Errorf("rc135 at %d,%d want 2,4", *h.GridRow, *h.GridCol)
		}
	}
	if _, err := e.cls.GenerateHosts(context.Background(), connect.NewRequest(&rcmv1.GenerateHostsRequest{ClassroomId: c.Id})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("no mode: %v", err)
	}
	if _, err := e.cls.GenerateHosts(context.Background(), connect.NewRequest(&rcmv1.GenerateHostsRequest{ClassroomId: 999, Mode: &rcmv1.GenerateHostsRequest_Sequence{Sequence: &rcmv1.SequenceSpec{Prefix: "a", From: 1, To: 2}}})); code(err) != connect.CodeNotFound {
		t.Errorf("missing classroom: %v", err)
	}
}

func i32(v int32) *int32 { return &v }

func TestSaveLayout(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	c := createClassroom(t, e, "RC1")
	g := gen(t, e, &rcmv1.GenerateHostsRequest{ClassroomId: c.Id, Mode: &rcmv1.GenerateHostsRequest_Sequence{Sequence: &rcmv1.SequenceSpec{Prefix: "rc", From: 1, To: 3, Pad: 2}}})
	ids := []int64{}
	for _, h := range g.Classroom.Hosts {
		ids = append(ids, h.Id)
	}
	save := func(req *rcmv1.SaveLayoutRequest) (*rcmv1.Classroom, error) {
		req.ClassroomId = c.Id
		r, err := e.cls.SaveLayout(ctx, connect.NewRequest(req))
		if err != nil {
			return nil, err
		}
		return r.Msg.Classroom, nil
	}
	cl, err := save(&rcmv1.SaveLayoutRequest{Rows: 4, Cols: 4,
		Positions: []*rcmv1.HostPosition{{HostId: ids[0], Row: i32(0), Col: i32(0)}, {HostId: ids[1], Row: i32(1), Col: i32(1)}, {HostId: ids[2]}},
		Marks:     []*rcmv1.LayoutMark{{Row: 3, Col: 3, Kind: rcmv1.MarkKind_MARK_KIND_TEACHER, Text: " desk "}}})
	if err != nil {
		t.Fatal(err)
	}
	if cl.GridRows != 4 || len(cl.Marks) != 1 || cl.Marks[0].Text != "desk" {
		t.Errorf("classroom = %+v", cl)
	}
	bad := map[string]*rcmv1.SaveLayoutRequest{
		"same cell":     {Rows: 4, Cols: 4, Positions: []*rcmv1.HostPosition{{HostId: ids[0], Row: i32(0), Col: i32(0)}, {HostId: ids[1], Row: i32(0), Col: i32(0)}}},
		"outside":       {Rows: 2, Cols: 2, Positions: []*rcmv1.HostPosition{{HostId: ids[0], Row: i32(2), Col: i32(0)}}},
		"half position": {Rows: 4, Cols: 4, Positions: []*rcmv1.HostPosition{{HostId: ids[0], Row: i32(0)}}},
		"dup host":      {Rows: 4, Cols: 4, Positions: []*rcmv1.HostPosition{{HostId: ids[0]}, {HostId: ids[0]}}},
		"mark on host":  {Rows: 4, Cols: 4, Positions: []*rcmv1.HostPosition{{HostId: ids[0], Row: i32(1), Col: i32(1)}}, Marks: []*rcmv1.LayoutMark{{Row: 1, Col: 1, Kind: rcmv1.MarkKind_MARK_KIND_DOOR}}},
		"bad kind":      {Rows: 4, Cols: 4, Marks: []*rcmv1.LayoutMark{{Row: 1, Col: 1}}},
		"zero grid":     {Rows: 0, Cols: 4},
		"foreign host":  {Rows: 4, Cols: 4, Positions: []*rcmv1.HostPosition{{HostId: 9999, Row: i32(0), Col: i32(0)}}},
	}
	for name, req := range bad {
		if _, err := save(req); code(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}
	// Failed saves must not change the stored layout.
	g2, _ := e.cls.GetClassroom(ctx, connect.NewRequest(&rcmv1.GetClassroomRequest{Id: c.Id}))
	placed := 0
	for _, h := range g2.Msg.Classroom.Hosts {
		if h.GridRow != nil {
			placed++
		}
	}
	if placed != 2 || len(g2.Msg.Classroom.Marks) != 1 {
		t.Errorf("layout changed after failed saves: placed=%d marks=%d", placed, len(g2.Msg.Classroom.Marks))
	}
}

func TestSettingsAndKnownHosts(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	g, err := e.set.GetSettings(ctx, connect.NewRequest(&rcmv1.GetSettingsRequest{}))
	if err != nil || g.Msg.Settings.Concurrency != 8 || g.Msg.Settings.CollectRoot != "~/rc59-collected" || g.Msg.Settings.OutputCapKb != 64 {
		t.Fatalf("defaults: %+v %v", g, err)
	}
	s := g.Msg.Settings
	s.Concurrency = 16
	if _, err := e.set.UpdateSettings(ctx, connect.NewRequest(&rcmv1.UpdateSettingsRequest{Settings: s})); err != nil {
		t.Fatal(err)
	}
	s.Concurrency = 33
	if _, err := e.set.UpdateSettings(ctx, connect.NewRequest(&rcmv1.UpdateSettingsRequest{Settings: s})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("concurrency 33: %v", err)
	}
	g, _ = e.set.GetSettings(ctx, connect.NewRequest(&rcmv1.GetSettingsRequest{}))
	if g.Msg.Settings.Concurrency != 16 {
		t.Errorf("concurrency = %d", g.Msg.Settings.Concurrency)
	}
	l, err := e.set.ListKnownHosts(ctx, connect.NewRequest(&rcmv1.ListKnownHostsRequest{}))
	if err != nil || len(l.Msg.KnownHosts) != 0 {
		t.Errorf("known hosts: %+v %v", l, err)
	}
	if _, err := e.set.ForgetKnownHost(ctx, connect.NewRequest(&rcmv1.ForgetKnownHostRequest{Endpoint: "x:22"})); code(err) != connect.CodeNotFound {
		t.Errorf("forget missing: %v", err)
	}
}

func TestStartPushEmptyRequest(t *testing.T) {
	e := newEnv(t)
	_, err := e.jobs.StartPush(context.Background(), connect.NewRequest(&rcmv1.StartPushRequest{}))
	if code(err) != connect.CodeInvalidArgument {
		t.Errorf("err = %v, want InvalidArgument", err)
	}
}
