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

func TestSession(t *testing.T) {
	ctx := context.Background()
	s, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	kr := keyring.New(time.Hour, nil)
	srv := httptest.NewServer(api.New(s, kr))
	t.Cleanup(srv.Close)
	acc := rcmv1connect.NewAccountServiceClient(http.DefaultClient, srv.URL)
	ses := rcmv1connect.NewSessionServiceClient(http.DefaultClient, srv.URL)
	set := rcmv1connect.NewSettingsServiceClient(http.DefaultClient, srv.URL)

	r, err := acc.CreateAccount(ctx, connect.NewRequest(&rcmv1.CreateAccountRequest{Label: "T", Username: "teacher", Role: rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE}))
	if err != nil {
		t.Fatal(err)
	}
	id := r.Msg.Account.Id

	if _, err := ses.Unlock(ctx, connect.NewRequest(&rcmv1.UnlockRequest{AccountId: 999, Password: "x"})); code(err) != connect.CodeNotFound {
		t.Errorf("unknown account: %v", err)
	}
	if _, err := ses.Unlock(ctx, connect.NewRequest(&rcmv1.UnlockRequest{AccountId: id})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("empty password: %v", err)
	}
	host := int64(1)
	if _, err := ses.Unlock(ctx, connect.NewRequest(&rcmv1.UnlockRequest{AccountId: id, Password: "x", VerifyHostId: &host})); code(err) != connect.CodeNotFound {
		t.Errorf("verify_host_id of a missing host: %v", err)
	}
	u, err := ses.Unlock(ctx, connect.NewRequest(&rcmv1.UnlockRequest{AccountId: id, Password: "pw"}))
	if err != nil || len(u.Msg.Sessions) != 1 || !u.Msg.Sessions[0].Unlocked || u.Msg.Sessions[0].ExpiresAt == nil {
		t.Fatalf("unlock: %v %v", u, err)
	}
	if pw, err := kr.Get(id); err != nil || string(pw) != "pw" {
		t.Fatalf("keyring: %q %v", pw, err)
	}
	g, _ := ses.GetSessionState(ctx, connect.NewRequest(&rcmv1.GetSessionStateRequest{}))
	if len(g.Msg.Sessions) != 1 {
		t.Errorf("state: %v", g.Msg)
	}
	// Changing the idle time in settings reaches the keyring.
	cur, _ := set.GetSettings(ctx, connect.NewRequest(&rcmv1.GetSettingsRequest{}))
	cur.Msg.Settings.IdleLockMin = 5
	if _, err := set.UpdateSettings(ctx, connect.NewRequest(&rcmv1.UpdateSettingsRequest{Settings: cur.Msg.Settings})); err != nil {
		t.Fatal(err)
	}
	if kr.Idle() != 5*time.Minute {
		t.Errorf("idle = %v", kr.Idle())
	}
	l, err := ses.Lock(ctx, connect.NewRequest(&rcmv1.LockRequest{AccountId: &id}))
	if err != nil || len(l.Msg.Sessions) != 0 {
		t.Fatalf("lock: %v %v", l, err)
	}
	_, _ = ses.Unlock(ctx, connect.NewRequest(&rcmv1.UnlockRequest{AccountId: id, Password: "pw"}))
	l, err = ses.Lock(ctx, connect.NewRequest(&rcmv1.LockRequest{}))
	if err != nil || len(l.Msg.Sessions) != 0 || kr.Has(id) {
		t.Fatalf("lock all: %v %v", l, err)
	}
}
