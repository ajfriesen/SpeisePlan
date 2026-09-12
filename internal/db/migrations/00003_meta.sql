-- +goose Up
-- Small key/value store for values that are generated once and must survive
-- restarts: the instance id (stable device identity for API clients) and the
-- auto-generated API token.
CREATE TABLE app_meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- +goose Down
DROP TABLE app_meta;
