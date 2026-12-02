package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/scp"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

func TestErrorTypes(t *testing.T) {
	t.Parallel()
	if got := (&LockedError{AccountID: 7}).Error(); got != "LOCKED: the password of account 7 is not unlocked" {
		t.Errorf("LockedError: %q", got)
	}
	if got := (&ValidationError{Msg: "bad"}).Error(); got != "bad" {
		t.Errorf("ValidationError: %q", got)
	}
	if got := (&NotFoundError{What: "host"}).Error(); got != "host not found" {
		t.Errorf("NotFoundError: %q", got)
	}
	var ve *ValidationError
	if err := invalidf("x %d", 1); !errors.As(err, &ve) || ve.Msg != "x 1" {
		t.Errorf("invalidf: %v", err)
	}
}

func TestErrorCodeAndText(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		err      error
		wantCode sshx.Code
		wantText string
	}{
		{"typed with message", &sshx.Error{Code: sshx.CodeConflict, Msg: "exists"}, sshx.CodeConflict, "exists"},
		{"typed with cause", &sshx.Error{Code: sshx.CodeUnreachable, Err: errors.New("refused")}, sshx.CodeUnreachable, "refused"},
		{"typed bare", &sshx.Error{Code: sshx.CodeTimeout}, sshx.CodeTimeout, "TIMEOUT"},
		{"wrapped typed", fmt.Errorf("ctx: %w", &sshx.Error{Code: sshx.CodeTooLarge, Msg: "big"}), sshx.CodeTooLarge, "big"},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), sshx.CodeTimeout, "x: context deadline exceeded"},
		{"cancel", context.Canceled, sshx.CodeCancelled, "context canceled"},
		{"scp remote", &scp.RemoteError{Msg: "no space"}, sshx.CodeRemoteError, "no space"},
		{"plain", errors.New("plain"), sshx.CodeRemoteError, "plain"},
	}
	for _, tc := range tests {
		if got := ErrorCode(tc.err); got != tc.wantCode {
			t.Errorf("%s: code %q, want %q", tc.name, got, tc.wantCode)
		}
		if got := errorText(tc.err); got != tc.wantText {
			t.Errorf("%s: text %q, want %q", tc.name, got, tc.wantText)
		}
		code, msg := SplitError(FormatError(tc.err))
		if sshx.Code(code) != tc.wantCode || msg != tc.wantText {
			t.Errorf("%s: round trip gave %q %q", tc.name, code, msg)
		}
	}
}

func TestSplitErrorMore(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, code, msg string }{
		{"CONFLICT: a: b", "CONFLICT", "a: b"},
		{"lower: x", "REMOTE_ERROR", "lower: x"},
		{"X: short code", "REMOTE_ERROR", "X: short code"},
		{"CODE:nospace", "REMOTE_ERROR", "CODE:nospace"},
	}
	for _, tc := range tests {
		if c, m := SplitError(tc.in); c != tc.code || m != tc.msg {
			t.Errorf("%q -> %q %q, want %q %q", tc.in, c, m, tc.code, tc.msg)
		}
	}
}

func TestNeedsTarget(t *testing.T) {
	t.Parallel()
	push := func(owner rcmv1.PushOwner, dest string) *rcmv1.JobParams {
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: &rcmv1.PushParams{Owner: owner, Dest: dest}}}
	}
	tests := []struct {
		name string
		p    *rcmv1.JobParams
		want bool
	}{
		{"push target owner", push(rcmv1.PushOwner_PUSH_OWNER_TARGET, "/srv/x"), true},
		{"push other owner fixed dest", push(rcmv1.PushOwner_PUSH_OWNER_UNSPECIFIED, "/srv/x"), false},
		{"push home dest", push(rcmv1.PushOwner_PUSH_OWNER_UNSPECIFIED, "{home}/Desktop"), true},
		{"push user dest", push(rcmv1.PushOwner_PUSH_OWNER_UNSPECIFIED, "/data/{user}"), true},
		{"push host dest only", push(rcmv1.PushOwner_PUSH_OWNER_UNSPECIFIED, "/data/{host}"), false},
		{"collect fixed", &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: &rcmv1.CollectParams{Source: "/srv/x"}}}, false},
		{"collect home", &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: &rcmv1.CollectParams{Source: "{home}/x"}}}, true},
		{"exec manage", &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{RunAs: rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE}}}, false},
		{"exec target", &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: &rcmv1.ExecParams{RunAs: rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET}}}, true},
		{"clean", &rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: &rcmv1.CleanParams{}}}, true},
		{"verify", &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}, true},
		{"empty", &rcmv1.JobParams{}, true},
	}
	for _, tc := range tests {
		if got := needsTarget(tc.p); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeParamsCommon(t *testing.T) {
	t.Parallel()
	ok := Request{ClassroomID: 1, ManageID: 1, HostIDs: []int64{1}, Kind: rcmv1.JobKind_JOB_KIND_VERIFY}
	tests := []struct {
		name   string
		mutate func(*Request)
		want   string
	}{
		{"no classroom", func(r *Request) { r.ClassroomID = 0 }, "classroom_id"},
		{"no manage", func(r *Request) { r.ManageID = 0 }, "manage_account_id"},
		{"no hosts", func(r *Request) { r.HostIDs = nil }, "at least one host"},
		{"unknown kind", func(r *Request) { r.Kind = rcmv1.JobKind_JOB_KIND_UNSPECIFIED }, "unknown job kind"},
		{"push nil", func(r *Request) { r.Kind = rcmv1.JobKind_JOB_KIND_PUSH }, "push params"},
		{"collect nil", func(r *Request) { r.Kind = rcmv1.JobKind_JOB_KIND_COLLECT }, "collect params"},
		{"exec nil", func(r *Request) { r.Kind = rcmv1.JobKind_JOB_KIND_EXEC }, "exec params"},
		{"clean nil", func(r *Request) { r.Kind = rcmv1.JobKind_JOB_KIND_CLEAN }, "clean params"},
	}
	for _, tc := range tests {
		r := ok
		tc.mutate(&r)
		_, err := normalizeParams(r)
		var ve *ValidationError
		if !errors.As(err, &ve) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want mention of %q", tc.name, err, tc.want)
		}
	}
	p, err := normalizeParams(ok)
	if err != nil || p.GetVerify() == nil {
		t.Errorf("verify: %v %v", p, err)
	}
}

func TestNormalizeCollect(t *testing.T) {
	t.Parallel()
	req := func(c *rcmv1.CollectParams) Request {
		return Request{ClassroomID: 1, ManageID: 1, HostIDs: []int64{1}, Kind: rcmv1.JobKind_JOB_KIND_COLLECT,
			Params: &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: c}}}
	}
	for name, c := range map[string]*rcmv1.CollectParams{
		"empty source":  {},
		"relative":      {Source: "docs"},
		"dotdot":        {Source: "{home}/../x"},
		"negative size": {Source: "{home}/x", MaxMb: -1},
		"huge size":     {Source: "{home}/x", MaxMb: maxMaxMB + 1},
	} {
		if _, err := normalizeParams(req(c)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	p, err := normalizeParams(req(&rcmv1.CollectParams{Source: "{home}/x"}))
	if err != nil || p.GetCollect().GetMaxMb() != defaultMaxMB {
		t.Errorf("default size: %v %v", p, err)
	}
	p, err = normalizeParams(req(&rcmv1.CollectParams{Source: "/srv/x", MaxMb: 12}))
	if err != nil || p.GetCollect().GetMaxMb() != 12 {
		t.Errorf("explicit size: %v %v", p, err)
	}
}

func TestNormalizeExec(t *testing.T) {
	t.Parallel()
	req := func(e *rcmv1.ExecParams) Request {
		return Request{ClassroomID: 1, ManageID: 1, HostIDs: []int64{1}, Kind: rcmv1.JobKind_JOB_KIND_EXEC,
			Params: &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: e}}}
	}
	for name, e := range map[string]*rcmv1.ExecParams{
		"empty":         {},
		"blank":         {Command: " \n\t"},
		"too long":      {Command: strings.Repeat("x", maxCommandLen+1)},
		"negative time": {Command: "id", TimeoutS: -1},
		"huge time":     {Command: "id", TimeoutS: maxTimeoutS + 1},
	} {
		if _, err := normalizeParams(req(e)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	in := &rcmv1.ExecParams{Command: "id", TimeoutS: 30}
	p, err := normalizeParams(req(in))
	if err != nil {
		t.Fatal(err)
	}
	if p.GetExec().GetRunAs() != rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE || p.GetExec().GetTimeoutS() != 30 {
		t.Errorf("defaults wrong: %v", p.GetExec())
	}
	if in.RunAs != rcmv1.ExecRunAs_EXEC_RUN_AS_UNSPECIFIED {
		t.Error("the request must not be changed")
	}
}

func TestNormalizePushDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "sub")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	req := Request{ClassroomID: 1, ManageID: 1, HostIDs: []int64{1}, Kind: rcmv1.JobKind_JOB_KIND_PUSH,
		Params: &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: &rcmv1.PushParams{
			Sources:    []string{file + "/", other + "/../sub"},
			CustomMode: "u+x", // dropped, mode is not custom
		}}}}
	p, err := normalizeParams(req)
	if err != nil {
		t.Fatal(err)
	}
	got := p.GetPush()
	if got.Dest != defaultDest || got.Owner != rcmv1.PushOwner_PUSH_OWNER_TARGET ||
		got.Mode != rcmv1.PushMode_PUSH_MODE_PRESERVE || got.Conflict != rcmv1.PushConflict_PUSH_CONFLICT_OVERWRITE || got.CustomMode != "" {
		t.Errorf("defaults wrong: %v", got)
	}
	if got.Sources[0] != file || got.Sources[1] != other {
		t.Errorf("sources not cleaned: %v", got.Sources)
	}
	if req.Params.GetPush().Sources[0] != file+"/" {
		t.Error("the request must not be changed")
	}
}

func TestUnwrapPath(t *testing.T) {
	t.Parallel()
	_, err := os.Lstat(filepath.Join(t.TempDir(), "missing"))
	if got := unwrapPath(err); !errors.Is(got, os.ErrNotExist) || strings.Contains(got.Error(), "missing") {
		t.Errorf("got %v", got)
	}
	plain := errors.New("plain")
	if !errors.Is(unwrapPath(plain), plain) {
		t.Error("non path error must pass through")
	}
}

func TestSafeName(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"RC1", "RC1"},
		{"a/b", "a_b"},
		{"../x", ".._x"},
		{"", "_"},
		{".", "_"},
		{"..", "_"},
		{"a\x00b\nc\td", "a_b_c_d"},
		{"učionica 1", "učionica 1"},
	}
	for _, tc := range tests {
		if got := safeName(tc.in); got != tc.want {
			t.Errorf("safeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCollectDir(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 9, 14, 5, 0, 0, time.Local)
	got := collectDir("/data", "RC/1", at, 42)
	want := filepath.Join("/data", "RC_1", "2026-03-09_1405_42")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// The time is shown in the local zone, whatever zone `at` has.
	if got2 := collectDir("/data", "RC/1", at.UTC(), 42); got2 != want {
		t.Errorf("UTC input: got %q, want %q", got2, want)
	}
}

func TestLocalSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	if err := os.WriteFile(a, make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := localSize([]string{a})
	if err != nil || n != 100 {
		t.Errorf("size %d err %v", n, err)
	}
	if _, err := localSize([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Error("missing source: want error")
	}
}

func TestDBConversions(t *testing.T) {
	t.Parallel()
	kinds := map[string]rcmv1.JobKind{
		"push": rcmv1.JobKind_JOB_KIND_PUSH, "collect": rcmv1.JobKind_JOB_KIND_COLLECT, "exec": rcmv1.JobKind_JOB_KIND_EXEC,
		"clean": rcmv1.JobKind_JOB_KIND_CLEAN, "verify": rcmv1.JobKind_JOB_KIND_VERIFY, "": rcmv1.JobKind_JOB_KIND_UNSPECIFIED,
		"other": rcmv1.JobKind_JOB_KIND_UNSPECIFIED,
	}
	for s, k := range kinds {
		if got := KindFromDB(s); got != k {
			t.Errorf("KindFromDB(%q) = %v", s, got)
		}
		if k != rcmv1.JobKind_JOB_KIND_UNSPECIFIED {
			if back := kindToDB(k); back != s {
				t.Errorf("kindToDB(%v) = %q, want %q", k, back, s)
			}
		}
	}
	statuses := map[string]rcmv1.JobStatus{
		"running": rcmv1.JobStatus_JOB_STATUS_RUNNING, "done": rcmv1.JobStatus_JOB_STATUS_DONE,
		"failed": rcmv1.JobStatus_JOB_STATUS_FAILED, "cancelled": rcmv1.JobStatus_JOB_STATUS_CANCELLED,
		"?": rcmv1.JobStatus_JOB_STATUS_UNSPECIFIED,
	}
	for s, want := range statuses {
		if got := StatusFromDB(s); got != want {
			t.Errorf("StatusFromDB(%q) = %v", s, got)
		}
	}
	states := map[string]rcmv1.JobHostState{
		"pending": rcmv1.JobHostState_JOB_HOST_STATE_PENDING, "running": rcmv1.JobHostState_JOB_HOST_STATE_RUNNING,
		"ok": rcmv1.JobHostState_JOB_HOST_STATE_OK, "failed": rcmv1.JobHostState_JOB_HOST_STATE_FAILED,
		"skipped": rcmv1.JobHostState_JOB_HOST_STATE_SKIPPED, "cancelled": rcmv1.JobHostState_JOB_HOST_STATE_CANCELLED,
		"?": rcmv1.JobHostState_JOB_HOST_STATE_UNSPECIFIED,
	}
	for s, want := range states {
		if got := HostStateFromDB(s); got != want {
			t.Errorf("HostStateFromDB(%q) = %v", s, got)
		}
	}
}

func TestTimeParsing(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 1, 2, 3, 4, 5, 678000000, time.UTC)
	if got := formatTime(want.In(time.FixedZone("x", 3600))); got != "2026-01-02T03:04:05.678Z" {
		t.Errorf("formatTime = %q", got)
	}
	for _, s := range []string{"2026-01-02T03:04:05.678Z", "2026-01-02T03:04:05.678+00:00"} {
		if got := parseTime(s); !got.Equal(want) {
			t.Errorf("parseTime(%q) = %v", s, got)
		}
	}
	before := time.Now()
	if got := parseTime("garbage"); got.Before(before) || time.Since(got) > time.Minute {
		t.Errorf("garbage must give about now, got %v", got)
	}
	for _, s := range []string{"2026-01-02T03:04:05.678Z", "2026-01-02T03:04:05Z", "2026-01-02 03:04:05"} {
		ts := ParseTimestamp(s)
		if ts == nil || ts.AsTime().Year() != 2026 {
			t.Errorf("ParseTimestamp(%q) = %v", s, ts)
		}
	}
	for _, s := range []string{"", "  ", "nope"} {
		if ParseTimestamp(s) != nil {
			t.Errorf("ParseTimestamp(%q) must be nil", s)
		}
	}
}
