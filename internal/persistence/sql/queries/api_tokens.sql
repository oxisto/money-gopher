-- name: CreateAPIToken :one
INSERT INTO
    api_tokens (id, user_id, name, token_hash, scope, created_at, expires_at)
VALUES
    (?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: GetAPITokenByHash :one
SELECT
    *
FROM
    api_tokens
WHERE
    token_hash = ?
    AND expires_at > now();

-- name: ListAPITokens :many
SELECT
    *
FROM
    api_tokens
WHERE
    user_id = ?
ORDER BY
    created_at DESC;

-- name: TouchAPIToken :exec
UPDATE api_tokens
SET
    last_used_at = ?
WHERE
    id = ?;

-- name: DeleteAPIToken :execrows
DELETE FROM api_tokens
WHERE
    id = ?
    AND user_id = ?;
