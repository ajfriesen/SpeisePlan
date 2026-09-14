-- name: GetMeta :one
SELECT value FROM app_meta WHERE key=?;

-- name: SetMeta :exec
INSERT INTO app_meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value;

-- name: InsertMetaIfAbsent :exec
INSERT INTO app_meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO NOTHING;
