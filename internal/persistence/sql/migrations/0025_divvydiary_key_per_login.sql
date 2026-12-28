-- +goose Up
-- A DivvyDiary account belongs to a person at the keyboard, not to whose
-- money it tracks: one login keeps one key for every person it may see.
-- Keys stored per person are not carried over; they are entered once more.
CREATE TABLE divvydiary_user_keys (
    user_id    TEXT          PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    api_key    TEXT          NOT NULL,
    created_at TIMESTAMP     NOT NULL,
    -- The tax DivvyDiary deducts for this account (a fraction; 0 when it
    -- shows dividends before tax), read from its session at each refresh.
    tax_rate   DECIMAL(19,4)
);
DROP TABLE divvydiary_keys;

-- +goose Down
DROP TABLE divvydiary_user_keys;
