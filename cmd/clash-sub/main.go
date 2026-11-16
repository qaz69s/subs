// Command clash-sub is a self-hosted Mihomo (Clash.Meta) subscription manager.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // embed zoneinfo so TZ works in distroless/scratch

	"github.com/clash-sub/clash-sub/internal/config"
	"github.com/clash-sub/clash-sub/internal/handler"
	"github.com/clash-sub/clash-sub/internal/service"
	"github.com/clash-sub/clash-sub/internal/store"
	"github.com/clash-sub/clash-sub/internal/updater"
	"github.com/clash-sub/clash-sub/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	resetAdmin := flag.Bool("reset-admin", false, "re-apply ADMIN_USER / ADMIN_PASS to the admin account, revoke all sessions, and exit")
	showVersion := flag.Bool("version", false, "print version and exit")
	healthcheck := flag.Bool("healthcheck", false, "GET http://APP_LISTEN/healthz and exit 0 if healthy (for Docker HEALTHCHECK)")
	applyUpdate := flag.Bool("apply-update", false, "(root, run by clash-sub-update.service) install a staged update and restart the service")
	installUpdater := flag.Bool("install-updater", false, "(root) install and enable the systemd units that let the web UI update this binary")
	backup := flag.String("backup", "", "write a consistent online snapshot of the database to this file (VACUUM INTO) and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("clash-sub", version)
		return
	}
	if *applyUpdate || *installUpdater {
		os.Exit(runUpdater(*applyUpdate))
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(2)
	}
	cfg.Version = version
	if *healthcheck {
		os.Exit(runHealthcheck(cfg.Listen))
	}
	if *backup != "" {
		if err := runBackup(cfg.DataDir, *backup); err != nil {
			fmt.Fprintln(os.Stderr, "backup failed:", err)
			os.Exit(1)
		}
		fmt.Println("backup written to", *backup)
		return
	}
	var h slog.Handler
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		h = slog.NewTextHandler(os.Stdout, opts)
	} else {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	log := slog.New(h)
	slog.SetDefault(log)
	if os.Getenv("GOMEMLIMIT") == "" {
		// Soft limit: makes the GC work harder before the heap grows past
		// ~64 MiB (keeps RSS well under the 100 MB target). Override with GOMEMLIMIT.
		debug.SetMemoryLimit(64 << 20)
	}

	if err := run(cfg, log, *resetAdmin); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, log *slog.Logger, resetAdmin bool) error {
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if resetAdmin {
		if err := service.ResetAdmin(ctx, st, cfg.AdminUser, cfg.AdminPass); err != nil {
			return err
		}
		log.Info("admin account reset; all sessions revoked", "username", cfg.AdminUser)
		return nil
	}

	app, err := service.New(ctx, st, cfg, log)
	if err != nil {
		return err
	}
	app.Start()
	srv := handler.New(app, cfg, log, web.Dist())

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if host, _, _ := net.SplitHostPort(cfg.Listen); host != "127.0.0.1" && host != "::1" && host != "localhost" {
		log.Warn("APP_LISTEN is not a loopback address; expose the app only through a reverse proxy", "listen", cfg.Listen)
	}
	if cfg.PublicBaseURL == "" && app.GetSettings().EffectiveBaseURL == "" {
		log.Warn("PUBLIC_BASE_URL is not set; subscription links cannot be built until it is configured in settings")
	}
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				srv.GC()
			}
		}
	}()
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", ln.Addr().String(), "version", version)
		errCh <- httpSrv.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil {
		log.Warn("graceful shutdown incomplete", "err", err)
	}
	app.Stop()
	log.Info("bye")
	return nil
}

func runHealthcheck(listen string) int {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func runBackup(dataDir, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s already exists", dst)
	}
	st, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if _, err = st.DB.Exec(`VACUUM INTO ?`, dst); err != nil {
		return err
	}
	return os.Chmod(dst, 0o600) // contains subscription tokens
}

// runUpdater handles -apply-update / -install-updater. They run as root and
// need only APP_DATA_DIR and UPDATE_* from the environment, not the full config.
func runUpdater(apply bool) int {
	dataDir := os.Getenv("APP_DATA_DIR")
	if dataDir == "" {
		dataDir = "/var/lib/clash-sub"
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot locate executable:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if !apply {
		if err := updater.Install(ctx, dataDir, exe); err != nil {
			fmt.Fprintln(os.Stderr, "install-updater:", err)
			return 1
		}
		fmt.Println("updater installed: clash-sub-update.path is watching", filepath.Join(dataDir, "update"))
		return 0
	}
	repo := strings.TrimSpace(os.Getenv("UPDATE_REPO"))
	if repo == "" {
		repo = updater.DefaultRepo
	}
	c := &updater.Client{Repo: repo, Token: strings.TrimSpace(os.Getenv("UPDATE_GITHUB_TOKEN"))}
	logf := func(f string, a ...any) { fmt.Printf(f+"\n", a...) }
	if err := updater.Apply(ctx, c, dataDir, exe, logf); err != nil {
		return 1
	}
	return 0
}
