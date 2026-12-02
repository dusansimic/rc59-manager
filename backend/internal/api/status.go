package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/status"
)

type statusServer struct {
	prober *status.Prober
}

func (s *statusServer) WatchStatus(ctx context.Context, req *connect.Request[rcmv1.WatchStatusRequest], stream *connect.ServerStream[rcmv1.WatchStatusResponse]) error {
	snap, sub, err := s.prober.Subscribe(ctx, req.Msg.GetClassroomId())
	if errors.Is(err, status.ErrNotFound) {
		return notFound("classroom")
	}
	if err != nil {
		return internalErr(ctx, "WatchStatus", err)
	}
	defer sub.Close()
	if err := stream.Send(&rcmv1.WatchStatusResponse{Snapshot: true, Statuses: snap}); err != nil {
		return err
	}
	for {
		changes, err := sub.Next(ctx)
		if err != nil {
			return err
		}
		if err := stream.Send(&rcmv1.WatchStatusResponse{Statuses: changes}); err != nil {
			return err
		}
	}
}
