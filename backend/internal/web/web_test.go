package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dusansimic/rc59-manager/backend/internal/web"
)

const token = "launch-token-123"

func newHandler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("pong")) })
	return web.NewHandler(web.Config{
		Token: token, Port: 7459, API: api,
		Assets: fstest.MapFS{
			"index.html":    {Data: []byte("<html>spa</html>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
		},
	})
}

func do(h http.Handler, method, target, host string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = host
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const goodHost = "127.0.0.1:7459"

func sessionCookie(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	w := do(h, "GET", "/?t="+token, goodHost, nil)
	for _, c := range w.Result().Cookies() {
		if c.Name == web.CookieName(7459) {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestAPIWithoutCookieIs401(t *testing.T) {
	h := newHandler()
	for _, path := range []string{"/api/ping", "/api/rcm.v1.AccountService/ListAccounts", "/api/"} {
		if w := do(h, "GET", path, goodHost, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: code %d, want 401", path, w.Code)
		}
	}
	if w := do(h, "GET", "/api/ping", goodHost, &http.Cookie{Name: web.CookieName(7459), Value: "wrong"}); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong cookie: code %d, want 401", w.Code)
	}
	// The launch token itself is not a valid cookie value.
	if w := do(h, "GET", "/api/ping", goodHost, &http.Cookie{Name: web.CookieName(7459), Value: token}); w.Code != http.StatusUnauthorized {
		t.Errorf("token as cookie: code %d, want 401", w.Code)
	}
}

func TestTokenExchange(t *testing.T) {
	h := newHandler()
	w := do(h, "GET", "/?t="+token, "localhost:7459", nil)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("code %d location %q", w.Code, w.Header().Get("Location"))
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("cookies = %v", cs)
	}
	c := cs[0]
	if c.Name != "rcm_s_7459" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie attributes wrong: %+v", c)
	}
	if c.Value == token || c.Value == "" {
		t.Errorf("cookie value must not be the token")
	}
	if w := do(h, "GET", "/api/ping", goodHost, c); w.Code != 200 || w.Body.String() != "pong" {
		t.Errorf("api with cookie: %d %q", w.Code, w.Body.String())
	}
	// Bad token.
	w = do(h, "GET", "/?t=nope", goodHost, nil)
	if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("bad token: code %d cookies %v", w.Code, w.Result().Cookies())
	}
	// Same token gives the same cookie (dev restarts keep the session).
	if web.CookieValue(token) != c.Value {
		t.Error("cookie value is not stable")
	}
}

func TestHostCheck(t *testing.T) {
	h := newHandler()
	c := sessionCookie(t, h)
	for _, host := range []string{"evil.example.com", "127.0.0.1:8000", "127.0.0.1", "localhost", "attacker.com:7459", "127.0.0.1.evil.com:7459"} {
		if w := do(h, "GET", "/api/ping", host, c); w.Code != http.StatusForbidden {
			t.Errorf("host %q on api: code %d, want 403", host, w.Code)
		}
		if w := do(h, "GET", "/", host, nil); w.Code != http.StatusForbidden {
			t.Errorf("host %q on /: code %d, want 403", host, w.Code)
		}
		if w := do(h, "GET", "/?t="+token, host, nil); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
			t.Errorf("host %q token exchange: code %d", host, w.Code)
		}
	}
	for _, host := range []string{"127.0.0.1:7459", "localhost:7459", "LOCALHOST:7459", "[::1]:7459"} {
		if w := do(h, "GET", "/api/ping", host, c); w.Code != 200 {
			t.Errorf("host %q: code %d, want 200", host, w.Code)
		}
	}
}

func TestSPAFallback(t *testing.T) {
	h := newHandler()
	for _, p := range []string{"/", "/classrooms", "/classrooms/3/layout", "/jobs/12"} {
		w := do(h, "GET", p, goodHost, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "spa") {
			t.Errorf("%s: code %d body %q", p, w.Code, w.Body.String())
		}
	}
	if w := do(h, "GET", "/assets/app.js", goodHost, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "console") {
		t.Errorf("asset: %d %q", w.Code, w.Body.String())
	}
	if w := do(h, "GET", "/assets/missing.js", goodHost, nil); w.Code != 404 {
		t.Errorf("missing asset: %d, want 404", w.Code)
	}
	// Unknown /api paths do not fall back to the SPA.
	c := sessionCookie(t, h)
	if w := do(h, "GET", "/api/nothing", goodHost, c); w.Code != 404 {
		t.Errorf("unknown api path: %d, want 404", w.Code)
	}
	if w := do(h, "POST", "/classrooms", goodHost, nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to spa path: %d", w.Code)
	}
}

func TestPlaceholderWhenNotBuilt(t *testing.T) {
	h := web.NewHandler(web.Config{Token: token, Port: 7459, Assets: fstest.MapFS{".gitkeep": {}}})
	w := do(h, "GET", "/anything", goodHost, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "not built") {
		t.Errorf("placeholder: %d %q", w.Code, w.Body.String())
	}
}

func TestEmbeddedDistWorks(t *testing.T) {
	h := web.NewHandler(web.Config{Token: token, Port: 7459})
	if w := do(h, "GET", "/", goodHost, nil); w.Code != 200 {
		t.Errorf("embedded: %d", w.Code)
	}
}
