-- +goose Up
-- A personal access token lets a script use the API as the login it
-- belongs to. Only the SHA-256 of the token is kept; the token itself is
-- shown once, when it is made.
CREATE TABLE api_tokens (
    id           TEXT      PRIMARY KEY,
    user_id      TEXT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT      NOT NULL,
    token_hash   TEXT      NOT NULL UNIQUE,
    -- READ or WRITE: a READ token reaches queries only.
    scope        TEXT      NOT NULL,
    created_at   TIMESTAMP NOT NULL,
    expires_at   TIMESTAMP NOT NULL,
    last_used_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens(user_id);

-- +goose Down
DROP TABLE api_tokens;
