//go:build integration

package status_test

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/status"
	"github.com/dusansimic/rc59-manager/backend/internal/testenv"
)

// TestStatusOffline uses its own throwaway container, so the shared test
// classroom stays up.
func TestStatusOffline(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}
	env := testenv.Load(t)
	name := env.Hosts[0].Name + "-status"
	_ = exec.Command("docker", "rm", "-f", name).Run()
	out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::22", "rcm-sshd:dev").CombinedOutput()
	if err != nil {
		t.Skipf("cannot start the throwaway container: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	pout, err := exec.Command("docker", "port", name, "22/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Fields(string(pout))[0]
	port, err := strconv.Atoi(line[strings.LastIndex(line, ":")+1:])
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	store, room, _ := setup(t)
	var hostID int64
	addr := "127.0.0.1"
	if err := store.Write(ctx, func(q *sqlc.Queries) error {
		h, err := q.CreateHost(ctx, sqlc.CreateHostParams{ClassroomID: room, Hostname: "throwaway", Address: &addr, Port: int64(port), Enabled: 1})
		hostID = h.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	pr := status.New(store)
	t.Cleanup(pr.Close)
	pr.Interval = func(context.Context) time.Duration { return 5 * time.Second }
	_, sub, err := pr.Subscribe(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	waitState := func(want rcmv1.HostState, within time.Duration) time.Duration {
		t.Helper()
		start := time.Now()
		c, cancel := context.WithTimeout(ctx, within)
		defer cancel()
		for {
			ch, err := sub.Next(c)
			if err != nil {
				t.Fatalf("no %v within %v: %v", want, within, err)
			}
			for _, s := range ch {
				if s.HostId == hostID && s.State == want {
					return time.Since(start)
				}
			}
		}
	}
	waitState(rcmv1.HostState_HOST_STATE_ONLINE, 20*time.Second)
	if out, err := exec.Command("docker", "stop", "-t", "1", name).CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %v %s", err, out)
	}
	took := waitState(rcmv1.HostState_HOST_STATE_OFFLINE, 20*time.Second)
	t.Logf("offline reported %v after the stop", took)
}
