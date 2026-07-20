package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"speiseplan/internal/server"
	"speiseplan/internal/store"
)

func main() {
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

	srv, err := server.New(st, server.Config{
		PhotoDir:        photoDir,
		Password:        password,
		RPID:            os.Getenv("SPEISEPLAN_RP_ID"),
		RPOrigins:       splitCSV(os.Getenv("SPEISEPLAN_ORIGIN")),
		RPName:          env("SPEISEPLAN_RP_NAME", "SpeisePlan"),
		InsecureCookies: os.Getenv("SPEISEPLAN_INSECURE_COOKIES") != "",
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
