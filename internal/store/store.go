// Package store opens the SQLite database, applies embedded migrations, and
// exposes the sqlc-generated query set.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	db "speiseplan/internal/db/gen"
	"speiseplan/internal/db/migrations"
)

// Store bundles the raw *sql.DB (for transactions and startup housekeeping) with
// the type-safe query set.
type Store struct {
	DB *sql.DB
	Q  *db.Queries
}

// Open connects to the SQLite file at path (creating parent dirs as needed),
// enables WAL + foreign keys + a busy timeout, runs pending migrations, and
// returns a ready Store.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}

	// modernc.org/sqlite applies these pragmas on every pooled connection.
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)",
		path,
	)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if err := migrate(sqlDB); err != nil {
		sqlDB.Close()
		return nil, err
	}

	return &Store{DB: sqlDB, Q: db.New(sqlDB)}, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func migrate(sqlDB *sql.DB) error {
	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(log.New(io.Discard, "", 0))
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("goose dialect: %w", err)
	}
	if err := goose.Up(sqlDB, "."); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	return nil
}

// SchemaVersion is the highest migration this database has applied. Restore
// compares it against an incoming backup's, so a backup written by a newer
// SpeisePlan is refused rather than half-understood.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	var v sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v.Int64, nil
}

// MetaInstanceID is the app_meta key holding this instance's identity.
const MetaInstanceID = "instance_id"

// InstanceID is the stable identity API clients key on — the Home Assistant
// integration keys its device on it, so it must survive restarts. It lives in
// the database rather than in config, which means a restored backup brings its
// own identity along; callers therefore read it per request instead of caching
// it at startup.
//
// The first call generates and persists one. The insert does nothing when a
// value is already there, so two concurrent first calls settle on the same id
// rather than racing to overwrite each other.
func (s *Store) InstanceID(ctx context.Context) (string, error) {
	if v, err := s.Q.GetMeta(ctx, MetaInstanceID); err == nil && v != "" {
		return v, nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read instance id: %w", err)
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate instance id: %w", err)
	}
	if err := s.Q.InsertMetaIfAbsent(ctx, db.InsertMetaIfAbsentParams{
		Key: MetaInstanceID, Value: hex.EncodeToString(b),
	}); err != nil {
		return "", fmt.Errorf("store instance id: %w", err)
	}
	v, err := s.Q.GetMeta(ctx, MetaInstanceID)
	if err != nil {
		return "", fmt.Errorf("read instance id: %w", err)
	}
	return v, nil
}
