// Package db owns the SQLite database: opening, migrations, export and import.
//
// Concurrency model: a Store has two connection pools on the same file.
// The write pool has exactly one connection (SQLite has one writer, so a
// single connection removes SQLITE_BUSY between our own writers and makes
// writes queue inside database/sql). The read pool has several connections
// and is query_only; WAL mode lets readers run during a write.
//
// Import swaps the database file, so the pools can change at run time.
// Every access goes through Read, Write or Tx. These hold an RWMutex read
// lock while the callback runs; Import takes the write lock, so it waits for
// running callbacks and blocks new ones during the swap. Do not call
// Read/Write/Tx from inside a callback (a waiting Import would deadlock it),
// and do not keep the *sqlc.Queries after the callback returns.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"

	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Errors returned by the store.
var (
	// ErrBusy means the operation is refused because a job is running.
	ErrBusy = errors.New("db: a job is running")
	// ErrInvalidImport means the uploaded file is not a usable database.
	ErrInvalidImport = errors.New("db: invalid database file")
	// ErrClosed means the store is closed.
	ErrClosed = errors.New("db: store is closed")
)

// Store holds the database pools. It is safe for concurrent use.
type Store struct {
	mu     sync.RWMutex
	path   string
	rw     *sql.DB // one connection
	ro     *sql.DB // read pool
	closed bool

	busyMu sync.Mutex
	busy   func() bool
}

// DefaultPath returns $XDG_DATA_HOME/rc59-manager/rc59.db, falling back to
// ~/.local/share/rc59-manager/rc59.db.
func DefaultPath() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home folder: %w", err)
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "rc59-manager", "rc59.db"), nil
}

func dsn(path string, writer bool) string {
	esc := strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(path)
	v := url.Values{}
	v.Add("_pragma", "busy_timeout(5000)")
	v.Add("_pragma", "foreign_keys(1)")
	if writer {
		v.Add("_pragma", "journal_mode(WAL)")
		v.Add("_pragma", "synchronous(NORMAL)")
		v.Set("_txlock", "immediate")
	} else {
		v.Add("_pragma", "query_only(1)")
	}
	return "file:" + esc + "?" + v.Encode()
}

func openPools(path string) (rw, ro *sql.DB, err error) {
	rw, err = sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, nil, fmt.Errorf("open write pool: %w", err)
	}
	rw.SetMaxOpenConns(1)
	rw.SetMaxIdleConns(1)
	rw.SetConnMaxLifetime(0)
	// First ping creates the file and switches it to WAL.
	if err := rw.PingContext(context.Background()); err != nil {
		_ = rw.Close()
		return nil, nil, fmt.Errorf("open database %q: %w", path, err)
	}
	ro, err = sql.Open("sqlite", dsn(path, false))
	if err != nil {
		_ = rw.Close()
		return nil, nil, fmt.Errorf("open read pool: %w", err)
	}
	ro.SetMaxOpenConns(4)
	ro.SetMaxIdleConns(4)
	return rw, ro, nil
}

func newProvider(db *sql.DB) (*goose.Provider, error) {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectSQLite3, db, sub)
}

// MigrateDB runs all embedded migrations on db. It refuses a database that
// is newer than this binary.
func MigrateDB(ctx context.Context, db *sql.DB) error {
	p, err := newProvider(db)
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	cur, err := p.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read database version: %w", err)
	}
	var latest int64
	for _, s := range p.ListSources() {
		latest = max(latest, s.Version)
	}
	if cur > latest {
		return fmt.Errorf("database version %d is newer than this program (%d)", cur, latest)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// Open opens (and creates) the database at path and runs migrations.
// Jobs that are still marked as running (the process died) become failed.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create database folder: %w", err)
	}
	s := &Store{path: path}
	if err := s.open(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) open(ctx context.Context) error {
	rw, ro, err := openPools(s.path)
	if err != nil {
		return err
	}
	if err := MigrateDB(ctx, rw); err != nil {
		_ = rw.Close()
		_ = ro.Close()
		return err
	}
	if err := sqlc.New(rw).MarkRunningJobsFailed(ctx); err != nil {
		_ = rw.Close()
		_ = ro.Close()
		return fmt.Errorf("recover jobs: %w", err)
	}
	s.rw, s.ro, s.closed = rw, ro, false
	return nil
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// SetBusyCheck sets a function that reports if a job is running. Import is
// refused while it returns true.
func (s *Store) SetBusyCheck(fn func() bool) {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	s.busy = fn
}

func (s *Store) isBusy() bool {
	s.busyMu.Lock()
	fn := s.busy
	s.busyMu.Unlock()
	return fn != nil && fn()
}

// Close closes the pools. It runs a WAL checkpoint first.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Store) closeLocked() error {
	if s.closed {
		return nil
	}
	s.closed = true
	_, cpErr := s.rw.ExecContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)")
	return errors.Join(cpErr, s.ro.Close(), s.rw.Close())
}

// Read runs fn on the read pool.
func (s *Store) Read(ctx context.Context, fn func(q *sqlc.Queries) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrClosed
	}
	return fn(sqlc.New(s.ro))
}

// Write runs fn on the single write connection, without a transaction.
func (s *Store) Write(ctx context.Context, fn func(q *sqlc.Queries) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrClosed
	}
	return fn(sqlc.New(s.rw))
}

// Tx runs fn in one write transaction (BEGIN IMMEDIATE). It commits when fn
// returns nil and rolls back otherwise. Use only the given Queries inside fn.
func (s *Store) Tx(ctx context.Context, fn func(q *sqlc.Queries) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrClosed
	}
	tx, err := s.rw.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	if err := fn(sqlc.New(tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// PruneJobs deletes all jobs except the newest keep jobs.
func (s *Store) PruneJobs(ctx context.Context, keep int64) (int64, error) {
	var n int64
	err := s.Write(ctx, func(q *sqlc.Queries) (err error) {
		n, err = q.PruneJobs(ctx, keep)
		return err
	})
	return n, err
}

func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Export writes a consistent copy of the database (one file, no -wal part)
// to w. It uses VACUUM INTO a temporary file.
func (s *Store) Export(ctx context.Context, w io.Writer) error {
	dir, err := os.MkdirTemp(filepath.Dir(s.path), ".export-*")
	if err != nil {
		return fmt.Errorf("create temp folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tmp := filepath.Join(dir, "export.db")

	// The lock is held only while the copy is made, not while we stream it.
	err = func() error {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.closed {
			return ErrClosed
		}
		_, err := s.rw.ExecContext(ctx, "VACUUM INTO "+sqlQuote(tmp)) //nolint:gosec // value is quoted and made by the program
		return err
	}()
	if err != nil {
		return fmt.Errorf("export database: %w", err)
	}
	f, err := os.Open(tmp)
	if err != nil {
		return fmt.Errorf("open export file: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("write export: %w", err)
	}
	return nil
}

// validateImport checks and upgrades the database file at path in place.
func validateImport(ctx context.Context, path string) error {
	cand, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidImport, err)
	}
	cand.SetMaxOpenConns(1)
	defer func() { _ = cand.Close() }()

	var res string
	if err := cand.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&res); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidImport, err)
	}
	if res != "ok" {
		return fmt.Errorf("%w: integrity check: %s", ErrInvalidImport, res)
	}
	var n int
	if err := cand.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='goose_db_version'").Scan(&n); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidImport, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: not an rc59-manager database", ErrInvalidImport)
	}
	if err := MigrateDB(ctx, cand); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidImport, err)
	}
	if _, err := cand.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("checkpoint imported database: %w", err)
	}
	return nil
}

// Import replaces the live database with the database in r.
//
// Steps: save to a temp file, integrity_check, migrate, close the live
// database, keep the old file as <db>.bak-<timestamp>, move the new file in,
// open it again. Import is refused while a job runs (ErrBusy).
func (s *Store) Import(ctx context.Context, r io.Reader) error {
	if s.isBusy() {
		return ErrBusy
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".import-*.db")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp); _ = os.Remove(tmp + "-wal"); _ = os.Remove(tmp + "-shm") }()
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return fmt.Errorf("save upload: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("save upload: %w", err)
	}
	if err := validateImport(ctx, tmp); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isBusy() { // a job may have started while we validated
		return ErrBusy
	}
	if err := s.closeLocked(); err != nil {
		return fmt.Errorf("close live database: %w", err)
	}
	backup := s.path + ".bak-" + time.Now().UTC().Format("20060102T150405.000Z")
	if err := os.Rename(s.path, backup); err != nil {
		_ = s.open(ctx)
		return fmt.Errorf("back up live database: %w", err)
	}
	_ = os.Remove(s.path + "-wal")
	_ = os.Remove(s.path + "-shm")
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Rename(backup, s.path)
		_ = s.open(ctx)
		return fmt.Errorf("move imported database: %w", err)
	}
	if err := s.open(ctx); err != nil {
		// Roll back to the old file so the program keeps working.
		_ = os.Remove(s.path)
		_ = os.Remove(s.path + "-wal")
		_ = os.Remove(s.path + "-shm")
		_ = os.Rename(backup, s.path)
		_ = s.open(ctx)
		return fmt.Errorf("open imported database: %w", err)
	}
	return nil
}

// IsConstraint reports whether err is an SQLite constraint violation
// (unique, check, foreign key, ...).
func IsConstraint(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 19
}

// IsUnique reports whether err is a UNIQUE or PRIMARY KEY violation.
func IsUnique(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	return se.Code() == 2067 || se.Code() == 1555
}

// IsNotFound reports whether err means "no rows".
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }
