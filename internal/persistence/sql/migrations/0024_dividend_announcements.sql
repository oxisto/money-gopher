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
    fetched_at  TIMESTAMP     NOT NULL,
    PRIMARY KEY (security_id, ex_date)
);
CREATE INDEX idx_dividend_announcements_security ON dividend_announcements(security_id);

-- +goose Down
DROP TABLE dividend_announcements;
