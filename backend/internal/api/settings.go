package api

import (
	"context"
	"time"

	"connectrpc.com/connect"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
)

type settingsServer struct {
	store *db.Store
	kr    *keyring.Keyring
}

func toSettingsProto(s db.Settings) *rcmv1.Settings {
	return &rcmv1.Settings{
		Concurrency:     int32(s.Concurrency),
		SshTimeoutS:     int32(s.SSHTimeoutS),
		JobTimeoutS:     int32(s.JobTimeoutS),
		ExecTimeoutS:    int32(s.ExecTimeoutS),
		IdleLockMin:     int32(s.IdleLockMin),
		StatusIntervalS: int32(s.StatusIntervalS),
		CollectRoot:     s.CollectRoot,
		OutputCapKb:     int32(s.OutputCapKB),
	}
}

func fromSettingsProto(p *rcmv1.Settings) db.Settings {
	return db.Settings{
		Concurrency:     int(p.GetConcurrency()),
		SSHTimeoutS:     int(p.GetSshTimeoutS()),
		JobTimeoutS:     int(p.GetJobTimeoutS()),
		ExecTimeoutS:    int(p.GetExecTimeoutS()),
		IdleLockMin:     int(p.GetIdleLockMin()),
		StatusIntervalS: int(p.GetStatusIntervalS()),
		CollectRoot:     p.GetCollectRoot(),
		OutputCapKB:     int(p.GetOutputCapKb()),
	}
}

func (s *settingsServer) GetSettings(ctx context.Context, _ *connect.Request[rcmv1.GetSettingsRequest]) (*connect.Response[rcmv1.GetSettingsResponse], error) {
	cur, err := s.store.LoadSettings(ctx)
	if err != nil {
		return nil, internalErr(ctx, "GetSettings", err)
	}
	return connect.NewResponse(&rcmv1.GetSettingsResponse{Settings: toSettingsProto(cur)}), nil
}

func (s *settingsServer) UpdateSettings(ctx context.Context, req *connect.Request[rcmv1.UpdateSettingsRequest]) (*connect.Response[rcmv1.UpdateSettingsResponse], error) {
	if req.Msg.GetSettings() == nil {
		return nil, invalid("settings are required")
	}
	in := fromSettingsProto(req.Msg.GetSettings())
	if err := in.Validate(); err != nil {
		return nil, invalid(err.Error())
	}
	if err := s.store.SaveSettings(ctx, in); err != nil {
		return nil, internalErr(ctx, "UpdateSettings", err)
	}
	if s.kr != nil {
		s.kr.SetIdle(time.Duration(in.IdleLockMin) * time.Minute)
	}
	return connect.NewResponse(&rcmv1.UpdateSettingsResponse{Settings: toSettingsProto(in)}), nil
}

func (s *settingsServer) ListKnownHosts(ctx context.Context, _ *connect.Request[rcmv1.ListKnownHostsRequest]) (*connect.Response[rcmv1.ListKnownHostsResponse], error) {
	var rows []sqlc.KnownHost
	if err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		rows, err = q.ListKnownHosts(ctx)
		return err
	}); err != nil {
		return nil, internalErr(ctx, "ListKnownHosts", err)
	}
	out := make([]*rcmv1.KnownHost, 0, len(rows))
	for _, k := range rows {
		out = append(out, &rcmv1.KnownHost{
			Endpoint:    k.Endpoint,
			KeyType:     k.KeyType,
			Fingerprint: k.Fingerprint,
			FirstSeen:   parseTS(k.FirstSeen),
			LastSeen:    parseTS(k.LastSeen),
		})
	}
	return connect.NewResponse(&rcmv1.ListKnownHostsResponse{KnownHosts: out}), nil
}

func (s *settingsServer) ForgetKnownHost(ctx context.Context, req *connect.Request[rcmv1.ForgetKnownHostRequest]) (*connect.Response[rcmv1.ForgetKnownHostResponse], error) {
	if req.Msg.GetEndpoint() == "" {
		return nil, invalid("endpoint is required")
	}
	var n int64
	if err := s.store.Write(ctx, func(q *sqlc.Queries) (err error) {
		n, err = q.DeleteKnownHost(ctx, req.Msg.GetEndpoint())
		return err
	}); err != nil {
		return nil, internalErr(ctx, "ForgetKnownHost", err)
	}
	if n == 0 {
		return nil, notFound("known host")
	}
	return connect.NewResponse(&rcmv1.ForgetKnownHostResponse{}), nil
}
