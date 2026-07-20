package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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

	// Prune past staged meals on startup so the plan self-cleans.
	if err := st.Q.PrunePastStaged(context.Background()); err != nil {
		log.Printf("prune on startup: %v", err)
	}

	srv := server.New(st, server.Config{PhotoDir: photoDir, Password: password})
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
