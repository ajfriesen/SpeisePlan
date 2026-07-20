// Package store opens the SQLite database, applies embedded migrations, and
// exposes the sqlc-generated query set.
package store

import (
	"database/sql"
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
