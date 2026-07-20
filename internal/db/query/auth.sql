-- name: CreateUser :one
INSERT INTO users (username, display_name, handle) VALUES (?, ?, ?) RETURNING *;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = ?;

-- name: GetUserByHandle :one
SELECT * FROM users WHERE handle = ?;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = ?;

-- name: InsertCredential :exec
INSERT INTO credentials (user_id, credential_id, data, label) VALUES (?, ?, ?, ?);

-- name: ListCredentialsByUser :many
SELECT * FROM credentials WHERE user_id = ? ORDER BY created_at;

-- name: GetCredentialByCredentialID :one
SELECT * FROM credentials WHERE credential_id = ?;

-- name: UpdateCredentialData :exec
UPDATE credentials SET data = ?, last_used_at = datetime('now') WHERE credential_id = ?;

-- name: DeleteCredential :exec
DELETE FROM credentials WHERE id = ? AND user_id = ?;

-- name: CreateSession :exec
INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?);

-- name: GetSession :one
SELECT s.user_id, u.username, u.display_name
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token = ? AND s.expires_at > datetime('now');

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= datetime('now');
