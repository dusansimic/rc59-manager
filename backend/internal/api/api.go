// Package api holds the ConnectRPC handlers.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1/rcmv1connect"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/status"
)

// Option changes what New builds.
type Option func(*deps)

type deps struct {
	runner *jobs.Runner
	prober *status.Prober
}

// WithRunner sets the job runner. Without it New makes one that uses SSH.
func WithRunner(r *jobs.Runner) Option { return func(d *deps) { d.runner = r } }

// WithProber sets the status prober. Without it New makes one.
func WithProber(p *status.Prober) Option { return func(d *deps) { d.prober = p } }

// New returns a mux with all service handlers mounted at their Connect
// paths (for example /rcm.v1.AccountService/ListAccounts) and the database
// download and upload (GET /db/export, POST /db/import). The caller mounts
// it under /api/. The keyring holds the unlocked passwords and is shared with
// the job runner.
func New(store *db.Store, kr *keyring.Keyring, opts ...Option) *http.ServeMux {
	var d deps
	for _, o := range opts {
		o(&d)
	}
	if d.runner == nil {
		d.runner = jobs.NewRunner(store, kr, nil)
	}
	if d.prober == nil {
		d.prober = status.New(store)
	}
	mux := http.NewServeMux()
	mount := func(path string, h http.Handler) { mux.Handle(path, h) }

	mount(rcmv1connect.NewAccountServiceHandler(&accountServer{store: store}))
	mount(rcmv1connect.NewClassroomServiceHandler(&classroomServer{store: store}))
	mount(rcmv1connect.NewSessionServiceHandler(&sessionServer{store: store, kr: kr}))
	mount(rcmv1connect.NewSettingsServiceHandler(&settingsServer{store: store, kr: kr}))
	mount(rcmv1connect.NewLocalFsServiceHandler(fsServer{}))
	mount(rcmv1connect.NewJobServiceHandler(&jobServer{store: store, runner: d.runner}))
	mount(rcmv1connect.NewStatusServiceHandler(&statusServer{prober: d.prober}))
	dbHandlers(mux, store, kr)
	return mux
}

// internalErr logs err and returns a generic Internal error (no details leak).
func internalErr(ctx context.Context, op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, err)
	}
	slog.ErrorContext(ctx, "request failed", "op", op, "err", err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}

func invalid(msg string) error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New(msg))
}

func notFound(what string) error {
	return connect.NewError(connect.CodeNotFound, errors.New(what+" not found"))
}

func ptr[T any](v T) *T { return &v }

func ptrConv[A, B ~int32 | ~int64](p *A) *B {
	if p == nil {
		return nil
	}
	v := B(*p)
	return &v
}

func parseTS(s string) *timestamppb.Timestamp {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return timestamppb.New(t)
		}
	}
	return nil
}

func errString(s string) error { return errors.New(s) }
