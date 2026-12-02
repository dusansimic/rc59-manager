package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	"github.com/dusansimic/rc59-manager/backend/internal/testenv"
)

const seedClassroom = "TEST"

// testHostsPath finds the test host description: RCM_TEST_HOSTS, else
// testhosts.json next to the database, else .dev/testhosts.json.
func testHostsPath(dbPath string) string {
	if p := os.Getenv("RCM_TEST_HOSTS"); p != "" {
		return p
	}
	if p := filepath.Join(filepath.Dir(dbPath), "testhosts.json"); fileExists(p) {
		return p
	}
	return filepath.Join(".dev", "testhosts.json")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// devSeed makes the accounts Teacher and Student and the classroom TEST with
// the hosts of the fake classroom. It can run many times: it updates what
// exists. It does nothing when the description file is missing.
func devSeed(ctx context.Context, store *db.Store, path string) error {
	b, err := os.ReadFile(path) //nolint:gosec // dev option, path comes from the user
	if errors.Is(err, fs.ErrNotExist) {
		slog.Warn("--dev-seed: no test hosts file, nothing seeded (run `mise run testenv:up`)", "path", path)
		return nil
	}
	if err != nil {
		return err
	}
	var env struct {
		Hosts  []testenv.Host `json:"hosts"`
		Manage testenv.Cred   `json:"manage"`
		Target testenv.Cred   `json:"target"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return fmt.Errorf("bad %s: %w", path, err)
	}
	if len(env.Hosts) == 0 {
		return fmt.Errorf("no hosts in %s", path)
	}
	err = store.Tx(ctx, func(q *sqlc.Queries) error {
		accounts, err := q.ListAccounts(ctx)
		if err != nil {
			return err
		}
		ensure := func(label, user, role string) (int64, error) {
			for _, a := range accounts {
				if a.Label == label {
					if a.Username != user || a.Role != role {
						_, err := q.UpdateAccount(ctx, sqlc.UpdateAccountParams{ID: a.ID, Label: label, Username: user, Role: role})
						return a.ID, err
					}
					return a.ID, nil
				}
			}
			a, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: label, Username: user, Role: role})
			return a.ID, err
		}
		manage, err := ensure("Teacher", env.Manage.User, "manage")
		if err != nil {
			return err
		}
		target, err := ensure("Student", env.Target.User, "target")
		if err != nil {
			return err
		}

		rooms, err := q.ListClassrooms(ctx)
		if err != nil {
			return err
		}
		var classroom int64
		for _, r := range rooms {
			if r.Name == seedClassroom {
				classroom = r.ID
			}
		}
		cols := int64(max(len(env.Hosts), 3))
		if classroom == 0 {
			c, err := q.CreateClassroom(ctx, sqlc.CreateClassroomParams{
				Name: seedClassroom, GridRows: 2, GridCols: cols,
				ManageAccountID: &manage, TargetAccountID: &target, DefaultDest: "{home}/Desktop",
			})
			if err != nil {
				return err
			}
			classroom = c.ID
		} else if _, err := q.UpdateClassroom(ctx, sqlc.UpdateClassroomParams{
			ID: classroom, Name: seedClassroom, ManageAccountID: &manage, TargetAccountID: &target, DefaultDest: "{home}/Desktop",
		}); err != nil {
			return err
		}

		hosts, err := q.ListHostsByClassroom(ctx, classroom)
		if err != nil {
			return err
		}
		byName := map[string]sqlc.Host{}
		for _, h := range hosts {
			byName[h.Hostname] = h
		}
		for i, th := range env.Hosts {
			addr := th.Host
			if h, ok := byName[th.Name]; ok {
				if _, err := q.UpdateHost(ctx, sqlc.UpdateHostParams{
					ID: h.ID, Hostname: h.Hostname, Address: &addr, Port: int64(th.Port), Label: h.Label, Enabled: 1,
				}); err != nil {
					return err
				}
				continue
			}
			row, col := int64(0), int64(i)
			if _, err := q.CreateHost(ctx, sqlc.CreateHostParams{
				ClassroomID: classroom, Hostname: th.Name, Address: &addr, Port: int64(th.Port),
				GridRow: &row, GridCol: &col, Enabled: 1,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("dev seed: %w", err)
	}
	slog.Info("dev seed done", "classroom", seedClassroom, "hosts", len(env.Hosts))
	return nil
}
