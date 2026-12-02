// Package testenv reads the fake classroom description made by
// `mise run testenv:up` (.dev/testhosts.json, or the file in RCM_TEST_HOSTS).
package testenv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Host is one test sshd container.
type Host struct {
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Cred is a user name and password.
type Cred struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

// Env is the content of testhosts.json.
type Env struct {
	Hosts  []Host `json:"hosts"`
	Manage Cred   `json:"manage"` // in the sudo group
	Target Cred   `json:"target"` // plain user
	NoSudo Cred   `json:"nosudo"` // can log in, not in sudoers
}

// Load reads the file. It skips the test when the file is missing.
func Load(t testing.TB) *Env {
	t.Helper()
	path := os.Getenv("RCM_TEST_HOSTS")
	if path == "" {
		_, file, _, _ := runtime.Caller(0)
		path = filepath.Join(filepath.Dir(file), "..", "..", "..", ".dev", "testhosts.json")
	}
	b, err := os.ReadFile(path) //nolint:gosec // path comes from the test environment
	if err != nil {
		t.Skipf("fake classroom is not running (%v); run `mise run testenv:up`", err)
	}
	var e Env
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatalf("bad %s: %v", path, err)
	}
	if len(e.Hosts) == 0 {
		t.Fatalf("no hosts in %s", path)
	}
	return &e
}
