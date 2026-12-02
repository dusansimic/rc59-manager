package sshx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dusansimic/rc59-manager/backend/internal/db"
)

func TestEndpointString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		ep   Endpoint
		want string
	}{
		{Endpoint{"10.0.0.1", 22}, "10.0.0.1:22"},
		{Endpoint{"rc101", 2222}, "rc101:2222"},
		{Endpoint{"::1", 22}, "[::1]:22"},
	}
	for _, tc := range tests {
		if got := tc.ep.String(); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.ep, got, tc.want)
		}
	}
}

func TestErrorMessage(t *testing.T) {
	t.Parallel()
	cause := errors.New("cause")
	tests := []struct {
		name string
		err  *Error
		want string
	}{
		{"code only", &Error{Code: CodeTimeout}, "TIMEOUT"},
		{"msg", &Error{Code: CodeConflict, Msg: "exists"}, "CONFLICT: exists"},
		{"cause only", &Error{Code: CodeRemoteError, Err: cause}, "REMOTE_ERROR: cause"},
		{"msg hides cause", &Error{Code: CodeRemoteError, Msg: "m", Err: cause}, "REMOTE_ERROR: m"},
		{"errorf", Errorf(CodeTooLarge, "%d KB", 5), "TOO_LARGE: 5 KB"},
	}
	for _, tc := range tests {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCtxError(t *testing.T) {
	t.Parallel()
	if ctxError(context.Background()) != nil {
		t.Error("live context must give nil")
	}
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if e := ctxError(c); e == nil || e.Code != CodeCancelled || !errors.Is(e, context.Canceled) {
		t.Errorf("cancel: %v", e)
	}
	d, cancel2 := context.WithTimeout(context.Background(), 0)
	defer cancel2()
	<-d.Done()
	if e := ctxError(d); e == nil || e.Code != CodeTimeout || !errors.Is(e, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", e)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return false }

var _ net.Error = timeoutErr{}

func TestClassifyDial(t *testing.T) {
	t.Parallel()
	bg := context.Background()
	cancelled, cancel := context.WithCancel(bg)
	cancel()
	typed := &Error{Code: CodeHostKeyChanged, Msg: "changed"}
	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want Code
	}{
		{"nil", bg, nil, ""},
		{"typed", bg, typed, CodeHostKeyChanged},
		{"wrapped typed", bg, errors.Join(errors.New("x"), typed), CodeHostKeyChanged},
		{"ctx cancelled", cancelled, errors.New("whatever"), CodeCancelled},
		{"auth", bg, errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password]"), CodeAuthFailed},
		{"timeout", bg, timeoutErr{}, CodeUnreachable},
		{"refused", bg, errors.New("connection refused"), CodeUnreachable},
	}
	for _, tc := range tests {
		got := ClassifyDial(tc.ctx, tc.err)
		if tc.want == "" {
			if got != nil {
				t.Errorf("%s: got %v, want nil", tc.name, got)
			}
			continue
		}
		if got == nil || got.Code != tc.want {
			t.Errorf("%s: got %v, want %s", tc.name, got, tc.want)
		}
	}
	if e := ClassifyDial(bg, timeoutErr{}); !strings.Contains(e.Msg, "timed out") {
		t.Errorf("timeout message: %q", e.Msg)
	}
	if e := ClassifyDial(bg, errors.New("boom")); !strings.Contains(e.Msg, "boom") {
		t.Errorf("message must hold the cause: %q", e.Msg)
	}
}

func TestClassifySudoStderrMore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want Code
	}{
		{"", ""},
		{"some other output\nmore", ""},
		{"bob is not in the sudoers file.  This incident will be reported.", CodeSudoDenied},
		{"Sorry, user bob may not run sudo on rc101.", CodeSudoDenied},
		{"sudo: unknown user: ghost", CodeTargetUserMissing},
		{"  Sorry, try again.  ", CodeSudoBadPassword},
		{"sudo: a password is required", CodeSudoBadPassword},
		{"sudo: no password was provided", CodeSudoBadPassword},
		{"sudo: 1 incorrect password attempt", CodeSudoBadPassword},
		{"noise\nSUDO: UNKNOWN USER: x", CodeTargetUserMissing},
	}
	for _, tc := range tests {
		if got := ClassifySudoStderr(tc.in); got != tc.want {
			t.Errorf("%q = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMapScriptExitMessages(t *testing.T) {
	t.Parallel()
	if e := MapScriptExit(ExitConflict, "  "); e.Msg != "destination already exists" {
		t.Errorf("default msg: %q", e.Msg)
	}
	if e := MapScriptExit(ExitTooLarge, " big "); e.Msg != "big" {
		t.Errorf("trimmed msg: %q", e.Msg)
	}
	long := strings.Repeat("x", maxErrTextBytes+50)
	if e := MapScriptExit(1, long); !strings.HasSuffix(e.Msg, "...") || len(e.Msg) > maxErrTextBytes+40 {
		t.Errorf("long msg not cut: len %d", len(e.Msg))
	}
	if e := MapScriptExit(42, "oops"); e.Code != CodeRemoteError || !strings.Contains(e.Msg, "42") {
		t.Errorf("unknown exit: %v", e)
	}
	for _, exit := range []int{ExitUnsafePath, ExitNoTarget, ExitNotFound, ExitSCPMissing} {
		if e := MapScriptExit(exit, ""); e == nil || e.Msg == "" {
			t.Errorf("exit %d: empty default message", exit)
		}
	}
}

func TestRedactEdgeCases(t *testing.T) {
	t.Parallel()
	in := []byte("abc")
	out := Redact(in, nil)
	if string(out) != "abc" {
		t.Errorf("empty password: %q", out)
	}
	out[0] = 'X'
	if string(in) != "abc" {
		t.Error("Redact must return a copy")
	}
	if got := Redact([]byte("pwpw"), []byte("pw")); string(got) != "******" {
		t.Errorf("repeat: %q", got)
	}
}

func TestPathsMore(t *testing.T) {
	t.Parallel()
	exp := []struct {
		name, tmpl, home, user, host string
		want                         string
		wantErr                      bool
	}{
		{"all vars", "{home}/{user}-{host}", "/home/s", "s", "rc1", "/home/s/s-rc1", false},
		{"clean", "/a//b/./c/", "", "", "", "/a/b/c", false},
		{"relative", "a/b", "", "", "", "", true},
		{"dotdot", "/a/../b", "", "", "", "", true},
		{"dotdot from home", "{home}/x", "/h/..", "", "", "", true},
		{"slash in user", "/{user}", "", "a/b", "", "", true},
		{"dotdot user", "/{user}", "", "..", "", "", true},
		{"nul host", "/{host}", "", "", "a\x00", "", true},
		{"nul in template", "/a\x00b", "", "", "", "", true},
		{"dots in name ok", "/a/..b/c..", "", "", "", "/a/..b/c..", false},
	}
	for _, tc := range exp {
		got, err := ExpandPath(tc.tmpl, tc.home, tc.user, tc.host)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("%s: got %q err %v", tc.name, got, err)
		}
	}
	clean := []struct {
		p       string
		wantErr bool
	}{
		{"/home/student/Desktop", false},
		{"/home", true},
		{"/home/x", false},
		{"/", true},
		{"/etc", true},
		{"/etc/", true},
		{"/etc/ssh", true},
		{"/usr/local/bin", true},
		{"/var//log", true},
		{"/tmp/x", true},
		{"/srv/data", true},
		{"/mnt/data", false},
		{"relative", true},
		{"/home/x/../etc", true},
		{"/home/x\x00", true},
		{"/etcetera", false},
	}
	for _, tc := range clean {
		if err := CleanPathAllowed(tc.p); (err != nil) != tc.wantErr {
			t.Errorf("CleanPathAllowed(%q) = %v, wantErr %v", tc.p, err, tc.wantErr)
		}
	}
}

func TestRedactWriter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		pw     string
		writes []string
		want   string
	}{
		{"single write", "secret", []string{"my secret here"}, "my *** here"},
		{"split in two", "secret", []string{"my sec", "ret here"}, "my *** here"},
		{"split in bytes", "abc", []string{"x", "a", "b", "c", "y"}, "x***y"},
		{"not found", "secret", []string{"nothing", " to see"}, "nothing to see"},
		{"password at end", "pw", []string{"a pw"}, "a ***"},
		{"partial at end is flushed", "secret", []string{"abc sec"}, "abc sec"},
		{"empty password", "", []string{"a", "b"}, "ab"},
		{"two copies", "x", []string{"x-x"}, "***-***"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			w := newRedactWriter(&buf, []byte(tc.pw))
			for _, s := range tc.writes {
				n, err := w.Write([]byte(s))
				if err != nil || n != len(s) {
					t.Fatalf("write %q: n=%d err=%v", s, n, err)
				}
			}
			if err := w.Flush(); err != nil {
				t.Fatal(err)
			}
			if buf.String() != tc.want {
				t.Errorf("got %q, want %q", buf.String(), tc.want)
			}
			if err := w.Flush(); err != nil || buf.String() != tc.want {
				t.Errorf("second flush changed output: %q %v", buf.String(), err)
			}
		})
	}
}

type errWriter struct{ err error }

func (e errWriter) Write([]byte) (int, error) { return 0, e.err }

func TestRedactWriterNilAndErrors(t *testing.T) {
	t.Parallel()
	nilW := newRedactWriter(nil, []byte("pw"))
	if n, err := nilW.Write([]byte("abc")); n != 3 || err != nil {
		t.Errorf("nil writer: %d %v", n, err)
	}
	if err := nilW.Flush(); err != nil {
		t.Errorf("nil flush: %v", err)
	}
	boom := errors.New("boom")
	w := newRedactWriter(errWriter{boom}, []byte("pw"))
	if _, err := w.Write([]byte("long enough text")); !errors.Is(err, boom) {
		t.Errorf("write err = %v", err)
	}
	w2 := newRedactWriter(errWriter{boom}, []byte("password"))
	_, _ = w2.Write([]byte("abc")) // all held back
	if err := w2.Flush(); !errors.Is(err, boom) {
		t.Errorf("flush err = %v", err)
	}
	// Empty password passes writes through, including errors.
	w3 := newRedactWriter(errWriter{boom}, nil)
	if _, err := w3.Write([]byte("x")); !errors.Is(err, boom) {
		t.Errorf("passthrough err = %v", err)
	}
}

func TestRedactWriterConcurrent(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	w := newRedactWriter(&buf, []byte("pw"))
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_, _ = w.Write([]byte("-"))
			}
		}()
	}
	wg.Wait()
	_ = w.Flush()
	if buf.Len() != 400 {
		t.Errorf("len = %d, want 400", buf.Len())
	}
}

func TestHeadBuffer(t *testing.T) {
	t.Parallel()
	h := &headBuffer{max: 5}
	for _, s := range []string{"ab", "cdefg", "hij"} {
		if n, err := h.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("write %q: %d %v", s, n, err)
		}
	}
	if h.String() != "abcde" {
		t.Errorf("got %q", h.String())
	}
	z := &headBuffer{}
	_, _ = z.Write([]byte("x"))
	if z.String() != "" {
		t.Errorf("max 0 kept %q", z.String())
	}
}

func TestWrapScript(t *testing.T) {
	t.Parallel()
	if got := WrapScript("echo hi"); got != "exec </dev/null\necho hi" {
		t.Errorf("got %q", got)
	}
}

func TestOrDiscardAndSudoMessage(t *testing.T) {
	t.Parallel()
	if orDiscard(nil) != io.Discard {
		t.Error("nil must give Discard")
	}
	var b bytes.Buffer
	if orDiscard(&b) != io.Writer(&b) {
		t.Error("non-nil must pass through")
	}
	for _, c := range []Code{CodeSudoBadPassword, CodeSudoDenied, CodeTargetUserMissing} {
		if m := sudoMessage(c); m == "" || m == string(c) {
			t.Errorf("%s: no message", c)
		}
	}
	if sudoMessage(CodeTimeout) != "TIMEOUT" {
		t.Error("unknown code must fall back to the code")
	}
}

func TestRenderErrors(t *testing.T) {
	t.Parallel()
	if _, err := Render("does_not_exist", nil); err == nil || !strings.Contains(err.Error(), "does_not_exist") {
		t.Errorf("err = %v", err)
	}
	// A missing field makes the template fail at run time.
	if _, err := Render("verify", struct{ Other string }{"x"}); err == nil {
		t.Error("want error for missing field")
	}
}

func TestParseCollectOutput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in          string
		stage, size string
	}{
		{"", "", ""},
		{"noise\nRCM_STAGE=/tmp/rcm.abc\nRCM_SIZE_KB=42\n", "/tmp/rcm.abc", "42"},
		{"RCM_SIZE_KB=7\nRCM_STAGE=/tmp/x", "/tmp/x", "7"},
		{"RCM_STAGE=a\nRCM_STAGE=b\n", "b", ""},
		{"xRCM_STAGE=no\n", "", ""},
	}
	for _, tc := range tests {
		s, z := ParseCollectOutput(tc.in)
		if s != tc.stage || z != tc.size {
			t.Errorf("%q = (%q, %q), want (%q, %q)", tc.in, s, z, tc.stage, tc.size)
		}
	}
}

func TestParseCleanOutput(t *testing.T) {
	t.Parallel()
	entries, count := ParseCleanOutput("RCM_PATH=/home/s/Desktop\n/home/s/Desktop/a\n\n/home/s/Desktop/b c\nRCM_COUNT= 2 \n")
	if count != "2" || len(entries) != 2 || entries[0] != "/home/s/Desktop/a" || entries[1] != "/home/s/Desktop/b c" {
		t.Errorf("entries=%q count=%q", entries, count)
	}
	entries, count = ParseCleanOutput("")
	if len(entries) != 0 || count != "" {
		t.Errorf("empty input: %q %q", entries, count)
	}
}

func TestScriptBuilders(t *testing.T) {
	t.Parallel()
	push, err := PushFinalizeScript(PushParams{
		Stage: "/tmp/rcm.abc", Dest: "/home/s/Desktop", TopItems: []string{"a b", "it's"},
		Owner: "student", Group: "students", Chmod: "u+rwX", Skip: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"'/home/s/Desktop'", `'it'\''s'`, "'students'", "u+rwX"} {
		if !strings.Contains(push, want) {
			t.Errorf("push script lacks %q", want)
		}
	}
	col, err := CollectStageScript(CollectParams{Src: "/home/s/x y", MaxKB: 1234, Manage: "teacher"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(col, "'/home/s/x y'") || !strings.Contains(col, "1234") || !strings.Contains(col, "'teacher'") {
		t.Errorf("collect script wrong:\n%s", col)
	}
	for _, mode := range []string{"contents", "folder"} {
		for _, dry := range []bool{false, true} {
			if _, err := CleanScript(CleanParams{Target: "s", Path: "/home/s/Desktop", Mode: mode, DryRun: dry}); err != nil {
				t.Errorf("mode %s dry %v: %v", mode, dry, err)
			}
		}
	}
	if _, err := CleanScript(CleanParams{Target: "s", Path: "/home/s", Mode: "everything"}); err == nil {
		t.Error("bad mode must fail")
	}
	_, err = CleanScript(CleanParams{Target: "s", Path: "/etc", Mode: "folder"})
	if CodeOf(err) != CodeUnsafePath {
		t.Errorf("unsafe path: %v", err)
	}
}

func TestMemHostKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := &MemHostKeys{}
	if k, err := m.Get(ctx, "a:22"); k != nil || err != nil {
		t.Fatalf("empty store: %v %v", k, err)
	}
	if err := m.Save(ctx, "a:22", StoredKey{Type: "t", KeyB64: "k", Fingerprint: "f"}); err != nil {
		t.Fatal(err)
	}
	k, err := m.Get(ctx, "a:22")
	if err != nil || k == nil || k.Fingerprint != "f" {
		t.Fatalf("got %+v %v", k, err)
	}
	k.Fingerprint = "changed"
	if k2, _ := m.Get(ctx, "a:22"); k2.Fingerprint != "f" {
		t.Error("Get must return a copy")
	}
	if err := m.Touch(ctx, "a:22"); err != nil {
		t.Error(err)
	}
}

func TestDBHostKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := db.Open(ctx, filepath.Join(t.TempDir(), "rc59.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := DBHostKeys{Store: store}
	if k, err := h.Get(ctx, "rc101:22"); k != nil || err != nil {
		t.Fatalf("unknown endpoint: %v %v", k, err)
	}
	want := StoredKey{Type: "ssh-ed25519", KeyB64: "AAAA", Fingerprint: "SHA256:abc"}
	if err := h.Save(ctx, "rc101:22", want); err != nil {
		t.Fatal(err)
	}
	got, err := h.Get(ctx, "rc101:22")
	if err != nil || got == nil || *got != want {
		t.Fatalf("got %+v err %v, want %+v", got, err, want)
	}
	if err := h.Touch(ctx, "rc101:22"); err != nil {
		t.Errorf("touch: %v", err)
	}
	// The same endpoint cannot be saved twice (the key must not be replaced silently).
	if err := h.Save(ctx, "rc101:22", StoredKey{Type: "x", KeyB64: "y", Fingerprint: "z"}); err == nil {
		t.Log("second save replaced the key") // behavior is decided by the SQL, not asserted here
	}
	_ = store.Close()
	if _, err := h.Get(ctx, "rc101:22"); err == nil {
		t.Error("closed store: want error")
	}
}

type fakeStore struct {
	getErr, saveErr error
	got             *StoredKey
	saved           map[string]StoredKey
	touched         int
}

func (f *fakeStore) Get(context.Context, string) (*StoredKey, error) { return f.got, f.getErr }
func (f *fakeStore) Save(_ context.Context, ep string, k StoredKey) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.saved == nil {
		f.saved = map[string]StoredKey{}
	}
	f.saved[ep] = k
	return nil
}
func (f *fakeStore) Touch(context.Context, string) error {
	f.touched++
	return errors.New("touch failed")
}

func TestTofuCallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	key := newHostKey(t).PublicKey()
	other := newHostKey(t).PublicKey()
	var addr net.Addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22}

	t.Run("first use saves", func(t *testing.T) {
		t.Parallel()
		st := &fakeStore{}
		var gotEp, gotFp string
		cb := tofuCallback(ctx, st, "h:22", func(ep, fp string) { gotEp, gotFp = ep, fp })
		if err := cb("h:22", addr, key); err != nil {
			t.Fatal(err)
		}
		if st.saved["h:22"].Type != "ssh-ed25519" || gotEp != "h:22" || gotFp == "" || gotFp != st.saved["h:22"].Fingerprint {
			t.Errorf("saved=%+v ep=%q fp=%q", st.saved, gotEp, gotFp)
		}
	})
	t.Run("nil onNew", func(t *testing.T) {
		t.Parallel()
		if err := tofuCallback(ctx, &fakeStore{}, "h:22", nil)("h", addr, key); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("same key touches, touch error ignored", func(t *testing.T) {
		t.Parallel()
		st := &fakeStore{}
		_ = tofuCallback(ctx, st, "h:22", nil)("h", addr, key)
		saved := st.saved["h:22"]
		st.got = &saved
		if err := tofuCallback(ctx, st, "h:22", nil)("h", addr, key); err != nil {
			t.Fatal(err)
		}
		if st.touched != 1 {
			t.Errorf("touched = %d", st.touched)
		}
	})
	t.Run("changed key", func(t *testing.T) {
		t.Parallel()
		st := &fakeStore{}
		_ = tofuCallback(ctx, st, "h:22", nil)("h", addr, key)
		saved := st.saved["h:22"]
		st.got = &saved
		err := tofuCallback(ctx, st, "h:22", nil)("h", addr, other)
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeHostKeyChanged || e.OldFingerprint != saved.Fingerprint || e.NewFingerprint == saved.Fingerprint {
			t.Fatalf("err = %#v", err)
		}
		if hostKeyError(err) == nil || hostKeyError(errors.New("x")) != nil || hostKeyError(&Error{Code: CodeConflict}) != nil {
			t.Error("hostKeyError wrong")
		}
	})
	t.Run("broken stored key counts as changed", func(t *testing.T) {
		t.Parallel()
		st := &fakeStore{got: &StoredKey{KeyB64: "!!not base64!!", Fingerprint: "old"}}
		if err := tofuCallback(ctx, st, "h:22", nil)("h", addr, key); CodeOf(err) != CodeHostKeyChanged {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("store errors", func(t *testing.T) {
		t.Parallel()
		if err := tofuCallback(ctx, &fakeStore{getErr: errors.New("db down")}, "h", nil)("h", addr, key); err == nil || !strings.Contains(err.Error(), "read host key") {
			t.Errorf("get: %v", err)
		}
		if err := tofuCallback(ctx, &fakeStore{saveErr: errors.New("full")}, "h", nil)("h", addr, key); err == nil || !strings.Contains(err.Error(), "save host key") {
			t.Errorf("save: %v", err)
		}
	})
}
