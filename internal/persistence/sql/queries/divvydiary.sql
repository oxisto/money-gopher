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
