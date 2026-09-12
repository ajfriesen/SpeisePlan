package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	selfupdate "github.com/creativeprojects/go-selfupdate"

	db "speiseplan/internal/db/gen"
	"speiseplan/internal/server"
	"speiseplan/internal/store"
)

// Build-time values (see .goreleaser.yaml). Set on release:
//   -ldflags "-X main.version=v1.2.3 -X main.defaultUpdateRepo=owner/repo"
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
	password := os.Getenv("SPEISEPLAN_PASSWORD") // optional shared password (HTTP basic auth)

	photoDir := filepath.Join(dataDir, "photos")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		log.Fatalf("create photo dir: %v", err)
	}

	st, err := store.Open(filepath.Join(dataDir, "speiseplan.db"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Prune past staged meals + expired sessions on startup.
	if err := st.Q.PrunePastStaged(context.Background()); err != nil {
		log.Printf("prune staged on startup: %v", err)
	}
	if err := st.Q.DeleteExpiredSessions(context.Background()); err != nil {
		log.Printf("prune sessions on startup: %v", err)
	}

	// Stable identity for API clients: the Home Assistant integration keys its
	// device on this, so it must survive restarts.
	instanceID, err := getOrCreateMeta(context.Background(), st, "instance_id", func() string {
		return hex.EncodeToString(randBytes(16))
	})
	if err != nil {
		log.Fatalf("instance id: %v", err)
	}

	// The API token is generated on first boot so the API works out of the box;
	// SPEISEPLAN_API_TOKEN overrides it and is never written to the database.
	apiToken := os.Getenv("SPEISEPLAN_API_TOKEN")
	if apiToken == "" {
		apiToken, err = getOrCreateMeta(context.Background(), st, "api_token", func() string {
			return base64.RawURLEncoding.EncodeToString(randBytes(32))
		})
		if err != nil {
			log.Fatalf("api token: %v", err)
		}
	}

	srv, err := server.New(st, server.Config{
		PhotoDir:        photoDir,
		Password:        password,
		RPID:            os.Getenv("SPEISEPLAN_RP_ID"),
		RPOrigins:       splitCSV(os.Getenv("SPEISEPLAN_ORIGIN")),
		RPName:          env("SPEISEPLAN_RP_NAME", "SpeisePlan"),
		InsecureCookies: os.Getenv("SPEISEPLAN_INSECURE_COOKIES") != "",
		APIToken:        apiToken,
		InstanceID:      instanceID,
		Version:         version,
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

// getOrCreateMeta reads a persisted value from app_meta, generating and storing
// one on first call. Used for values that must be stable across restarts but
// that nobody should have to invent by hand.
func getOrCreateMeta(ctx context.Context, st *store.Store, key string, gen func() string) (string, error) {
	v, err := st.Q.GetMeta(ctx, key)
	if err == nil && v != "" {
		return v, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	v = gen()
	if err := st.Q.SetMeta(ctx, db.SetMetaParams{Key: key, Value: v}); err != nil {
		return "", err
	}
	return v, nil
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("read random: %v", err)
	}
	return b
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

// splitCSV splits a comma-separated env value into trimmed, non-empty parts.
func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
