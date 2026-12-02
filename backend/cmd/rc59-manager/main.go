// Command rc59-manager is a classroom file copy and management tool.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dusansimic/rc59-manager/backend/internal/api"
	"github.com/dusansimic/rc59-manager/backend/internal/db"
	"github.com/dusansimic/rc59-manager/backend/internal/jobs"
	"github.com/dusansimic/rc59-manager/backend/internal/keyring"
	"github.com/dusansimic/rc59-manager/backend/internal/status"
	"github.com/dusansimic/rc59-manager/backend/internal/web"
)

var version = "dev"

const (
	defaultListen   = "127.0.0.1:7459"
	portTries       = 10 // try the next 10 ports when busy
	keepJobs        = 200
	keyringInterval = 30 * time.Second
)

type options struct {
	dbPath      string
	listen      string
	noOpen      bool
	dev         bool
	devSeed     bool
	iKnow       bool
	showVersion bool
}

func main() {
	o := parseFlags(flag.CommandLine, os.Args[1:])
	if o.showVersion {
		fmt.Println(version)
		return
	}
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// parseFlags registers the flags on fs and parses args.
func parseFlags(fs *flag.FlagSet, args []string) options {
	var o options
	fs.StringVar(&o.dbPath, "db", "", "database file (default $XDG_DATA_HOME/rc59-manager/rc59.db)")
	fs.StringVar(&o.listen, "listen", defaultListen, "listen address (loopback only)")
	fs.BoolVar(&o.noOpen, "no-open", false, "do not open the browser")
	fs.BoolVar(&o.dev, "dev", false, "development mode (launch token from RCM_DEV_TOKEN)")
	fs.BoolVar(&o.devSeed, "dev-seed", false, "create the TEST classroom with test hosts (development)")
	fs.BoolVar(&o.iKnow, "i-know-what-i-am-doing", false, "allow a non-loopback --listen address")
	fs.BoolVar(&o.showVersion, "version", false, "print the version and exit")
	_ = fs.Parse(args) // the flag set decides how errors end the program
	return o
}

// listenWithRetry listens on addr, or on one of the next portTries ports.
func listenWithRetry(addr string) (net.Listener, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("bad --listen address: %w", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return nil, fmt.Errorf("bad port in --listen: %q", portStr)
	}
	var lastErr error
	for i := 0; i <= portTries; i++ {
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort(host, strconv.Itoa(port+i)))
		if err == nil {
			return ln, nil
		}
		lastErr = err
		if !errors.Is(err, syscall.EADDRINUSE) || port == 0 {
			break
		}
	}
	return nil, fmt.Errorf("listen: %w", lastErr)
}

func run(o options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runCtx(ctx, o, os.Stdout)
}

// runCtx runs the server until ctx ends or the server fails.
func runCtx(ctx context.Context, o options, stdout io.Writer) error {
	host, _, err := net.SplitHostPort(o.listen)
	if err != nil {
		return fmt.Errorf("bad --listen address: %w", err)
	}
	if !web.IsLoopbackHost(host) && !o.iKnow {
		return fmt.Errorf("refusing to listen on non-loopback address %q (use --i-know-what-i-am-doing)", o.listen)
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	dbPath := o.dbPath
	if dbPath == "" {
		if dbPath, err = db.DefaultPath(); err != nil {
			return err
		}
	}
	store, err := db.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	if n, err := store.PruneJobs(ctx, keepJobs); err != nil {
		return fmt.Errorf("prune jobs: %w", err)
	} else if n > 0 {
		slog.Info("pruned old jobs", "count", n)
	}
	if o.devSeed {
		if err := devSeed(ctx, store, testHostsPath(dbPath)); err != nil {
			return err
		}
	}

	cur, err := store.LoadSettings(ctx)
	if err != nil {
		return err
	}
	kr := keyring.New(time.Duration(cur.IdleLockMin)*time.Minute, nil)
	kr.Start(keyringInterval)
	defer kr.Close()

	runner := jobs.NewRunner(store, kr, nil)
	defer runner.Close()
	store.SetBusyCheck(runner.HasRunning)
	prober := status.New(store)
	defer prober.Close()

	token := os.Getenv("RCM_DEV_TOKEN")
	if !o.dev || token == "" {
		if o.dev {
			slog.Warn("RCM_DEV_TOKEN is not set, using a random token")
		}
		if token, err = web.NewToken(); err != nil {
			return err
		}
	}

	ln, err := listenWithRetry(o.listen)
	if err != nil {
		return err
	}
	tcp := ln.Addr().(*net.TCPAddr)
	cfg := web.Config{Token: token, Port: tcp.Port, API: api.New(store, kr, api.WithRunner(runner), api.WithProber(prober))}
	if !web.IsLoopbackHost(host) {
		cfg.ExtraHosts = []string{net.JoinHostPort(host, strconv.Itoa(tcp.Port))}
		cfg.AllowAnyHost = tcp.IP.IsUnspecified()
	}
	srv := &http.Server{
		Handler:           web.NewHandler(cfg),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	shown := host
	if tcp.IP.IsUnspecified() {
		shown = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s/?t=%s", net.JoinHostPort(shown, strconv.Itoa(tcp.Port)), token)
	_, _ = fmt.Fprintf(stdout, "rc59-manager %s\ndatabase: %s\nopen: %s\n", version, dbPath, url)
	if !o.noOpen {
		openBrowser(url)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close()
	}
	return nil
}

func openBrowser(url string) {
	cmd := exec.Command("xdg-open", url) //nolint:gosec,noctx // url is made by the program; the browser outlives requests
	if err := cmd.Start(); err != nil {
		slog.Warn("could not open the browser", "err", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}
