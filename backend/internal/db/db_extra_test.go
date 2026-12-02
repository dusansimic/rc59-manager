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

func TestDefaultPath(t *testing.T) {
	t.Run("xdg", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "/x/data")
		got, err := db.DefaultPath()
		if err != nil || got != filepath.Join("/x/data", "rc59-manager", "rc59.db") {
			t.Errorf("got %q err %v", got, err)
		}
	})
	t.Run("home", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", "/h/user")
		got, err := db.DefaultPath()
		if err != nil || got != filepath.Join("/h/user", ".local", "share", "rc59-manager", "rc59.db") {
			t.Errorf("got %q err %v", got, err)
		}
	})
	t.Run("no home", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", "")
		if _, err := db.DefaultPath(); err == nil {
			t.Error("want error without home folder")
		}
	})
}

func TestStorePath(t *testing.T) {
	s, path := openTemp(t)
	if s.Path() != path {
		t.Errorf("Path = %q, want %q", s.Path(), path)
	}
}

func TestSettingsValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(*db.Settings)
		wantErr string
	}{
		{"default ok", func(*db.Settings) {}, ""},
		{"concurrency low", func(s *db.Settings) { s.Concurrency = 0 }, "concurrency"},
		{"concurrency high", func(s *db.Settings) { s.Concurrency = 33 }, "concurrency"},
		{"ssh timeout", func(s *db.Settings) { s.SSHTimeoutS = 121 }, "ssh_timeout_s"},
		{"job timeout", func(s *db.Settings) { s.JobTimeoutS = 9 }, "job_timeout_s"},
		{"exec timeout", func(s *db.Settings) { s.ExecTimeoutS = 0 }, "exec_timeout_s"},
		{"idle lock", func(s *db.Settings) { s.IdleLockMin = 1441 }, "idle_lock_min"},
		{"status interval", func(s *db.Settings) { s.StatusIntervalS = 4 }, "status_interval_s"},
		{"output cap", func(s *db.Settings) { s.OutputCapKB = 4097 }, "output_cap_kb"},
		{"empty root", func(s *db.Settings) { s.CollectRoot = "  " }, "collect_root"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := db.DefaultSettings()
			tc.mutate(&s)
			err := s.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want mention of %q", err, tc.wantErr)
			}
		})
	}
	// Several errors are joined.
	bad := db.Settings{}
	err := bad.Validate()
	if err == nil || strings.Count(err.Error(), "\n") < 3 {
		t.Errorf("want joined errors, got %v", err)
	}
}

func TestExpandCollectRoot(t *testing.T) {
	t.Setenv("HOME", "/h/user")
	tests := []struct{ in, want string }{
		{"~", "/h/user"},
		{"~/rc59", "/h/user/rc59"},
		{"/abs/dir/", "/abs/dir"},
		{"~other/x", "~other/x"},
		{"rel/../dir", "dir"},
	}
	for _, tc := range tests {
		s := db.Settings{CollectRoot: tc.in}
		got, err := s.ExpandCollectRoot()
		if err != nil || got != tc.want {
			t.Errorf("%q -> %q err %v, want %q", tc.in, got, err, tc.want)
		}
	}
	t.Setenv("HOME", "")
	if _, err := (db.Settings{CollectRoot: "~/x"}).ExpandCollectRoot(); err == nil {
		t.Error("want error without home folder")
	}
}

func TestLoadSettingsIgnoresBadValues(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	set := func(k, v string) {
		t.Helper()
		if err := s.Write(ctx, func(q *sqlc.Queries) error {
			return q.SetSetting(ctx, sqlc.SetSettingParams{Key: k, Value: v})
		}); err != nil {
			t.Fatal(err)
		}
	}
	set("concurrency", "abc")
	set("ssh_timeout_s", "7")
	set("collect_root", "   ")
	set("unknown_key", "1")
	got, err := s.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := db.DefaultSettings()
	want.SSHTimeoutS = 7
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	set("collect_root", "/data")
	if got, _ = s.LoadSettings(ctx); got.CollectRoot != "/data" {
		t.Errorf("collect_root = %q", got.CollectRoot)
	}
	_ = s.Close()
	if _, err := s.LoadSettings(ctx); !errors.Is(err, db.ErrClosed) {
		t.Errorf("closed store: err = %v", err)
	}
	if err := s.SaveSettings(ctx, db.DefaultSettings()); !errors.Is(err, db.ErrClosed) {
		t.Errorf("closed store save: err = %v", err)
	}
}

func TestErrorClassifiers(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	seedClassroom(t, s)

	// Unique violation.
	errUnique := s.Write(ctx, func(q *sqlc.Queries) error {
		_, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{Name: "RC1", GridRows: 1, GridCols: 1})
		return err
	})
	if !db.IsUnique(errUnique) || !db.IsConstraint(errUnique) {
		t.Errorf("duplicate name: unique=%v constraint=%v err=%v", db.IsUnique(errUnique), db.IsConstraint(errUnique), errUnique)
	}
	// Foreign key violation is a constraint, not a unique error.
	errFK := s.Write(ctx, func(q *sqlc.Queries) error {
		_, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: 9999, Hostname: "x", Port: 22, Enabled: 1})
		return err
	})
	if errFK == nil || !db.IsConstraint(errFK) || db.IsUnique(errFK) {
		t.Errorf("foreign key: constraint=%v unique=%v err=%v", db.IsConstraint(errFK), db.IsUnique(errFK), errFK)
	}
	// Other errors.
	other := errors.New("other")
	if db.IsConstraint(other) || db.IsUnique(other) || db.IsConstraint(nil) || db.IsUnique(nil) {
		t.Error("plain errors must not match")
	}
	if !db.IsNotFound(sql.ErrNoRows) || db.IsNotFound(other) {
		t.Error("IsNotFound wrong")
	}
}

func TestOpenFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("folder is a file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Open(ctx, filepath.Join(file, "sub", "rc59.db")); err == nil {
			t.Error("want error")
		}
	})
	t.Run("not a database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rc59.db")
		if err := os.WriteFile(path, bytes.Repeat([]byte("garbage!"), 512), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Open(ctx, path); err == nil {
			t.Error("want error")
		}
	})
	t.Run("path with special characters", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "a?b#c%d", "rc59.db")
		s, err := db.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("database file missing: %v", err)
		}
	})
}

func TestMigrateDBRefusesNewerDatabase(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if err := db.MigrateDB(ctx, raw); err != nil {
		t.Fatal(err)
	}
	// Running again is a no-op.
	if err := db.MigrateDB(ctx, raw); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, 1)"); err != nil {
		t.Fatal(err)
	}
	err = db.MigrateDB(ctx, raw)
	if err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("err = %v, want newer-version error", err)
	}
}

func TestClosedStoreOperations(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	_ = s.Close()
	if err := s.Close(); err != nil {
		t.Errorf("second close: %v", err)
	}
	noop := func(*sqlc.Queries) error { return nil }
	if err := s.Write(ctx, noop); !errors.Is(err, db.ErrClosed) {
		t.Errorf("Write: %v", err)
	}
	if err := s.Tx(ctx, noop); !errors.Is(err, db.ErrClosed) {
		t.Errorf("Tx: %v", err)
	}
	if err := s.Export(ctx, &bytes.Buffer{}); !errors.Is(err, db.ErrClosed) {
		t.Errorf("Export: %v", err)
	}
	if _, err := s.PruneJobs(ctx, 1); !errors.Is(err, db.ErrClosed) {
		t.Errorf("PruneJobs: %v", err)
	}
}

func TestTxRollsBackOnError(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	boom := errors.New("boom")
	err := s.Tx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: "T", Username: "t", Role: "manage"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var accounts []sqlc.Account
	_ = s.Read(ctx, func(q *sqlc.Queries) (err error) { accounts, err = q.ListAccounts(ctx); return err })
	if len(accounts) != 0 {
		t.Errorf("account kept after rollback: %+v", accounts)
	}
	// Canceled context fails to begin.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Tx(cctx, func(*sqlc.Queries) error { return nil }); err == nil {
		t.Error("canceled context: want error")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("network down") }

func TestExportWriteError(t *testing.T) {
	s, path := openTemp(t)
	err := s.Export(context.Background(), failWriter{})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("err = %v", err)
	}
	// The temporary folder is removed.
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".export-*"))
	if len(left) != 0 {
		t.Errorf("temp folders left: %v", left)
	}
}

func TestImportErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("busy", func(t *testing.T) {
		s, _ := openTemp(t)
		s.SetBusyCheck(func() bool { return true })
		if err := s.Import(ctx, strings.NewReader("x")); !errors.Is(err, db.ErrBusy) {
			t.Errorf("err = %v, want ErrBusy", err)
		}
		s.SetBusyCheck(nil)
	})
	t.Run("reader fails", func(t *testing.T) {
		s, _ := openTemp(t)
		err := s.Import(ctx, failReader{})
		if err == nil || !strings.Contains(err.Error(), "network down") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("garbage", func(t *testing.T) {
		s, _ := openTemp(t)
		err := s.Import(ctx, bytes.NewReader(bytes.Repeat([]byte("not sqlite!"), 1000)))
		if !errors.Is(err, db.ErrInvalidImport) {
			t.Errorf("err = %v, want ErrInvalidImport", err)
		}
	})
	t.Run("other sqlite database", func(t *testing.T) {
		s, _ := openTemp(t)
		p := filepath.Join(t.TempDir(), "other.db")
		raw, err := sql.Open("sqlite", "file:"+p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, "CREATE TABLE t (a INTEGER)"); err != nil {
			t.Fatal(err)
		}
		_ = raw.Close()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Import(ctx, bytes.NewReader(b)); !errors.Is(err, db.ErrInvalidImport) {
			t.Errorf("err = %v, want ErrInvalidImport", err)
		}
	})
	t.Run("newer database", func(t *testing.T) {
		src, srcPath := openTemp(t)
		ctx := context.Background()
		if err := src.Write(ctx, func(*sqlc.Queries) error { return nil }); err != nil {
			t.Fatal(err)
		}
		_ = src.Close()
		raw, err := sql.Open("sqlite", "file:"+srcPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, 1)"); err != nil {
			t.Fatal(err)
		}
		_ = raw.Close()
		b, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatal(err)
		}
		dst, _ := openTemp(t)
		if err := dst.Import(ctx, bytes.NewReader(b)); !errors.Is(err, db.ErrInvalidImport) {
			t.Errorf("err = %v, want ErrInvalidImport", err)
		}
	})
	t.Run("busy after validation", func(t *testing.T) {
		src, _ := openTemp(t)
		var buf bytes.Buffer
		if err := src.Export(ctx, &buf); err != nil {
			t.Fatal(err)
		}
		dst, _ := openTemp(t)
		calls := 0
		dst.SetBusyCheck(func() bool { calls++; return calls > 1 })
		if err := dst.Import(ctx, &buf); !errors.Is(err, db.ErrBusy) {
			t.Errorf("err = %v, want ErrBusy", err)
		}
		if _, err := dst.LoadSettings(ctx); err != nil {
			t.Errorf("store broken: %v", err)
		}
	})
}
