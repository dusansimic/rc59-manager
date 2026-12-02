package jobs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
	"github.com/dusansimic/rc59-manager/backend/internal/scp"
	"github.com/dusansimic/rc59-manager/backend/internal/sshx"
)

const (
	defaultDest   = "{home}/Desktop"
	defaultMaxMB  = 500
	maxMaxMB      = 1 << 20
	maxTimeoutS   = 86400
	maxCommandLen = 64 << 10
	// dummy values to check path templates before any host is known
	dummyHome = "/home/user"
	dummyUser = "user"
	dummyHost = "host"
)

var (
	groupRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,31}\$?$`)
	modeRe  = regexp.MustCompile(`^[0-7ugoa+=rwxXst,-]{1,64}$`)
)

// checkTemplate checks a path template with dummy values.
func checkTemplate(what, tmpl string) (string, error) {
	p, err := sshx.ExpandPath(tmpl, dummyHome, dummyUser, dummyHost)
	if err != nil {
		return "", invalidf("%s: %v", what, err)
	}
	return p, nil
}

func usesTarget(tmpl string) bool {
	return strings.Contains(tmpl, "{home}") || strings.Contains(tmpl, "{user}")
}

// needsTarget reports whether the job needs a target account.
func needsTarget(p *rcmv1.JobParams) bool {
	switch {
	case p.GetPush() != nil:
		x := p.GetPush()
		return x.GetOwner() == rcmv1.PushOwner_PUSH_OWNER_TARGET || usesTarget(x.GetDest())
	case p.GetCollect() != nil:
		return usesTarget(p.GetCollect().GetSource())
	case p.GetExec() != nil:
		return p.GetExec().GetRunAs() == rcmv1.ExecRunAs_EXEC_RUN_AS_TARGET
	}
	return true // clean, verify
}

// normalizeParams checks the params of the request and fills the defaults.
// The result is what job.params_json stores.
func normalizeParams(req Request) (*rcmv1.JobParams, error) {
	if req.ClassroomID == 0 {
		return nil, invalidf("classroom_id is required")
	}
	if req.ManageID == 0 {
		return nil, invalidf("manage_account_id is required")
	}
	if len(req.HostIDs) == 0 {
		return nil, invalidf("select at least one host")
	}
	switch req.Kind {
	case rcmv1.JobKind_JOB_KIND_PUSH:
		p, err := normPush(req.Params.GetPush())
		if err != nil {
			return nil, err
		}
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Push{Push: p}}, nil
	case rcmv1.JobKind_JOB_KIND_COLLECT:
		p, err := normCollect(req.Params.GetCollect())
		if err != nil {
			return nil, err
		}
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Collect{Collect: p}}, nil
	case rcmv1.JobKind_JOB_KIND_EXEC:
		p, err := normExec(req.Params.GetExec())
		if err != nil {
			return nil, err
		}
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Exec{Exec: p}}, nil
	case rcmv1.JobKind_JOB_KIND_CLEAN:
		p, err := normClean(req.Params.GetClean())
		if err != nil {
			return nil, err
		}
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Clean{Clean: p}}, nil
	case rcmv1.JobKind_JOB_KIND_VERIFY:
		return &rcmv1.JobParams{Params: &rcmv1.JobParams_Verify{Verify: &rcmv1.VerifyParams{}}}, nil
	}
	return nil, invalidf("unknown job kind")
}

func normPush(in *rcmv1.PushParams) (*rcmv1.PushParams, error) {
	if in == nil {
		return nil, invalidf("push params are required")
	}
	p := proto.Clone(in).(*rcmv1.PushParams)
	if len(p.Sources) == 0 {
		return nil, invalidf("select at least one source")
	}
	seen := map[string]bool{}
	for i, s := range p.Sources {
		if !filepath.IsAbs(s) {
			return nil, invalidf("source %q is not an absolute path", s)
		}
		s = filepath.Clean(s)
		p.Sources[i] = s
		base := filepath.Base(s)
		if s == "/" || scp.ValidName(base) != nil {
			return nil, invalidf("source %q cannot be sent", s)
		}
		if seen[base] {
			return nil, invalidf("two sources have the name %q", base)
		}
		seen[base] = true
		if _, err := os.Lstat(s); err != nil {
			return nil, invalidf("source %q: %v", s, unwrapPath(err))
		}
	}
	if p.Dest == "" {
		p.Dest = defaultDest
	}
	if _, err := checkTemplate("dest", p.Dest); err != nil {
		return nil, err
	}
	if p.Owner == rcmv1.PushOwner_PUSH_OWNER_UNSPECIFIED {
		p.Owner = rcmv1.PushOwner_PUSH_OWNER_TARGET
	}
	if p.Mode == rcmv1.PushMode_PUSH_MODE_UNSPECIFIED {
		p.Mode = rcmv1.PushMode_PUSH_MODE_PRESERVE
	}
	if p.Conflict == rcmv1.PushConflict_PUSH_CONFLICT_UNSPECIFIED {
		p.Conflict = rcmv1.PushConflict_PUSH_CONFLICT_OVERWRITE
	}
	if p.Group != "" && !groupRe.MatchString(p.Group) {
		return nil, invalidf("group %q is not a valid group name", p.Group)
	}
	if p.Mode == rcmv1.PushMode_PUSH_MODE_CUSTOM {
		if !modeRe.MatchString(p.CustomMode) || strings.HasPrefix(p.CustomMode, "-") {
			return nil, invalidf("custom_mode %q is not a valid chmod mode", p.CustomMode)
		}
	} else {
		p.CustomMode = ""
	}
	return p, nil
}

func unwrapPath(err error) error {
	if pe, ok := err.(*os.PathError); ok { //nolint:errorlint // only the direct error is needed
		return pe.Err
	}
	return err
}

func normCollect(in *rcmv1.CollectParams) (*rcmv1.CollectParams, error) {
	if in == nil {
		return nil, invalidf("collect params are required")
	}
	p := proto.Clone(in).(*rcmv1.CollectParams)
	if p.Source == "" {
		return nil, invalidf("source is required")
	}
	if _, err := checkTemplate("source", p.Source); err != nil {
		return nil, err
	}
	if p.MaxMb < 0 || p.MaxMb > maxMaxMB {
		return nil, invalidf("max_mb is out of range")
	}
	if p.MaxMb == 0 {
		p.MaxMb = defaultMaxMB
	}
	return p, nil
}

func normExec(in *rcmv1.ExecParams) (*rcmv1.ExecParams, error) {
	if in == nil {
		return nil, invalidf("exec params are required")
	}
	p := proto.Clone(in).(*rcmv1.ExecParams)
	if strings.TrimSpace(p.Command) == "" {
		return nil, invalidf("command is required")
	}
	if len(p.Command) > maxCommandLen {
		return nil, invalidf("command is too long")
	}
	if p.RunAs == rcmv1.ExecRunAs_EXEC_RUN_AS_UNSPECIFIED {
		p.RunAs = rcmv1.ExecRunAs_EXEC_RUN_AS_MANAGE
	}
	if p.TimeoutS < 0 || p.TimeoutS > maxTimeoutS {
		return nil, invalidf("timeout_s is out of range")
	}
	return p, nil
}

func normClean(in *rcmv1.CleanParams) (*rcmv1.CleanParams, error) {
	if in == nil {
		return nil, invalidf("clean params are required")
	}
	p := proto.Clone(in).(*rcmv1.CleanParams)
	if p.Mode != rcmv1.CleanMode_CLEAN_MODE_CONTENTS && p.Mode != rcmv1.CleanMode_CLEAN_MODE_FOLDER {
		return nil, invalidf("mode must be contents or folder")
	}
	expanded, err := checkTemplate("path", p.Path)
	if err != nil {
		return nil, err
	}
	if err := sshx.CleanPathAllowed(expanded); err != nil {
		return nil, invalidf("%s: %v", sshx.CodeUnsafePath, err)
	}
	return p, nil
}

// localSize returns the size of all sources.
func localSize(sources []string) (int64, error) { return scp.TotalSize(sources) }

// safeName makes s usable as one path element.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 || r < 32 {
			return '_'
		}
		return r
	}, s)
	if s == "" || s == "." || s == ".." {
		return "_"
	}
	return s
}

// collectDir is <root>/<classroom>/<YYYY-MM-DD_HHMM>_<job id>.
func collectDir(root, classroom string, at time.Time, id int64) string {
	return filepath.Join(root, safeName(classroom), fmt.Sprintf("%s_%d", at.Local().Format("2006-01-02_1504"), id))
}
