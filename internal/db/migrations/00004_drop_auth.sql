-- +goose Up
-- SpeisePlan no longer authenticates anyone. It runs as a Home Assistant add-on
-- behind ingress, which Home Assistant itself authenticates; anywhere else, put
-- it behind a reverse proxy if you want a login. So the accounts, passkeys and
-- sessions these tables held have no remaining purpose.
--
-- Recipes, ingredients, staged meals and app_meta are untouched; nothing else
-- references these tables.
DROP TABLE IF EXISTS sessions;      -- before users: avoids the FK cascade
DROP TABLE IF EXISTS credentials;
DROP TABLE IF EXISTS users;

-- +goose Down
-- Restores the 00002 shape as empty tables. The passkeys and sessions dropped
-- above are not recoverable.
CREATE TABLE users (
  id           INTEGER PRIMARY KEY,
  username     TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL DEFAULT '',
  handle       BLOB NOT NULL UNIQUE,
  created_at   TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE credentials (
  id            INTEGER PRIMARY KEY,
  user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id BLOB NOT NULL UNIQUE,
  data          TEXT NOT NULL,
  label         TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL DEFAULT (datetime('now')),
  last_used_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_credentials_user ON credentials(user_id);

CREATE TABLE sessions (
  token      TEXT PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  expires_at TEXT NOT NULL
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);
