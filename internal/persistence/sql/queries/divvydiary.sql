-- name: GetDivvyDiaryKey :one
SELECT
    api_key
FROM
    divvydiary_keys
WHERE
    person_id = ?;

-- name: SetDivvyDiaryKey :exec
INSERT INTO
    divvydiary_keys (person_id, api_key, created_at)
VALUES
    (?, ?, ?) ON CONFLICT (person_id) DO UPDATE
SET
    api_key = excluded.api_key,
    created_at = excluded.created_at;

-- name: DeleteDivvyDiaryKey :exec
DELETE FROM divvydiary_keys
WHERE
    person_id = ?;

-- name: SetPortfolioDivvyDiary :one
UPDATE portfolios
SET
    divvydiary_portfolio_id = ?
WHERE
    id = ?
    AND person_id = ? RETURNING *;

-- name: ListDivvyDiaryKeys :many
-- Every person with a key: the dividend refresh asks with each one's key.
SELECT
    person_id,
    api_key
FROM
    divvydiary_keys;

-- name: UpsertDividendAnnouncement :exec
INSERT INTO
    dividend_announcements (security_id, ex_date, pay_date, amount, currency, fetched_at)
VALUES
    (?, ?, ?, ?, ?, ?) ON CONFLICT (security_id, ex_date) DO UPDATE
SET
    pay_date = excluded.pay_date,
    amount = excluded.amount,
    currency = excluded.currency,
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
