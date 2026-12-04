package sshx

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"strings"
	"text/template"
)

//go:embed scripts/*.sh.tmpl
var scriptsFS embed.FS

// scripts holds the remote script templates. Only quoted values (func q)
// and numbers are put in them.
var scripts = template.Must(template.New("").Funcs(template.FuncMap{"q": Quote}).ParseFS(scriptsFS, "scripts/*.sh.tmpl"))

// Render renders the template scripts/<name>.sh.tmpl with data.
func Render(name string, data any) (string, error) {
	var b bytes.Buffer
	if err := scripts.ExecuteTemplate(&b, name+".sh.tmpl", data); err != nil {
		return "", fmt.Errorf("render script %s: %w", name, err)
	}
	return b.String(), nil
}

// PushParams are the values of the push-finalize script (spec 8.2). It runs
// as root (sudo).
//
// Exit codes: 3 CONFLICT, 6 TARGET_USER_MISSING, 7 stage missing, 8 NOT_A_FOLDER.
type PushParams struct {
	Stage          string   // /tmp/rcm.XXXX made by MakeStage
	Dest           string   // absolute destination folder
	TopItems       []string // names of the top-level items in the stage
	Owner          string   // user name
	Group          string   // empty = primary group of Owner
	Chmod          string   // symbolic mode for chmod -R, empty = keep
	Skip           bool     // on conflict "skip" (cp -n)
	FailOnConflict bool     // on conflict "fail" (exit 3 before copy)
}

// PushFinalizeScript renders the push-finalize script.
func PushFinalizeScript(p PushParams) (string, error) { return Render("push_finalize", p) }

// PushCheckParams are the values of the push-check script. It runs as root
// before the upload and writes nothing.
//
// Exit codes: 6 TARGET_USER_MISSING, 8 NOT_A_FOLDER.
type PushCheckParams struct {
	Dest  string // absolute destination folder
	Owner string // user name
}

// PushCheckScript renders the push-check script.
func PushCheckScript(p PushCheckParams) (string, error) { return Render("push_check", p) }

// CollectParams are the values of the collect-stage script. It runs as root.
// On success it prints RCM_STAGE=<path> and RCM_SIZE_KB=<n>.
//
// Exit codes: 5 TOO_LARGE, 7 source missing.
type CollectParams struct {
	Src    string // absolute source path
	MaxKB  int64
	Manage string // login user that will read the stage
}

// CollectStageScript renders the collect-stage script.
func CollectStageScript(p CollectParams) (string, error) { return Render("collect_stage", p) }

// ParseCollectOutput reads the stage path and size from the script output.
func ParseCollectOutput(out string) (stage string, sizeKB string) {
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "RCM_STAGE="):
			stage = strings.TrimPrefix(l, "RCM_STAGE=")
		case strings.HasPrefix(l, "RCM_SIZE_KB="):
			sizeKB = strings.TrimPrefix(l, "RCM_SIZE_KB=")
		}
	}
	return stage, sizeKB
}

// CleanParams are the values of the clean script. It runs as root. The Go
// side must call CleanPathAllowed first.
//
// Dry run prints RCM_PATH=<resolved>, up to 50 entries, and RCM_COUNT=<n>.
// Exit codes: 4 UNSAFE_PATH, 6 TARGET_USER_MISSING, 7 folder missing.
type CleanParams struct {
	Target string // target user (its home is the safe area)
	Path   string
	Mode   string // "contents" or "folder"
	DryRun bool
}

// CleanScript renders the clean script.
func CleanScript(p CleanParams) (string, error) {
	if p.Mode != "contents" && p.Mode != "folder" {
		return "", fmt.Errorf("clean mode must be contents or folder, got %q", p.Mode)
	}
	if err := CleanPathAllowed(p.Path); err != nil {
		return "", &Error{Code: CodeUnsafePath, Msg: err.Error()}
	}
	return Render("clean", p)
}

// ParseCleanOutput splits dry-run output into entries and the count.
func ParseCleanOutput(out string) (entries []string, count string) {
	for _, l := range strings.Split(out, "\n") {
		switch {
		case l == "" || strings.HasPrefix(l, "RCM_PATH="):
		case strings.HasPrefix(l, "RCM_COUNT="):
			count = strings.TrimSpace(strings.TrimPrefix(l, "RCM_COUNT="))
		default:
			entries = append(entries, l)
		}
	}
	return entries, count
}

// MakeStage creates /tmp/rcm.XXXXXXXX on the host (as the login user) and
// returns its path.
func MakeStage(ctx context.Context, c *Client) (string, error) {
	s, err := Render("stage_make", nil)
	if err != nil {
		return "", err
	}
	out, err := c.RunScript(ctx, s)
	if err != nil {
		return "", err
	}
	stage := strings.TrimSpace(out)
	if !strings.HasPrefix(stage, "/tmp/rcm.") {
		return "", &Error{Code: CodeRemoteError, Msg: "unexpected stage path"}
	}
	return stage, nil
}

// RemoveStage deletes a stage folder made by MakeStage or by the collect
// script (the login user owns both). Run it with a fresh context after errors.
func RemoveStage(ctx context.Context, c *Client, stage string) error {
	s, err := Render("stage_remove", struct{ Stage string }{stage})
	if err != nil {
		return err
	}
	_, err = c.RunScript(ctx, s)
	return err
}

// Verify checks that the target user exists and scp is installed (the sudo
// check is separate: Client.Sudo with script "true"). It returns the first
// failed check as *Error.
func (c *Client) Verify(ctx context.Context, target string) error {
	s, err := Render("verify", struct{ Target string }{target})
	if err != nil {
		return err
	}
	_, err = c.RunScript(ctx, s)
	return err
}
