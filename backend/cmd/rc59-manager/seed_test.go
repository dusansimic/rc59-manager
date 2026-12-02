package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

func openStore(t *testing.T) *db.Store {
	t.Helper()
	s, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "rc59.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func writeHosts(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "testhosts.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const hostsJSON = `{
  "hosts": [
    {"name": "rc101", "host": "127.0.0.1", "port": 2201},
    {"name": "rc102", "host": "127.0.0.1", "port": 2202}
  ],
  "manage": {"user": "teacher", "password": "pw1"},
  "target": {"user": "student", "password": "pw2"}
}`

type seeded struct {
	accounts []sqlc.Account
	rooms    []sqlc.ListClassroomsRow
	hosts    []sqlc.Host
}

func readSeeded(t *testing.T, s *db.Store) seeded {
	t.Helper()
	ctx := context.Background()
	var out seeded
	err := s.Read(ctx, func(q *sqlc.Queries) (err error) {
		if out.accounts, err = q.ListAccounts(ctx); err != nil {
			return err
		}
		if out.rooms, err = q.ListClassrooms(ctx); err != nil {
			return err
		}
		for _, r := range out.rooms {
			hs, err := q.ListHostsByClassroom(ctx, r.ID)
			if err != nil {
				return err
			}
			out.hosts = append(out.hosts, hs...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDevSeedCreates(t *testing.T) {
	s := openStore(t)
	if err := devSeed(context.Background(), s, writeHosts(t, hostsJSON)); err != nil {
		t.Fatal(err)
	}
	got := readSeeded(t, s)
	if len(got.accounts) != 2 || len(got.rooms) != 1 || len(got.hosts) != 2 {
		t.Fatalf("accounts=%d rooms=%d hosts=%d", len(got.accounts), len(got.rooms), len(got.hosts))
	}
	byLabel := map[string]sqlc.Account{}
	for _, a := range got.accounts {
		byLabel[a.Label] = a
	}
	if a := byLabel["Teacher"]; a.Username != "teacher" || a.Role != "manage" {
		t.Errorf("teacher = %+v", a)
	}
	if a := byLabel["Student"]; a.Username != "student" || a.Role != "target" {
		t.Errorf("student = %+v", a)
	}
	room := got.rooms[0]
	if room.Name != seedClassroom || room.GridRows != 2 || room.GridCols != 3 || room.DefaultDest != "{home}/Desktop" {
		t.Errorf("classroom = %+v", room)
	}
	if room.ManageAccountID == nil || *room.ManageAccountID != byLabel["Teacher"].ID ||
		room.TargetAccountID == nil || *room.TargetAccountID != byLabel["Student"].ID {
		t.Errorf("account links wrong: %+v", room)
	}
	for i, h := range got.hosts {
		if h.Address == nil || *h.Address != "127.0.0.1" || h.Enabled != 1 || h.GridRow == nil || *h.GridRow != 0 || h.GridCol == nil || *h.GridCol != int64(i) {
			t.Errorf("host %d = %+v", i, h)
		}
	}
	if got.hosts[0].Port != 2201 || got.hosts[1].Port != 2202 {
		t.Errorf("ports = %d, %d", got.hosts[0].Port, got.hosts[1].Port)
	}
}

func TestDevSeedGridGrowsWithHosts(t *testing.T) {
	s := openStore(t)
	var hosts []string
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		hosts = append(hosts, `{"name":"`+n+`","host":"h","port":22}`)
	}
	body := `{"hosts":[` + strings.Join(hosts, ",") + `],"manage":{"user":"m"},"target":{"user":"t"}}`
	if err := devSeed(context.Background(), s, writeHosts(t, body)); err != nil {
		t.Fatal(err)
	}
	if got := readSeeded(t, s); got.rooms[0].GridCols != 5 {
		t.Errorf("cols = %d, want 5", got.rooms[0].GridCols)
	}
}

func TestDevSeedIsIdempotentAndUpdates(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	if err := devSeed(ctx, s, writeHosts(t, hostsJSON)); err != nil {
		t.Fatal(err)
	}
	if err := devSeed(ctx, s, writeHosts(t, hostsJSON)); err != nil {
		t.Fatalf("second run: %v", err)
	}
	got := readSeeded(t, s)
	if len(got.accounts) != 2 || len(got.rooms) != 1 || len(got.hosts) != 2 {
		t.Fatalf("not idempotent: accounts=%d rooms=%d hosts=%d", len(got.accounts), len(got.rooms), len(got.hosts))
	}
	first := got

	// New user names and a new port are written to the existing rows.
	changed := `{
	  "hosts": [
	    {"name": "rc101", "host": "10.0.0.9", "port": 3301},
	    {"name": "rc102", "host": "127.0.0.1", "port": 2202},
	    {"name": "rc103", "host": "127.0.0.1", "port": 2203}
	  ],
	  "manage": {"user": "prof"},
	  "target": {"user": "pupil"}
	}`
	if err := devSeed(ctx, s, writeHosts(t, changed)); err != nil {
		t.Fatalf("third run: %v", err)
	}
	got = readSeeded(t, s)
	if len(got.accounts) != 2 || len(got.rooms) != 1 {
		t.Fatalf("rows duplicated: accounts=%d rooms=%d", len(got.accounts), len(got.rooms))
	}
	for _, a := range got.accounts {
		switch a.Label {
		case "Teacher":
			if a.Username != "prof" {
				t.Errorf("teacher user = %q", a.Username)
			}
		case "Student":
			if a.Username != "pupil" {
				t.Errorf("student user = %q", a.Username)
			}
		}
	}
	// rc101 is updated, rc102 is kept, rc103 is new.
	if len(got.hosts) != 3 {
		t.Fatalf("hosts = %d, want 3", len(got.hosts))
	}
	byName := map[string]sqlc.Host{}
	for _, h := range got.hosts {
		byName[h.Hostname] = h
	}
	rc101 := byName["rc101"]
	if rc101.ID != first.hosts[0].ID || *rc101.Address != "10.0.0.9" || rc101.Port != 3301 {
		t.Errorf("rc101 = %+v", rc101)
	}
	if h, ok := byName["rc103"]; !ok || h.Port != 2203 {
		t.Errorf("rc103 = %+v", h)
	}
}

func TestDevSeedErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("missing file does nothing", func(t *testing.T) {
		t.Parallel()
		s := openStore(t)
		if err := devSeed(ctx, s, filepath.Join(t.TempDir(), "nope.json")); err != nil {
			t.Fatalf("err = %v", err)
		}
		if got := readSeeded(t, s); len(got.accounts)+len(got.rooms)+len(got.hosts) != 0 {
			t.Errorf("rows were made: %+v", got)
		}
	})
	t.Run("path is a folder", func(t *testing.T) {
		t.Parallel()
		if err := devSeed(ctx, openStore(t), t.TempDir()); err == nil {
			t.Error("want error")
		}
	})
	t.Run("bad json", func(t *testing.T) {
		t.Parallel()
		err := devSeed(ctx, openStore(t), writeHosts(t, "{not json"))
		if err == nil || !strings.Contains(err.Error(), "bad ") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("no hosts", func(t *testing.T) {
		t.Parallel()
		err := devSeed(ctx, openStore(t), writeHosts(t, `{"hosts":[],"manage":{"user":"m"},"target":{"user":"t"}}`))
		if err == nil || !strings.Contains(err.Error(), "no hosts") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("closed store", func(t *testing.T) {
		t.Parallel()
		s := openStore(t)
		_ = s.Close()
		err := devSeed(ctx, s, writeHosts(t, hostsJSON))
		if err == nil || !strings.Contains(err.Error(), "dev seed") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("rolls back on failure", func(t *testing.T) {
		t.Parallel()
		s := openStore(t)
		// An empty user name violates a check or not-null rule, or is accepted:
		// either way no half-made state may stay.
		body := `{"hosts":[{"name":"a","host":"h","port":22},{"name":"a","host":"h","port":22}],"manage":{"user":"m"},"target":{"user":"t"}}`
		err := devSeed(ctx, s, writeHosts(t, body))
		got := readSeeded(t, s)
		if err != nil && len(got.accounts)+len(got.rooms)+len(got.hosts) != 0 {
			t.Errorf("partial state after error %v: %+v", err, got)
		}
	})
}

func TestTestHostsPath(t *testing.T) {
	t.Run("env wins", func(t *testing.T) {
		t.Setenv("RCM_TEST_HOSTS", "/custom/hosts.json")
		if got := testHostsPath("/data/rc59.db"); got != "/custom/hosts.json" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("file next to the database", func(t *testing.T) {
		t.Setenv("RCM_TEST_HOSTS", "")
		dir := t.TempDir()
		want := filepath.Join(dir, "testhosts.json")
		if err := os.WriteFile(want, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := testHostsPath(filepath.Join(dir, "rc59.db")); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("fallback", func(t *testing.T) {
		t.Setenv("RCM_TEST_HOSTS", "")
		got := testHostsPath(filepath.Join(t.TempDir(), "rc59.db"))
		if want := filepath.Join(".dev", "testhosts.json"); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestFileExists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !fileExists(f) || !fileExists(dir) || fileExists(filepath.Join(dir, "nope")) {
		t.Error("fileExists wrong")
	}
}
