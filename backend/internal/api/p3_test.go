package api_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/dusansimic/rc59-manager/backend/internal/api"
	"github.com/dusansimic/rc59-manager/backend/internal/db"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1/rcmv1connect"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

type p3 struct {
	url    string
	store  *db.Store
	kr     *keyring.Keyring
	runner *jobs.Runner
}

func newP3(t *testing.T, fn jobs.ExecutorFunc) *p3 {
	t.Helper()
	s, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	kr := keyring.New(time.Hour, nil)
	runner := jobs.NewRunner(s, kr, fn)
	t.Cleanup(runner.Close)
	s.SetBusyCheck(runner.HasRunning)
	srv := httptest.NewServer(api.New(s, kr, api.WithRunner(runner)))
	t.Cleanup(srv.Close)
	return &p3{url: srv.URL, store: s, kr: kr, runner: runner}
}

func TestLocalFs(t *testing.T) {
	ctx := context.Background()
	p := newP3(t, nil)
	c := rcmv1connect.NewLocalFsServiceClient(http.DefaultClient, p.url)

	dir := t.TempDir()
	for _, d := range []string{"zeta", "Alpha", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"b.txt", "A.txt", ".dot"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(filepath.Join(dir, "zeta"), filepath.Join(dir, "link-dir"))
	_ = os.Symlink(filepath.Join(dir, "nope"), filepath.Join(dir, "link-broken"))

	r, err := c.ListDir(ctx, connect.NewRequest(&rcmv1.ListDirRequest{Path: dir + "/./"}))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range r.Msg.Entries {
		names = append(names, e.Name)
	}
	want := "Alpha link-dir zeta A.txt b.txt link-broken"
	if strings.Join(names, " ") != want {
		t.Errorf("entries = %v, want %s", names, want)
	}
	if r.Msg.Path != dir || r.Msg.Parent != filepath.Dir(dir) {
		t.Errorf("path = %q parent = %q", r.Msg.Path, r.Msg.Parent)
	}
	for _, e := range r.Msg.Entries {
		switch e.Name {
		case "link-dir":
			if !e.IsDir || !e.IsSymlink {
				t.Errorf("link-dir: %v", e)
			}
		case "link-broken":
			if e.IsDir || !e.IsSymlink {
				t.Errorf("link-broken: %v", e)
			}
		case "A.txt":
			if e.Size != 5 || e.IsDir || e.Mtime == nil {
				t.Errorf("A.txt: %v", e)
			}
		}
	}
	r, _ = c.ListDir(ctx, connect.NewRequest(&rcmv1.ListDirRequest{Path: dir, ShowHidden: true}))
	if len(r.Msg.Entries) != 8 || r.Msg.Entries[0].Name != ".hidden" {
		t.Errorf("hidden: %d entries, first %q", len(r.Msg.Entries), r.Msg.Entries[0].Name)
	}

	root, err := c.ListDir(ctx, connect.NewRequest(&rcmv1.ListDirRequest{Path: "/"}))
	if err != nil || root.Msg.Parent != "" || root.Msg.Path != "/" {
		t.Errorf("root: %v %v", root, err)
	}
	home, err := c.GetHome(ctx, connect.NewRequest(&rcmv1.GetHomeRequest{}))
	if err != nil || !filepath.IsAbs(home.Msg.Home) {
		t.Fatalf("home: %v %v", home, err)
	}
	def, err := c.ListDir(ctx, connect.NewRequest(&rcmv1.ListDirRequest{}))
	if err != nil || def.Msg.Path != filepath.Clean(home.Msg.Home) {
		t.Errorf("default dir: %v %v", def, err)
	}
	for name, tc := range map[string]struct {
		path string
		code connect.Code
	}{
		"relative": {"a/b", connect.CodeInvalidArgument},
		"missing":  {filepath.Join(dir, "nope"), connect.CodeNotFound},
		"file":     {filepath.Join(dir, "b.txt"), connect.CodeInvalidArgument},
	} {
		if _, err := c.ListDir(ctx, connect.NewRequest(&rcmv1.ListDirRequest{Path: tc.path})); code(err) != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDBExportImport(t *testing.T) {
	p := newP3(t, nil)
	ctx := context.Background()
	acc := rcmv1connect.NewAccountServiceClient(http.DefaultClient, p.url)
	if _, err := acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "Keep", Username: "k", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE})); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(p.url + "/db/export")
	if err != nil {
		t.Fatal(err)
	}
	dump, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	cd := res.Header.Get("Content-Disposition")
	if res.StatusCode != 200 || !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "rc59-") || !strings.Contains(cd, ".db") || !bytes.HasPrefix(dump, []byte("SQLite format 3")) {
		t.Fatalf("export: %d %q %d bytes", res.StatusCode, cd, len(dump))
	}

	upload := func(field string, data []byte) (int, string) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile(field, "x.db")
		_, _ = fw.Write(data)
		_ = mw.Close()
		r, err := http.Post(p.url+"/db/import", mw.FormDataContentType(), &body)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if c, _ := upload("other", dump); c != http.StatusBadRequest {
		t.Errorf("wrong field: %d", c)
	}
	if c, _ := upload("file", []byte("this is not a database")); c != http.StatusBadRequest {
		t.Errorf("garbage: %d", c)
	}
	p.kr.Unlock(1, []byte("pw"))
	c, b := upload("file", dump)
	if c != 200 || strings.TrimSpace(b) != `{"ok":true}` {
		t.Fatalf("import: %d %s", c, b)
	}
	if p.kr.Has(1) {
		t.Error("keyring was not locked after the import")
	}
	l, err := acc.ListAccounts(ctx, connect.NewRequest(&rcmv1.ListAccountsRequest{}))
	if err != nil || len(l.Msg.Accounts) != 1 {
		t.Errorf("after import: %v %v", l, err)
	}

	// busy: a job runs
	block := make(chan struct{})
	p2 := newP3(t, func(ctx context.Context, _ *jobs.HostTask) jobs.HostResult {
		<-block
		return jobs.HostResult{}
	})
	t.Cleanup(func() { close(block) })
	fx := seedJob(t, p2)
	p2.kr.Unlock(fx.req.ManageAccountId, []byte("pw"))
	if _, err := fx.jobs.StartVerify(ctx, connect.NewRequest(fx.req)); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "x.db")
	_, _ = fw.Write(dump)
	_ = mw.Close()
	rb, err := http.Post(p2.url+"/db/import", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	_ = rb.Body.Close()
	if rb.StatusCode != http.StatusConflict {
		t.Errorf("busy import: %d, want 409", rb.StatusCode)
	}
}

type jobFx struct {
	jobs rcmv1connect.JobServiceClient
	req  *rcmv1.StartVerifyRequest
	p    *p3
}

func seedJob(t *testing.T, p *p3) *jobFx {
	t.Helper()
	ctx := context.Background()
	acc := rcmv1connect.NewAccountServiceClient(http.DefaultClient, p.url)
	cls := rcmv1connect.NewClassroomServiceClient(http.DefaultClient, p.url)
	m, err := acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "T", Username: "teacher", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE}))
	if err != nil {
		t.Fatal(err)
	}
	tg, err := acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "S", Username: "student", Role: rcmv1.AccountRole_ACCOUNT_ROLE_TARGET}))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cls.CreateClassroom(ctx, connect.NewRequest(&rcmv1.CreateClassroomRequest{Name: "RC1", GridRows: 3, GridCols: 3}))
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, n := range []string{"a", "b"} {
		h, err := cls.CreateHost(ctx, connect.NewRequest(&rcmv1.CreateHostRequest{ClassroomId: c.Msg.Classroom.Id, Hostname: n, Port: 22, Enabled: true}))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, h.Msg.Host.Id)
	}
	return &jobFx{
		jobs: rcmv1connect.NewJobServiceClient(http.DefaultClient, p.url),
		p:    p,
		req: &rcmv1.StartVerifyRequest{
			ClassroomId: c.Msg.Classroom.Id, HostIds: ids, ManageAccountId: m.Msg.Account.Id, TargetAccountId: tg.Msg.Account.Id,
		},
	}
}

func TestJobsAPI(t *testing.T) {
	ctx := context.Background()
	p := newP3(t, func(_ context.Context, t *jobs.HostTask) jobs.HostResult {
		_, _ = t.Stdout.Write([]byte("hello from " + t.Host.Hostname))
		if t.Host.Hostname == "b" {
			return jobs.HostResult{Err: sshx.Errorf(sshx.CodeSudoDenied, "no sudo")}
		}
		return jobs.HostResult{}
	})
	fx := seedJob(t, p)

	_, err := fx.jobs.StartVerify(ctx, connect.NewRequest(fx.req))
	var ce *connect.Error
	if code(err) != connect.CodeFailedPrecondition || !asConnect(err, &ce) || ce.Meta().Get("Rcm-Error") != "LOCKED" || !strings.HasPrefix(ce.Message(), "LOCKED") {
		t.Fatalf("locked: %v", err)
	}
	p.kr.Unlock(fx.req.ManageAccountId, []byte("pw"))
	bad := &rcmv1.StartVerifyRequest{ClassroomId: fx.req.ClassroomId, HostIds: []int64{999}, ManageAccountId: fx.req.ManageAccountId, TargetAccountId: fx.req.TargetAccountId}
	if _, err := fx.jobs.StartVerify(ctx, connect.NewRequest(bad)); code(err) != connect.CodeInvalidArgument {
		t.Errorf("bad host: %v", err)
	}

	st, err := fx.jobs.StartVerify(ctx, connect.NewRequest(fx.req))
	if err != nil {
		t.Fatal(err)
	}
	id := st.Msg.JobId
	stream, err := fx.jobs.WatchJob(ctx, connect.NewRequest(&rcmv1.WatchJobRequest{JobId: id}))
	if err != nil {
		t.Fatal(err)
	}
	var first, last *rcmv1.WatchJobResponse
	n := 0
	for stream.Receive() {
		if n == 0 {
			first = stream.Msg()
		}
		last = stream.Msg()
		n++
	}
	if stream.Err() != nil {
		t.Fatal(stream.Err())
	}
	if first.GetSnapshot() == nil || first.GetSnapshot().Job.Id != id {
		t.Errorf("first message = %v", first)
	}
	if fin := last.GetJobFinished(); fin == nil || fin.Status != rcmv1.JobStatus_JOB_STATUS_FAILED || fin.FinishedAt == nil {
		t.Errorf("last message = %v", last)
	}

	// Watch of a finished job: snapshot + finished.
	stream, err = fx.jobs.WatchJob(ctx, connect.NewRequest(&rcmv1.WatchJobRequest{JobId: id}))
	if err != nil {
		t.Fatal(err)
	}
	var msgs []*rcmv1.WatchJobResponse
	for stream.Receive() {
		msgs = append(msgs, stream.Msg())
	}
	if len(msgs) != 2 || msgs[0].GetSnapshot() == nil || len(msgs[0].GetSnapshot().Events) != 2 || msgs[1].GetJobFinished() == nil {
		t.Fatalf("watch finished job: %v", msgs)
	}

	g, err := fx.jobs.GetJob(ctx, connect.NewRequest(&rcmv1.GetJobRequest{JobId: id}))
	if err != nil {
		t.Fatal(err)
	}
	j := g.Msg.Job
	if j.Kind != rcmv1.JobKind_JOB_KIND_VERIFY || j.Status != rcmv1.JobStatus_JOB_STATUS_FAILED || j.HostsTotal != 2 || j.HostsOk != 1 || j.HostsFailed != 1 || len(j.Hosts) != 2 || j.FinishedAt == nil || j.CreatedAt == nil {
		t.Fatalf("job = %v", j)
	}
	if j.Params.GetVerify() == nil {
		t.Errorf("params = %v", j.Params)
	}
	a, b := j.Hosts[0], j.Hosts[1]
	if a.Hostname != "a" || a.State != rcmv1.JobHostState_JOB_HOST_STATE_OK || a.Stdout != "hello from a" || a.ErrorCode != "" || a.Error != "" {
		t.Errorf("host a = %v", a)
	}
	if b.State != rcmv1.JobHostState_JOB_HOST_STATE_FAILED || b.ErrorCode != "SUDO_DENIED" || b.Error != "no sudo" {
		t.Errorf("host b = %v", b)
	}
	if _, err := fx.jobs.GetJob(ctx, connect.NewRequest(&rcmv1.GetJobRequest{JobId: 999})); code(err) != connect.CodeNotFound {
		t.Errorf("missing job: %v", err)
	}

	// pagination: 4 more jobs, 5 in total
	for range 4 {
		if _, err := fx.jobs.StartVerify(ctx, connect.NewRequest(fx.req)); err != nil {
			t.Fatal(err)
		}
		for p.runner.HasRunning() {
			time.Sleep(5 * time.Millisecond)
		}
	}
	var ids []int64
	tok := ""
	for pages := 0; pages < 5; pages++ {
		l, err := fx.jobs.ListJobs(ctx, connect.NewRequest(&rcmv1.ListJobsRequest{PageSize: 2, PageToken: tok, ClassroomId: &fx.req.ClassroomId}))
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range l.Msg.Jobs {
			ids = append(ids, j.Id)
			if len(j.Hosts) != 0 || j.HostsTotal != 2 {
				t.Errorf("list entry: hosts=%d total=%d", len(j.Hosts), j.HostsTotal)
			}
		}
		tok = l.Msg.NextPageToken
		if tok == "" {
			break
		}
	}
	if len(ids) != 5 || ids[0] != id+4 || ids[4] != id {
		t.Errorf("paged ids = %v", ids)
	}
	other := int64(12345)
	if l, _ := fx.jobs.ListJobs(ctx, connect.NewRequest(&rcmv1.ListJobsRequest{ClassroomId: &other})); len(l.Msg.Jobs) != 0 {
		t.Errorf("other classroom: %d", len(l.Msg.Jobs))
	}
	if _, err := fx.jobs.ListJobs(ctx, connect.NewRequest(&rcmv1.ListJobsRequest{PageToken: "x"})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("bad token: %v", err)
	}

	// cancel of a finished job is fine, of a missing job is not
	if _, err := fx.jobs.CancelJob(ctx, connect.NewRequest(&rcmv1.CancelJobRequest{JobId: id})); err != nil {
		t.Errorf("cancel finished: %v", err)
	}
	if _, err := fx.jobs.CancelJob(ctx, connect.NewRequest(&rcmv1.CancelJobRequest{JobId: 999})); code(err) != connect.CodeNotFound {
		t.Errorf("cancel missing: %v", err)
	}
}

func asConnect(err error, target **connect.Error) bool {
	if ce, ok := err.(*connect.Error); ok { //nolint:errorlint // client errors are not wrapped
		*target = ce
		return true
	}
	return false
}

func TestWatchStatusUnknownClassroom(t *testing.T) {
	p := newP3(t, nil)
	c := rcmv1connect.NewStatusServiceClient(http.DefaultClient, p.url)
	s, err := c.WatchStatus(context.Background(), connect.NewRequest(&rcmv1.WatchStatusRequest{ClassroomId: 77}))
	if err == nil {
		for s.Receive() {
		}
		err = s.Err()
	}
	if code(err) != connect.CodeNotFound {
		t.Errorf("err = %v", err)
	}
}
