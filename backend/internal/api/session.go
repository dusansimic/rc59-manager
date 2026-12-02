package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
)

var errHostNotFound = errors.New("host not found")

type sessionServer struct {
	store *db.Store
	kr    *keyring.Keyring
}

func (s *sessionServer) sessions() []*rcmv1.AccountSession {
	st := s.kr.State()
	out := make([]*rcmv1.AccountSession, 0, len(st))
	for _, x := range st {
		out = append(out, &rcmv1.AccountSession{
			AccountId: x.AccountID,
			Unlocked:  true,
			ExpiresAt: timestamppb.New(x.ExpiresAt),
		})
	}
	return out
}

// Unlock stores the password in memory. Any account may be unlocked; the
// jobs check the role when they start.
func (s *sessionServer) Unlock(ctx context.Context, req *connect.Request[rcmv1.UnlockRequest]) (*connect.Response[rcmv1.UnlockResponse], error) {
	m := req.Msg
	if m.GetPassword() == "" {
		return nil, invalid("password is required")
	}
	var acc sqlc.Account
	var host sqlc.Host
	err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		if acc, err = q.GetAccount(ctx, m.GetAccountId()); err != nil {
			return err
		}
		if m.VerifyHostId != nil {
			host, err = q.GetHost(ctx, m.GetVerifyHostId())
			if db.IsNotFound(err) {
				return errHostNotFound
			}
		}
		return err
	})
	if errors.Is(err, errHostNotFound) {
		return nil, notFound("host")
	}
	if db.IsNotFound(err) {
		return nil, notFound("account")
	}
	if err != nil {
		return nil, internalErr(ctx, "Unlock", err)
	}
	pw := []byte(m.GetPassword())
	if m.VerifyHostId != nil {
		// Nothing is stored when the check fails. The error text is "CODE: message".
		// The code is Aborted, not FailedPrecondition: that one opens the unlock dialog.
		if err := jobs.CheckLogin(ctx, s.store, host, acc, pw); err != nil {
			keyring.Wipe(pw)
			code := connect.CodeAborted
			if errors.Is(ctx.Err(), context.Canceled) {
				code = connect.CodeCanceled
			}
			ce := connect.NewError(code, errors.New(jobs.FormatError(err)))
			ce.Meta().Set("Rcm-Error", string(jobs.ErrorCode(err)))
			return nil, ce
		}
	}
	s.kr.Unlock(m.GetAccountId(), pw)
	keyring.Wipe(pw)
	return connect.NewResponse(&rcmv1.UnlockResponse{Sessions: s.sessions()}), nil
}

func (s *sessionServer) Lock(_ context.Context, req *connect.Request[rcmv1.LockRequest]) (*connect.Response[rcmv1.LockResponse], error) {
	if req.Msg.AccountId != nil {
		s.kr.Lock(req.Msg.GetAccountId())
	} else {
		s.kr.LockAll()
	}
	return connect.NewResponse(&rcmv1.LockResponse{Sessions: s.sessions()}), nil
}

func (s *sessionServer) GetSessionState(_ context.Context, _ *connect.Request[rcmv1.GetSessionStateRequest]) (*connect.Response[rcmv1.GetSessionStateResponse], error) {
	return connect.NewResponse(&rcmv1.GetSessionStateResponse{Sessions: s.sessions()}), nil
}
