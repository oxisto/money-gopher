-- +goose Up
-- Dividends announced or paid per security, as DivvyDiary reports them:
-- public data, shared by every person holding the security. Amount is per
-- share, before tax, in currency.
CREATE TABLE dividend_announcements (
    security_id TEXT          NOT NULL REFERENCES securities(id) ON DELETE CASCADE,
    ex_date     TIMESTAMP     NOT NULL,
    pay_date    TIMESTAMP     NOT NULL,
    amount      DECIMAL(19,4) NOT NULL,
    currency    TEXT          NOT NULL,
    -- DivvyDiary's own estimate, not announced by the company yet.
    forecast    BOOLEAN       NOT NULL DEFAULT false,
    special     BOOLEAN       NOT NULL DEFAULT false,
    fetched_at  TIMESTAMP     NOT NULL,
    PRIMARY KEY (security_id, ex_date)
);
CREATE INDEX idx_dividend_announcements_security ON dividend_announcements(security_id);

-- The tax DivvyDiary deducts for the person (a fraction; 0 when it shows
-- dividends before tax), read from their session at each refresh.
ALTER TABLE divvydiary_keys ADD COLUMN tax_rate DECIMAL(19,4);

-- +goose Down
DROP TABLE dividend_announcements;
