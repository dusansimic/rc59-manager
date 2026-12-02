// Package web serves the embedded SPA and protects the API: Host header
// check, launch token to cookie exchange and cookie check on /api/.
package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// cookiePrefix starts the name of the session cookie. Browsers share cookies
// between ports of one host, so the name has the port: two instances on
// localhost do not overwrite each other's cookie.
const cookiePrefix = "rcm_s"

// CookieName is the name of the session cookie of the instance on port.
func CookieName(port int) string { return fmt.Sprintf("%s_%d", cookiePrefix, port) }

// placeholder is served when the frontend was not built.
const placeholder = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>rc59-manager</title></head>
<body style="font-family:sans-serif;background:#111;color:#eee;padding:2rem">
<h1>rc59-manager</h1>
<p>The frontend is not built. Run <code>mise run build</code>, or use <code>mise run dev</code>.</p>
</body></html>`

// Dist returns the embedded frontend build (the dist folder).
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err) // the embed pattern guarantees the folder exists
	}
	return sub
}

// NewToken returns a random launch token (32 bytes, hex).
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make launch token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// CookieValue derives the cookie value from the launch token. The value is
// stable for one token, so a dev server restart keeps the browser logged in.
func CookieValue(token string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte(cookiePrefix))
	return hex.EncodeToString(m.Sum(nil))
}

// Config configures NewHandler.
type Config struct {
	// Token is the launch token. It must not be empty.
	Token string
	// Port is the real listen port. It makes the allowed Host values.
	Port int
	// ExtraHosts are more allowed Host header values (for non-loopback listen).
	ExtraHosts []string
	// AllowAnyHost turns the Host check off (listen on a wildcard address).
	AllowAnyHost bool
	// API is mounted at /api/ (the prefix is removed). Needs the cookie.
	API http.Handler
	// Assets is the frontend build. Default: the embedded dist folder.
	Assets fs.FS
}

type handler struct {
	cfg    Config
	hosts  map[string]bool
	cookie string
	name   string
	assets fs.FS
}

// NewHandler returns the top level HTTP handler.
func NewHandler(cfg Config) http.Handler {
	h := &handler{cfg: cfg, hosts: map[string]bool{}, cookie: CookieValue(cfg.Token), name: CookieName(cfg.Port), assets: cfg.Assets}
	if h.assets == nil {
		h.assets = Dist()
	}
	p := fmt.Sprint(cfg.Port)
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]"} {
		h.hosts[host+":"+p] = true
	}
	for _, e := range cfg.ExtraHosts {
		h.hosts[strings.ToLower(e)] = true
	}
	return h
}

func (h *handler) hostAllowed(r *http.Request) bool {
	if h.cfg.AllowAnyHost {
		return true
	}
	return h.hosts[strings.ToLower(r.Host)]
}

func (h *handler) hasCookie(r *http.Request) bool {
	c, err := r.Cookie(h.name)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(h.cookie)) == 1
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("X-Frame-Options", "DENY")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")

	if !h.hostAllowed(r) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}

	// Launch token -> cookie.
	if r.URL.Path == "/" && r.URL.Query().Has("t") {
		given := r.URL.Query().Get("t")
		if subtle.ConstantTimeCompare([]byte(given), []byte(h.cfg.Token)) != 1 {
			http.Error(w, "invalid launch token", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // plain HTTP on loopback: Secure would stop the cookie
			Name:     h.name,
			Value:    h.cookie,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
		hd.Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		if !h.hasCookie(r) {
			hd.Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"open the launch URL printed at start-up"}`))
			return
		}
		hd.Set("Cache-Control", "no-store")
		if h.cfg.API == nil {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix("/api", h.cfg.API).ServeHTTP(w, r)
		return
	}

	h.serveSPA(w, r)
}

// serveSPA serves a file from the build, or index.html for unknown paths.
func (h *handler) serveSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name != "" && name != "index.html" {
		if st, err := fs.Stat(h.assets, name); err == nil && !st.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, h.assets, name) //nolint:gosec // name is cleaned and relative
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	index, err := fs.ReadFile(h.assets, "index.html")
	if err != nil {
		index = []byte(placeholder)
	}
	_, _ = w.Write(index)
}

// IsLoopbackHost reports whether host (no port) is a loopback address or "localhost".
func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
