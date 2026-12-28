-- name: GetDivvyDiaryKey :one
SELECT
    api_key
FROM
    divvydiary_user_keys
WHERE
    user_id = ?;

-- name: SetDivvyDiaryKey :exec
INSERT INTO
    divvydiary_user_keys (user_id, api_key, created_at)
VALUES
    (?, ?, ?) ON CONFLICT (user_id) DO UPDATE
SET
    api_key = excluded.api_key,
    created_at = excluded.created_at;

-- name: DeleteDivvyDiaryKey :exec
DELETE FROM divvydiary_user_keys
WHERE
    user_id = ?;

-- name: SetPortfolioDivvyDiary :one
UPDATE portfolios
SET
    divvydiary_portfolio_id = ?
WHERE
    id = ?
    AND person_id = ? RETURNING *;

-- name: ListDivvyDiaryKeys :many
-- Every login with a key: the refresh reads each one's tax setting.
SELECT
    user_id,
    api_key
FROM
    divvydiary_user_keys;

-- name: UpsertDividendAnnouncement :exec
INSERT INTO
    dividend_announcements (security_id, ex_date, pay_date, amount, currency, forecast, special, fetched_at)
VALUES
    (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (security_id, ex_date) DO UPDATE
SET
    pay_date = excluded.pay_date,
    amount = excluded.amount,
    currency = excluded.currency,
    forecast = excluded.forecast,
    special = excluded.special,
    fetched_at = excluded.fetched_at;

-- name: ListDividendAnnouncements :many
SELECT
    *
FROM
    dividend_announcements
WHERE
    security_id = ?
ORDER BY
    ex_date;

-- name: SetDivvyDiaryTaxRate :exec
UPDATE divvydiary_user_keys
SET
    tax_rate = ?
WHERE
    user_id = ?;

-- name: GetDivvyDiaryTaxRate :one
SELECT
    tax_rate
FROM
    divvydiary_user_keys
WHERE
    user_id = ?;
