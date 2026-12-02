package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

type accountServer struct {
	store *db.Store
}

func roleToDB(r rcmv1.AccountRole) (string, bool) {
	switch r {
	case rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE:
		return "manage", true
	case rcmv1.AccountRole_ACCOUNT_ROLE_TARGET:
		return "target", true
	default:
		return "", false
	}
}

func roleFromDB(s string) rcmv1.AccountRole {
	switch s {
	case "manage":
		return rcmv1.AccountRole_ACCOUNT_ROLE_MANAGE
	case "target":
		return rcmv1.AccountRole_ACCOUNT_ROLE_TARGET
	default:
		return rcmv1.AccountRole_ACCOUNT_ROLE_UNSPECIFIED
	}
}

func toAccount(a sqlc.Account) *rcmv1.Account {
	return &rcmv1.Account{Id: a.ID, Label: a.Label, Username: a.Username, Role: roleFromDB(a.Role)}
}

// validateAccount returns the cleaned label, username and DB role.
func validateAccount(label, username string, role rcmv1.AccountRole) (string, string, string, error) {
	label = strings.TrimSpace(label)
	if label == "" || len(label) > 64 {
		return "", "", "", invalid("label must have 1 to 64 characters")
	}
	username = strings.TrimSpace(username)
	if !ValidUsername(username) {
		return "", "", "", invalid("username is not valid")
	}
	r, ok := roleToDB(role)
	if !ok {
		return "", "", "", invalid("role must be manage or target")
	}
	return label, username, r, nil
}

func accountWriteErr(ctx context.Context, op string, err error) error {
	switch {
	case db.IsNotFound(err):
		return notFound("account")
	case db.IsUnique(err):
		return connect.NewError(connect.CodeAlreadyExists, errString("an account with this label exists"))
	default:
		return internalErr(ctx, op, err)
	}
}

func (s *accountServer) ListAccounts(ctx context.Context, _ *connect.Request[rcmv1.ListAccountsRequest]) (*connect.Response[rcmv1.ListAccountsResponse], error) {
	var rows []sqlc.Account
	if err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		rows, err = q.ListAccounts(ctx)
		return err
	}); err != nil {
		return nil, internalErr(ctx, "ListAccounts", err)
	}
	out := make([]*rcmv1.Account, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAccount(a))
	}
	return connect.NewResponse(&rcmv1.ListAccountsResponse{Accounts: out}), nil
}

func (s *accountServer) CreateAccount(ctx context.Context, req *connect.Request[rcmv1.CreateAccountRequest]) (*connect.Response[rcmv1.CreateAccountResponse], error) {
	label, username, role, err := validateAccount(req.Msg.GetLabel(), req.Msg.GetUsername(), req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	var acc sqlc.Account
	if err := s.store.Write(ctx, func(q *sqlc.Queries) (err error) {
		acc, err = q.CreateAccount(ctx, sqlc.CreateAccountParams{Label: label, Username: username, Role: role})
		return err
	}); err != nil {
		return nil, accountWriteErr(ctx, "CreateAccount", err)
	}
	return connect.NewResponse(&rcmv1.CreateAccountResponse{Account: toAccount(acc)}), nil
}

func (s *accountServer) UpdateAccount(ctx context.Context, req *connect.Request[rcmv1.UpdateAccountRequest]) (*connect.Response[rcmv1.UpdateAccountResponse], error) {
	label, username, role, err := validateAccount(req.Msg.GetLabel(), req.Msg.GetUsername(), req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	var acc sqlc.Account
	if err := s.store.Write(ctx, func(q *sqlc.Queries) (err error) {
		acc, err = q.UpdateAccount(ctx, sqlc.UpdateAccountParams{Label: label, Username: username, Role: role, ID: req.Msg.GetId()})
		return err
	}); err != nil {
		return nil, accountWriteErr(ctx, "UpdateAccount", err)
	}
	return connect.NewResponse(&rcmv1.UpdateAccountResponse{Account: toAccount(acc)}), nil
}

func (s *accountServer) DeleteAccount(ctx context.Context, req *connect.Request[rcmv1.DeleteAccountRequest]) (*connect.Response[rcmv1.DeleteAccountResponse], error) {
	var n int64
	if err := s.store.Write(ctx, func(q *sqlc.Queries) (err error) {
		n, err = q.DeleteAccount(ctx, req.Msg.GetId())
		return err
	}); err != nil {
		return nil, internalErr(ctx, "DeleteAccount", err)
	}
	if n == 0 {
		return nil, notFound("account")
	}
	return connect.NewResponse(&rcmv1.DeleteAccountResponse{}), nil
}
