package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
)

// Settings holds all keys of the settings table.
type Settings struct {
	Concurrency     int    // parallel hosts per job
	SSHTimeoutS     int    // SSH connect timeout
	JobTimeoutS     int    // timeout for one host in one job
	ExecTimeoutS    int    // default exec job timeout
	IdleLockMin     int    // minutes of idle time before passwords are wiped
	StatusIntervalS int    // status probe interval
	CollectRoot     string // local folder for collected files ("~" is the home folder)
	OutputCapKB     int    // stored output per stream
}

// DefaultSettings returns the default values.
func DefaultSettings() Settings {
	return Settings{
		Concurrency:     8,
		SSHTimeoutS:     10,
		JobTimeoutS:     600,
		ExecTimeoutS:    60,
		IdleLockMin:     60,
		StatusIntervalS: 15,
		CollectRoot:     "~/rc59-collected",
		OutputCapKB:     64,
	}
}

// Validate checks all ranges.
func (s Settings) Validate() error {
	checks := []struct {
		name      string
		v, lo, hi int
	}{
		{"concurrency", s.Concurrency, 1, 32},
		{"ssh_timeout_s", s.SSHTimeoutS, 1, 120},
		{"job_timeout_s", s.JobTimeoutS, 10, 86400},
		{"exec_timeout_s", s.ExecTimeoutS, 1, 86400},
		{"idle_lock_min", s.IdleLockMin, 1, 1440},
		{"status_interval_s", s.StatusIntervalS, 5, 3600},
		{"output_cap_kb", s.OutputCapKB, 1, 4096},
	}
	var errs []error
	for _, c := range checks {
		if c.v < c.lo || c.v > c.hi {
			errs = append(errs, fmt.Errorf("%s must be between %d and %d", c.name, c.lo, c.hi))
		}
	}
	if strings.TrimSpace(s.CollectRoot) == "" {
		errs = append(errs, errors.New("collect_root must not be empty"))
	}
	return errors.Join(errs...)
}

// ExpandCollectRoot returns CollectRoot with a leading "~" replaced by the home folder.
func (s Settings) ExpandCollectRoot() (string, error) {
	p := s.CollectRoot
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return filepath.Clean(p), nil
}

func (s Settings) pairs() [][2]string {
	return [][2]string{
		{"concurrency", strconv.Itoa(s.Concurrency)},
		{"ssh_timeout_s", strconv.Itoa(s.SSHTimeoutS)},
		{"job_timeout_s", strconv.Itoa(s.JobTimeoutS)},
		{"exec_timeout_s", strconv.Itoa(s.ExecTimeoutS)},
		{"idle_lock_min", strconv.Itoa(s.IdleLockMin)},
		{"status_interval_s", strconv.Itoa(s.StatusIntervalS)},
		{"collect_root", s.CollectRoot},
		{"output_cap_kb", strconv.Itoa(s.OutputCapKB)},
	}
}

// LoadSettings reads the settings. Missing or unreadable keys use the default.
func (s *Store) LoadSettings(ctx context.Context) (Settings, error) {
	out := DefaultSettings()
	var rows []sqlc.Setting
	if err := s.Read(ctx, func(q *sqlc.Queries) (err error) {
		rows, err = q.ListSettings(ctx)
		return err
	}); err != nil {
		return out, fmt.Errorf("load settings: %w", err)
	}
	ints := map[string]*int{
		"concurrency":       &out.Concurrency,
		"ssh_timeout_s":     &out.SSHTimeoutS,
		"job_timeout_s":     &out.JobTimeoutS,
		"exec_timeout_s":    &out.ExecTimeoutS,
		"idle_lock_min":     &out.IdleLockMin,
		"status_interval_s": &out.StatusIntervalS,
		"output_cap_kb":     &out.OutputCapKB,
	}
	for _, r := range rows {
		if r.Key == "collect_root" {
			if strings.TrimSpace(r.Value) != "" {
				out.CollectRoot = r.Value
			}
			continue
		}
		if p, ok := ints[r.Key]; ok {
			if n, err := strconv.Atoi(r.Value); err == nil {
				*p = n
			}
		}
	}
	return out, nil
}

// SaveSettings validates and writes all settings in one transaction.
func (s *Store) SaveSettings(ctx context.Context, in Settings) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return s.Tx(ctx, func(q *sqlc.Queries) error {
		for _, kv := range in.pairs() {
			if err := q.SetSetting(ctx, sqlc.SetSettingParams{Key: kv[0], Value: kv[1]}); err != nil {
				return err
			}
		}
		return nil
	})
}
