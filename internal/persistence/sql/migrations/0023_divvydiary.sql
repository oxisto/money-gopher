-- +goose Up
-- A person's DivvyDiary API key, for uploading their depots there and
-- reading dividend announcements. The API only ever says whether one is set.
CREATE TABLE divvydiary_keys (
    person_id  TEXT      PRIMARY KEY REFERENCES persons(id) ON DELETE CASCADE,
    api_key    TEXT      NOT NULL,
    created_at TIMESTAMP NOT NULL
);

-- The DivvyDiary portfolio a depot is uploaded to; NULL when none.
ALTER TABLE portfolios ADD COLUMN divvydiary_portfolio_id INTEGER;

-- +goose Down
DROP TABLE divvydiary_keys;
