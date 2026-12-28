-- name: CreateCashAccount :one
INSERT INTO
    cash_accounts (id, person_id, display_name, currency, iban, kind, estimated_balance, estimated_at, reference)
VALUES
    (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: GetCashAccountByIBAN :one
SELECT
    *
FROM
    cash_accounts
WHERE
    iban = ?
    AND person_id = ?;

-- name: GetCashAccount :one
SELECT
    *
FROM
    cash_accounts
WHERE
    id = ?
    AND person_id = ?;

-- name: ListCashAccounts :many
SELECT
    *
FROM
    cash_accounts
WHERE
    person_id = ?
ORDER BY
    display_name;

-- name: UpdateCashAccount :one
UPDATE cash_accounts
SET
    display_name = ?,
    iban = ?,
    kind = ?,
    estimated_balance = ?,
    estimated_at = ?,
    reference = ?
WHERE
    id = ?
    AND person_id = ? RETURNING *;

-- name: DeleteCashAccount :execrows
DELETE FROM cash_accounts
WHERE
    id = ?
    AND person_id = ?;

-- name: GetCashAccountBalance :one
SELECT
    CAST(COALESCE(SUM(cash_delta), 0) AS INTEGER) AS balance
FROM
    transactions
WHERE
    cash_account_id = ?;

-- name: ListCashAccountsWithIBAN :many
SELECT
    *
FROM
    cash_accounts
WHERE
    iban IS NOT NULL;

-- name: SetCashAccountIBAN :exec
UPDATE cash_accounts
SET
    iban = ?
WHERE
    id = ?;

-- name: GetCashAccountAnyPerson :one
-- An account by its ID alone, whoever it belongs to; callers check that
-- the login may see that person.
SELECT
    *
FROM
    cash_accounts
WHERE
    id = ?;

-- name: SetCashAccountLoanTerms :one
UPDATE cash_accounts
SET
    loan_type = ?,
    loan_rate = ?,
    loan_payment = ?,
    loan_until = ?
WHERE
    id = ?
    AND person_id = ? RETURNING *;
