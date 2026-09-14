package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"

	"speiseplan/internal/server"
	"speiseplan/internal/store"
)

// Build-time values (see .goreleaser.yaml). Set on release:
//
//	-ldflags "-X main.version=v1.2.3 -X main.defaultUpdateRepo=owner/repo"
var (
	version           = "dev"
	defaultUpdateRepo = "ajfriesen/SpeisePlan" // GitHub owner/repo (overridable at build/run)
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("SpeisePlan %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	// Auto-update from the release host, then re-exec the new binary (best-effort;
	// no-op for dev builds, when unconfigured, or when the binary isn't writable).
	maybeSelfUpdate()

	addr := env("SPEISEPLAN_ADDR", ":8080")
	dataDir := env("SPEISEPLAN_DATA", "data")

	// Where a phone can reach this SpeisePlan. Only the QR code that stands in
	// for a missing photo needs it, so a bad value disables that rather than
	// stopping the app: the meal plan still works without it.
	publicURL := strings.TrimSuffix(strings.TrimSpace(os.Getenv("SPEISEPLAN_PUBLIC_URL")), "/")
	if publicURL != "" {
		if u, err := url.Parse(publicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			log.Printf("SPEISEPLAN_PUBLIC_URL %q is not an http(s) URL like http://speiseplan.local:8080; "+
				"recipes without a photo will 404 instead of returning a QR code", publicURL)
			publicURL = ""
		}
	}

	photoDir := filepath.Join(dataDir, "photos")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		log.Fatalf("create photo dir: %v", err)
	}

	st, err := store.Open(filepath.Join(dataDir, "speiseplan.db"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Prune past staged meals on startup.
	if err := st.Q.PrunePastStaged(context.Background()); err != nil {
		log.Printf("prune staged on startup: %v", err)
	}

	// Stable identity for API clients: the Home Assistant integration keys its
	// device on this. Handlers read it from the store per request — a restored
	// backup brings its own — but minting it here keeps the first request from
	// paying for it.
	if _, err := st.InstanceID(context.Background()); err != nil {
		log.Fatalf("instance id: %v", err)
	}

	srv, err := server.New(st, server.Config{
		DataDir:   dataDir,
		PhotoDir:  photoDir,
		PublicURL: publicURL,
		Version:   version,
	})
	if err != nil {
		log.Fatalf("server: %v", err)
	}
	httpSrv := &http.Server{Addr: addr, Handler: srv}

	// Graceful shutdown on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("SpeisePlan listening on http://localhost%s (data: %s)", addr, dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down…")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// maybeSelfUpdate checks the configured GitHub release for a newer version,
// replaces this binary in place, and re-execs it. Everything here is best-effort:
// any problem logs and lets the current version keep running.
func maybeSelfUpdate() {
	if version == "dev" {
		return // never auto-update unversioned dev builds
	}
	if os.Getenv("_SPEISEPLAN_UPDATED") == "1" {
		return // just re-exec'd after an update — don't loop
	}
	if strings.EqualFold(os.Getenv("SPEISEPLAN_UPDATE"), "off") {
		return
	}
	repo := env("SPEISEPLAN_UPDATE_REPO", defaultUpdateRepo)
	if repo == "" {
		return // not configured
	}

	src, err := selfupdate.NewGitHubSource(selfupdate.GitHubConfig{
		APIToken:          os.Getenv("SPEISEPLAN_UPDATE_TOKEN"), // optional; for private repos / rate limits
		EnterpriseBaseURL: os.Getenv("SPEISEPLAN_UPDATE_HOST"),  // optional; only for GitHub Enterprise
	})
	if err != nil {
		log.Printf("self-update: %v", err)
		return
	}
	up, err := selfupdate.NewUpdater(selfupdate.Config{Source: src})
	if err != nil {
		log.Printf("self-update: %v", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	latest, err := up.UpdateSelf(ctx, version, selfupdate.ParseSlug(repo))
	if err != nil {
		log.Printf("self-update: %v", err)
		return
	}
	if latest == nil || !latest.GreaterThan(version) {
		return // already up to date
	}

	log.Printf("self-update: %s -> %s, restarting…", version, latest.Version())
	exe, err := os.Executable()
	if err != nil {
		log.Printf("self-update: cannot find executable (%v); please restart", err)
		return
	}
	envv := append(os.Environ(), "_SPEISEPLAN_UPDATED=1")
	if err := syscall.Exec(exe, os.Args, envv); err != nil {
		log.Printf("self-update: re-exec failed (%v); please restart", err)
	}
}
