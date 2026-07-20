-- +goose Up
CREATE TABLE users (
  id           INTEGER PRIMARY KEY,
  username     TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL DEFAULT '',
  handle       BLOB NOT NULL UNIQUE,          -- opaque WebAuthn user id (random bytes)
  created_at   TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE credentials (
  id            INTEGER PRIMARY KEY,
  user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id BLOB NOT NULL UNIQUE,         -- raw credential ID, used for login lookup
  data          TEXT NOT NULL,                -- JSON of webauthn.Credential (pubkey, sign count, flags…)
  label         TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL DEFAULT (datetime('now')),
  last_used_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_credentials_user ON credentials(user_id);

CREATE TABLE sessions (
  token      TEXT PRIMARY KEY,               -- random 32-byte token (base64url)
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  expires_at TEXT NOT NULL
);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

-- +goose Down
DROP TABLE sessions;
DROP TABLE credentials;
DROP TABLE users;
