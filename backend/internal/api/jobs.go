package api

import (
	"context"
	"errors"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/db/sqlc"
	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
)

type jobServer struct {
	store  *db.Store
	runner *jobs.Runner
}

// startErr maps the errors of Runner.Start to Connect errors. LOCKED is a
// FailedPrecondition: the frontend opens the unlock dialog for it.
func startErr(ctx context.Context, op string, err error) error {
	var (
		le *jobs.LockedError
		ve *jobs.ValidationError
		ne *jobs.NotFoundError
	)
	switch {
	case errors.As(err, &le):
		ce := connect.NewError(connect.CodeFailedPrecondition, err)
		ce.Meta().Set("Rcm-Error", "LOCKED")
		return ce
	case errors.As(err, &ve):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.As(err, &ne):
		return connect.NewError(connect.CodeNotFound, err)
	}
	return internalErr(ctx, op, err)
}

func (s *jobServer) start(ctx context.Context, op string, kind rcmv1.JobKind, classroom int64, hosts []int64, manage, target int64, params *rcmv1.JobParams) (int64, error) {
	id, err := s.runner.Start(ctx, jobs.Request{
		Kind: kind, ClassroomID: classroom, HostIDs: hosts, ManageID: manage, TargetID: target, Params: params,
	})
	if err != nil {
		return 0, startErr(ctx, op, err)
	}
	return id, nil
}

func (s *jobServer) StartPush(ctx context.Context, req *connect.Request[rcmv1.StartPushRequest]) (*connect.Response[rcmv1.StartPushResponse], error) {
	m := req.Msg
	id, err := s.start(ctx, "StartPush", rcmv1.JobKind_JOB_KIND_PUSH, m.GetClassroomId(), m.GetHostIds(), m.GetManageAccountId(), m.GetTargetAccountId(),
		&rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: m.GetParams()}})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.StartPushResponse{JobId: id}), nil
}

func (s *jobServer) StartCollect(ctx context.Context, req *connect.Request[rcmv1.StartCollectRequest]) (*connect.Response[rcmv1.StartCollectResponse], error) {
	m := req.Msg
	id, err := s.start(ctx, "StartCollect", rcmv1.JobKind_JOB_KIND_COLLECT, m.GetClassroomId(), m.GetHostIds(), m.GetManageAccountId(), m.GetTargetAccountId(),
		&rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: m.GetParams()}})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.StartCollectResponse{JobId: id}), nil
}

func (s *jobServer) StartExec(ctx context.Context, req *connect.Request[rcmv1.StartExecRequest]) (*connect.Response[rcmv1.StartExecResponse], error) {
	m := req.Msg
	id, err := s.start(ctx, "StartExec", rcmv1.JobKind_JOB_KIND_EXEC, m.GetClassroomId(), m.GetHostIds(), m.GetManageAccountId(), m.GetTargetAccountId(),
		&rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: m.GetParams()}})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.StartExecResponse{JobId: id}), nil
}

func (s *jobServer) StartClean(ctx context.Context, req *connect.Request[rcmv1.StartCleanRequest]) (*connect.Response[rcmv1.StartCleanResponse], error) {
	m := req.Msg
	id, err := s.start(ctx, "StartClean", rcmv1.JobKind_JOB_KIND_CLEAN, m.GetClassroomId(), m.GetHostIds(), m.GetManageAccountId(), m.GetTargetAccountId(),
		&rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: m.GetParams()}})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.StartCleanResponse{JobId: id}), nil
}

func (s *jobServer) StartVerify(ctx context.Context, req *connect.Request[rcmv1.StartVerifyRequest]) (*connect.Response[rcmv1.StartVerifyResponse], error) {
	m := req.Msg
	id, err := s.start(ctx, "StartVerify", rcmv1.JobKind_JOB_KIND_VERIFY, m.GetClassroomId(), m.GetHostIds(), m.GetManageAccountId(), m.GetTargetAccountId(),
		&rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.StartVerifyResponse{JobId: id}), nil
}

// ---- conversion ----

func jobHostToProto(h sqlc.JobHost) *rcmv1.JobHost {
	out := &rcmv1.JobHost{
		HostId:     h.HostID,
		Hostname:   h.Hostname,
		State:      jobs.HostStateFromDB(h.Status),
		ExitCode:   ptrConv[int64, int32](h.ExitCode),
		StartedAt:  optTS(h.StartedAt),
		FinishedAt: optTS(h.FinishedAt),
	}
	if h.Error != nil {
		out.ErrorCode, out.Error = jobs.SplitError(*h.Error)
	}
	if h.Stdout != nil {
		out.Stdout = *h.Stdout
	}
	if h.Stderr != nil {
		out.Stderr = *h.Stderr
	}
	if h.Bytes != nil {
		out.Bytes = *h.Bytes
	}
	return out
}

func optTS(s *string) *timestamppb.Timestamp {
	if s == nil {
		return nil
	}
	return jobs.ParseTimestamp(*s)
}

func jobToProto(id int64, kind string, classroom, manage, target *int64, paramsJSON, status, created string, finished *string) *rcmv1.Job {
	params := &rcmv1.JobParams{}
	_ = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal([]byte(paramsJSON), params)
	return &rcmv1.Job{
		Id:              id,
		Kind:            jobs.KindFromDB(kind),
		ClassroomId:     classroom,
		ManageAccountId: manage,
		TargetAccountId: target,
		Params:          params,
		Status:          jobs.StatusFromDB(status),
		CreatedAt:       jobs.ParseTimestamp(created),
		FinishedAt:      optTS(finished),
	}
}

func (s *jobServer) loadJob(ctx context.Context, id int64) (*rcmv1.Job, error) {
	var j sqlc.Job
	var hosts []sqlc.JobHost
	err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		if j, err = q.GetJob(ctx, id); err != nil {
			return err
		}
		hosts, err = q.ListJobHosts(ctx, id)
		return err
	})
	if db.IsNotFound(err) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalErr(ctx, "GetJob", err)
	}
	out := jobToProto(j.ID, j.Kind, j.ClassroomID, j.ManageAccountID, j.TargetAccountID, j.ParamsJson, j.Status, j.CreatedAt, j.FinishedAt)
	for _, h := range hosts {
		out.Hosts = append(out.Hosts, jobHostToProto(h))
		out.HostsTotal++
		switch h.Status {
		case "ok":
			out.HostsOk++
		case "failed":
			out.HostsFailed++
		}
	}
	return out, nil
}

func (s *jobServer) GetJob(ctx context.Context, req *connect.Request[rcmv1.GetJobRequest]) (*connect.Response[rcmv1.GetJobResponse], error) {
	j, err := s.loadJob(ctx, req.Msg.GetJobId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&rcmv1.GetJobResponse{Job: j}), nil
}

func (s *jobServer) ListJobs(ctx context.Context, req *connect.Request[rcmv1.ListJobsRequest]) (*connect.Response[rcmv1.ListJobsResponse], error) {
	m := req.Msg
	size := int64(m.GetPageSize())
	if size < 0 {
		return nil, invalid("page_size must not be negative")
	}
	if size == 0 {
		size = defaultPageSize
	}
	size = min(size, maxPageSize)
	var before int64
	if tok := m.GetPageToken(); tok != "" {
		n, err := strconv.ParseInt(tok, 10, 64)
		if err != nil || n <= 0 {
			return nil, invalid("bad page_token")
		}
		before = n
	}
	var rows []sqlc.ListJobsRow
	if err := s.store.Read(ctx, func(q *sqlc.Queries) (err error) {
		rows, err = q.ListJobs(ctx, sqlc.ListJobsParams{BeforeID: before, ClassroomID: m.ClassroomId, PageLimit: size + 1})
		return err
	}); err != nil {
		return nil, internalErr(ctx, "ListJobs", err)
	}
	resp := &rcmv1.ListJobsResponse{}
	if int64(len(rows)) > size {
		rows = rows[:size]
		resp.NextPageToken = strconv.FormatInt(rows[len(rows)-1].ID, 10)
	}
	for _, r := range rows {
		j := jobToProto(r.ID, r.Kind, r.ClassroomID, r.ManageAccountID, r.TargetAccountID, r.ParamsJson, r.Status, r.CreatedAt, r.FinishedAt)
		j.HostsTotal, j.HostsOk, j.HostsFailed = int32(r.HostsTotal), int32(r.HostsOk), int32(r.HostsFailed)
		resp.Jobs = append(resp.Jobs, j)
	}
	return connect.NewResponse(resp), nil
}

func (s *jobServer) CancelJob(ctx context.Context, req *connect.Request[rcmv1.CancelJobRequest]) (*connect.Response[rcmv1.CancelJobResponse], error) {
	id := req.Msg.GetJobId()
	if !s.runner.Cancel(id) {
		// A finished job is not an error: cancel does nothing.
		if _, err := s.loadJob(ctx, id); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&rcmv1.CancelJobResponse{}), nil
}

// events makes one event per host from the saved rows (for finished jobs).
func savedEvents(j *rcmv1.Job) []*rcmv1.JobEvent {
	out := make([]*rcmv1.JobEvent, 0, len(j.Hosts))
	for _, h := range j.Hosts {
		out = append(out, &rcmv1.JobEvent{
			JobId: j.Id, Hostname: h.Hostname, HostId: h.HostId, State: h.State,
			BytesDone: h.Bytes, BytesTotal: h.Bytes, Message: h.Error, ErrorCode: h.ErrorCode,
		})
	}
	return out
}

func (s *jobServer) WatchJob(ctx context.Context, req *connect.Request[rcmv1.WatchJobRequest], stream *connect.ServerStream[rcmv1.WatchJobResponse]) error {
	id := req.Msg.GetJobId()
	send := func(m *rcmv1.WatchJobResponse) error { return stream.Send(m) }

	hub := s.runner.Hub(id)
	if hub == nil {
		j, err := s.loadJob(ctx, id)
		if err != nil {
			return err
		}
		if err := send(&rcmv1.WatchJobResponse{Message: &rcmv1.WatchJobResponse_Snapshot{
			Snapshot: &rcmv1.JobSnapshot{Job: j, Events: savedEvents(j)},
		}}); err != nil {
			return err
		}
		return send(&rcmv1.WatchJobResponse{Message: &rcmv1.WatchJobResponse_JobFinished{
			JobFinished: &rcmv1.JobFinished{Status: j.Status, FinishedAt: j.FinishedAt},
		}})
	}

	events, sub, fin := hub.Subscribe()
	if sub != nil {
		defer sub.Close()
	}
	j, err := s.loadJob(ctx, id)
	if err != nil {
		return err
	}
	if err := send(&rcmv1.WatchJobResponse{Message: &rcmv1.WatchJobResponse_Snapshot{
		Snapshot: &rcmv1.JobSnapshot{Job: j, Events: events},
	}}); err != nil {
		return err
	}
	for fin == nil {
		var ev *rcmv1.JobEvent
		ev, fin, err = sub.Next(ctx)
		if err != nil {
			return err
		}
		if ev != nil {
			if err := send(&rcmv1.WatchJobResponse{Message: &rcmv1.WatchJobResponse_Event{Event: ev}}); err != nil {
				return err
			}
		}
	}
	return send(&rcmv1.WatchJobResponse{Message: &rcmv1.WatchJobResponse_JobFinished{JobFinished: fin}})
}
