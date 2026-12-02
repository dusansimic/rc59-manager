package db_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

func openTemp(t *testing.T) (*db.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "rc59.db")
	s, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func seedClassroom(t *testing.T, s *db.Store) (classroom int64, hosts []int64) {
	t.Helper()
	ctx := context.Background()
	err := s.Tx(ctx, func(q *sqlc.Queries) error {
		c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{Name: "RC1", GridRows: 3, GridCols: 3, DefaultDest: "{home}/Desktop"})
		if err != nil {
			return err
		}
		classroom = c.ID
		for _, n := range []string{"rc101", "rc102", "rc103"} {
			h, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: c.ID, Hostname: n, Port: 22, Enabled: 1})
			if err != nil {
				return err
			}
			hosts = append(hosts, h.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return classroom, hosts
}

func i64(v int64) *int64 { return &v }

func TestMigrateFreshDB(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	want := []string{"accounts", "classrooms", "hosts", "layout_marks", "known_hosts", "jobs", "job_hosts", "settings"}
	err := s.Read(ctx, func(q *sqlc.Queries) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st != db.DefaultSettings() {
		t.Errorf("settings = %+v, want defaults", st)
	}
	// Export and look at the schema of the copy.
	var buf bytes.Buffer
	if err := s.Export(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(f, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := sql.Open("sqlite", f)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, tbl := range want {
		var n int
		if err := c.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&n); err != nil || n != 1 {
			t.Errorf("table %s missing (n=%d err=%v)", tbl, n, err)
		}
	}
}

func TestOpenTwiceIsIdempotent(t *testing.T) {
	s, path := openTemp(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	_ = s2.Close()
}

func TestSettingsRoundTripAndValidation(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := db.DefaultSettings()
	in.Concurrency = 12
	in.CollectRoot = "/data/collected"
	if err := s.SaveSettings(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSettings(ctx)
	if err != nil || got != in {
		t.Fatalf("got %+v err %v, want %+v", got, err, in)
	}
	in.Concurrency = 99
	if err := s.SaveSettings(ctx, in); err == nil {
		t.Error("concurrency 99 must be refused")
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	src, _ := openTemp(t)
	ctx := context.Background()
	cid, hosts := seedClassroom(t, src)
	if err := src.SaveLayout(ctx, cid, 4, 5,
		[]db.HostPos{{HostID: hosts[0], Row: i64(1), Col: i64(2)}},
		[]db.Mark{{Row: 0, Col: 0, Kind: "teacher"}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.Export(ctx, &buf); err != nil {
		t.Fatal(err)
	}

	dst, dstPath := openTemp(t)
	if err := dst.Import(ctx, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("import: %v", err)
	}
	var cl sqlc.Classroom
	var hs []sqlc.Host
	var ms []sqlc.LayoutMark
	if err := dst.Read(ctx, func(q *sqlc.Queries) (err error) {
		if cl, err = q.GetClassroom(ctx, cid); err != nil {
			return err
		}
		if hs, err = q.ListHostsByClassroom(ctx, cid); err != nil {
			return err
		}
		ms, err = q.ListMarks(ctx, cid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if cl.Name != "RC1" || cl.GridRows != 4 || cl.GridCols != 5 || len(hs) != 3 || len(ms) != 1 {
		t.Errorf("data not kept: %+v hosts=%d marks=%d", cl, len(hs), len(ms))
	}
	if hs[0].GridRow == nil || *hs[0].GridRow != 1 || *hs[0].GridCol != 2 {
		t.Errorf("host position lost: %+v", hs[0])
	}
	// Old file is kept as backup, store still writable.
	baks, _ := filepath.Glob(dstPath + ".bak-*")
	if len(baks) != 1 {
		t.Errorf("want 1 backup file, got %v", baks)
	}
	if err := dst.Write(ctx, func(q *sqlc.Queries) error {
		_, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "T", Username: "teacher", Role: "manage"})
		return err
	}); err != nil {
		t.Errorf("write after import: %v", err)
	}
}

func TestImportRefused(t *testing.T) {
	s, path := openTemp(t)
	ctx := context.Background()

	if err := s.Import(ctx, strings.NewReader("this is not a database")); !errors.Is(err, db.ErrInvalidImport) {
		t.Errorf("garbage: err = %v, want ErrInvalidImport", err)
	}
	// A valid SQLite file without our schema.
	other := filepath.Join(t.TempDir(), "other.db")
	c, _ := sql.Open("sqlite", other)
	_, _ = c.Exec("CREATE TABLE x (a INTEGER)")
	_ = c.Close()
	data, _ := os.ReadFile(other)
	if err := s.Import(ctx, bytes.NewReader(data)); !errors.Is(err, db.ErrInvalidImport) {
		t.Errorf("foreign db: err = %v, want ErrInvalidImport", err)
	}
	// Job running.
	var buf bytes.Buffer
	if err := s.Export(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	s.SetBusyCheck(func() bool { return true })
	if err := s.Import(ctx, bytes.NewReader(buf.Bytes())); !errors.Is(err, db.ErrBusy) {
		t.Errorf("busy: err = %v, want ErrBusy", err)
	}
	if baks, _ := filepath.Glob(path + ".bak-*"); len(baks) != 0 {
		t.Errorf("refused imports must not create backups: %v", baks)
	}
	// Store still works.
	if _, err := s.LoadSettings(ctx); err != nil {
		t.Errorf("store broken after refused import: %v", err)
	}
}

func TestSaveLayout(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	cid, hosts := seedClassroom(t, s)

	if err := s.SaveLayout(ctx, cid, 3, 3, []db.HostPos{
		{HostID: hosts[0], Row: i64(0), Col: i64(0)},
		{HostID: hosts[1], Row: i64(0), Col: i64(1)},
	}, []db.Mark{{Row: 2, Col: 2, Kind: "door"}}); err != nil {
		t.Fatal(err)
	}
	// Swap two hosts and drop one in a single save.
	if err := s.SaveLayout(ctx, cid, 3, 3, []db.HostPos{
		{HostID: hosts[0], Row: i64(0), Col: i64(1)},
		{HostID: hosts[1], Row: i64(0), Col: i64(0)},
	}, nil); err != nil {
		t.Fatalf("swap: %v", err)
	}
	hs := listHosts(t, s, cid)
	if *hs[0].GridCol != 1 || *hs[1].GridCol != 0 || hs[2].GridRow != nil {
		t.Errorf("swap result wrong: %+v", hs)
	}

	// Unique conflict: two hosts on the same cell. Everything must roll back.
	err := s.SaveLayout(ctx, cid, 5, 5, []db.HostPos{
		{HostID: hosts[0], Row: i64(4), Col: i64(4)},
		{HostID: hosts[1], Row: i64(4), Col: i64(4)},
	}, []db.Mark{{Row: 1, Col: 1, Kind: "aisle"}})
	if err == nil || !db.IsUnique(err) {
		t.Fatalf("err = %v, want unique violation", err)
	}
	hs = listHosts(t, s, cid)
	if *hs[0].GridCol != 1 || *hs[1].GridCol != 0 {
		t.Errorf("positions changed after rollback: %+v", hs)
	}
	var cl sqlc.Classroom
	var ms []sqlc.LayoutMark
	_ = s.Read(ctx, func(q *sqlc.Queries) (err error) {
		cl, _ = q.GetClassroom(ctx, cid)
		ms, err = q.ListMarks(ctx, cid)
		return err
	})
	if cl.GridRows != 3 || len(ms) != 0 {
		t.Errorf("grid/marks changed after rollback: rows=%d marks=%d", cl.GridRows, len(ms))
	}

	// Host of another classroom.
	if err := s.SaveLayout(ctx, cid, 3, 3, []db.HostPos{{HostID: 9999, Row: i64(0), Col: i64(0)}}, nil); !db.IsNotFound(err) {
		t.Errorf("unknown host: err = %v, want not found", err)
	}
	// Unknown classroom.
	if err := s.SaveLayout(ctx, 9999, 3, 3, nil, nil); !db.IsNotFound(err) {
		t.Errorf("unknown classroom: err = %v, want not found", err)
	}
}

func listHosts(t *testing.T, s *db.Store, cid int64) []sqlc.Host {
	t.Helper()
	var hs []sqlc.Host
	if err := s.Read(context.Background(), func(q *sqlc.Queries) (err error) {
		hs, err = q.ListHostsByClassroom(context.Background(), cid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return hs
}

func TestPruneJobs(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	err := s.Tx(ctx, func(q *sqlc.Queries) error {
		for i := 0; i < 250; i++ {
			j, err := q.InsertJob(ctx, sqlc.InsertJobParams{Kind: "exec", ParamsJson: "{}"})
			if err != nil {
				return err
			}
			if err := q.UpsertJobHost(ctx, sqlc.UpsertJobHostParams{JobID: j.ID, Hostname: "rc101", Status: "ok"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.PruneJobs(ctx, 200)
	if err != nil || n != 50 {
		t.Fatalf("pruned %d err %v, want 50", n, err)
	}
	var jobs []sqlc.ListJobsRow
	var hostRows int
	_ = s.Read(ctx, func(q *sqlc.Queries) (err error) {
		jobs, err = q.ListJobs(ctx, sqlc.ListJobsParams{PageLimit: 1000})
		if len(jobs) > 0 {
			hs, _ := q.ListJobHosts(ctx, jobs[0].ID)
			hostRows = len(hs)
		}
		return err
	})
	if len(jobs) != 200 {
		t.Fatalf("jobs left = %d, want 200", len(jobs))
	}
	if jobs[0].ID != 250 || jobs[199].ID != 51 {
		t.Errorf("wrong jobs kept: first %d last %d", jobs[0].ID, jobs[199].ID)
	}
	if hostRows != 1 || jobs[0].HostsTotal != 1 || jobs[0].HostsOk != 1 {
		t.Errorf("job_hosts / counters wrong: rows=%d total=%d ok=%d", hostRows, jobs[0].HostsTotal, jobs[0].HostsOk)
	}
}

func TestRunningJobsFailAtOpen(t *testing.T) {
	s, path := openTemp(t)
	ctx := context.Background()
	_ = s.Write(ctx, func(q *sqlc.Queries) error {
		_, err := q.InsertJob(ctx, sqlc.InsertJobParams{Kind: "push", ParamsJson: "{}"})
		return err
	})
	_ = s.Close()
	s2, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var j sqlc.Job
	_ = s2.Read(ctx, func(q *sqlc.Queries) (err error) { j, err = q.GetJob(ctx, 1); return err })
	if j.Status != "failed" || j.FinishedAt == nil {
		t.Errorf("job = %+v, want failed with finished_at", j)
	}
}

func TestClosedStore(t *testing.T) {
	s, _ := openTemp(t)
	_ = s.Close()
	if err := s.Read(context.Background(), func(*sqlc.Queries) error { return nil }); !errors.Is(err, db.ErrClosed) {
		t.Errorf("err = %v, want ErrClosed", err)
	}
}
