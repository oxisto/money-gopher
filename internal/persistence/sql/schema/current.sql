-- current.sql is a hand-maintained snapshot of the final schema, used only
-- by sqlc for type inference (see sqlc.yaml's "schema" path). It is never
-- executed — goose applies internal/persistence/sql/migrations/*.sql at
-- runtime, which is the actual source of truth.
--
-- This split exists because sqlc's "sqlite" engine cannot parse
-- `ALTER TABLE ... ALTER COLUMN ... SET NOT NULL` at all (real SQLite has no
-- such statement, so sqlc's grammar has no rule for it) — but lightsql needs
-- exactly that syntax to tighten person_id after backfilling it. Whenever the
-- migrations change a column's final type or nullability, mirror that change
-- here too.

CREATE TABLE users (
    id           TEXT     PRIMARY KEY,
    issuer       TEXT     NOT NULL,
    subject      TEXT     NOT NULL,
    display_name TEXT     NOT NULL,
    created_at   TIMESTAMP NOT NULL,
    UNIQUE (issuer, subject)
);

CREATE TABLE persons (
    id           TEXT      PRIMARY KEY,
    display_name TEXT      NOT NULL,
    created_at   TIMESTAMP NOT NULL
);

CREATE TABLE user_person_access (
    user_id   TEXT NOT NULL REFERENCES users(id)   ON DELETE CASCADE,
    person_id TEXT NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, person_id)
);

CREATE TABLE cash_accounts (
    id           TEXT     PRIMARY KEY,
    -- Superseded by person_id. Kept only because lightsql cannot DROP
    -- COLUMN; never populated by new rows.
    user_id      TEXT     REFERENCES users(id) ON DELETE CASCADE,
    display_name TEXT     NOT NULL,
    currency     TEXT     NOT NULL,
    iban         TEXT,
    created_at   TIMESTAMP NOT NULL,
    person_id    TEXT     NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    -- 'SAVINGS' or 'LOAN'; NULL is a plain cash account. Migration 0013.
    kind              TEXT,
    -- Declared balance (minor units) and when; set = the account is an
    -- estimate, its transactions do not move the balance. Migration 0013.
    estimated_balance INTEGER,
    estimated_at      TIMESTAMP,
    -- An account or contract number that is not an IBAN. Migration 0016.
    reference         TEXT,
    -- The loan's terms for its repayment forecast. Migration 0027.
    loan_type    TEXT,
    loan_rate    DECIMAL(19,4),
    loan_payment INTEGER,
    loan_until   TIMESTAMP
);

CREATE TABLE portfolios (
    id                TEXT     PRIMARY KEY,
    -- Superseded by person_id. Kept only because lightsql cannot DROP
    -- COLUMN; never populated by new rows.
    user_id           TEXT     REFERENCES users(id) ON DELETE CASCADE,
    display_name      TEXT     NOT NULL,
    cash_account_id   TEXT     NOT NULL REFERENCES cash_accounts(id) ON DELETE RESTRICT,
    created_at        TIMESTAMP NOT NULL,
    person_id         TEXT     NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    -- 'ASSETS' marks the person's "Other assets" portfolio that personal
    -- assets are booked into; NULL for a brokerage portfolio. Migration 0012.
    purpose         TEXT,
    -- The DivvyDiary portfolio the depot is uploaded to. Migration 0023.
    divvydiary_portfolio_id INTEGER
);

CREATE TABLE divvydiary_user_keys (
    user_id    TEXT          PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    api_key    TEXT          NOT NULL,
    created_at TIMESTAMP     NOT NULL,
    tax_rate   DECIMAL(19,4)
);

-- The API calls these assets (a security is one kind); the table keeps its
-- historical name, as do security_id columns elsewhere — renaming would
-- churn every foreign key and query for no behaviour.
CREATE TABLE securities (
    id           TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    -- The security this one derives from (a right, option or warrant's
    -- underlying stock); see migrations/0007_underlying_security.sql.
    underlying_security_id TEXT REFERENCES securities(id) ON DELETE SET NULL,
    -- Superseded by asset_kind: its CHECK cannot be dropped and lightsql
    -- cannot rebuild a referenced table. NULL for every new row.
    kind         TEXT CHECK (kind IN ('STOCK', 'ETF', 'FUND', 'BOND', 'OTHER')),
    -- What the asset is: a SecurityKind of the GraphQL schema (STOCK, ETF,
    -- FUND, BOND, PROPERTY, VEHICLE, LOAN, OTHER), null until set. See
    -- migrations/0011_asset_kind.sql.
    asset_kind   TEXT,
    -- the income tax assumed on what it pays, in basis points
    tax_rate_bp INTEGER,
    -- The owner of a personal asset (the office room, the car); visible to
    -- that person alone. NULL = shared listed instrument. Migration 0012.
    person_id    TEXT REFERENCES persons(id) ON DELETE CASCADE
);

CREATE TABLE security_identifiers (
    security_id TEXT NOT NULL REFERENCES securities(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    value       TEXT NOT NULL,
    PRIMARY KEY (security_id, kind, value)
);

CREATE TABLE listings (
    id             TEXT PRIMARY KEY,
    security_id    TEXT NOT NULL REFERENCES securities(id) ON DELETE CASCADE,
    exchange       TEXT,
    ticker         TEXT NOT NULL,
    currency       TEXT NOT NULL,
    quote_provider TEXT,
    UNIQUE (security_id, ticker)
);

CREATE TABLE quotes (
    listing_id TEXT    NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    time       TIMESTAMP NOT NULL,
    price      DECIMAL(19,4) NOT NULL,
    PRIMARY KEY (listing_id, time)
);

-- ECB reference rates: how many units of currency one euro buys at time
-- (the reference date, midnight UTC). See migration 0008.
CREATE TABLE fx_rates (
    currency TEXT      NOT NULL,
    time     TIMESTAMP NOT NULL,
    rate     DECIMAL(19,4) NOT NULL,
    PRIMARY KEY (currency, time)
);

CREATE TABLE documents (
    id              TEXT     PRIMARY KEY,
    -- Superseded by person_id. Kept only because lightsql cannot DROP
    -- COLUMN; never populated by new rows.
    user_id         TEXT     REFERENCES users(id) ON DELETE CASCADE,
    filename        TEXT     NOT NULL,
    content_type    TEXT     NOT NULL,
    data            BYTEA    NOT NULL,
    state           TEXT     NOT NULL,
    detected_bank   TEXT,
    extracted_text  TEXT,
    error           TEXT,
    settlement_iban TEXT,
    transaction_date TIMESTAMP,
    created_at      TIMESTAMP NOT NULL,
    person_id       TEXT     NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    -- SHA-256 of data, hex; see migrations/0010_document_hash.sql.
    content_hash    TEXT
);

CREATE TABLE transactions (
    id              TEXT     PRIMARY KEY,
    type            TEXT     NOT NULL,
    time            TIMESTAMP NOT NULL,
    portfolio_id    TEXT     REFERENCES portfolios(id)    ON DELETE CASCADE,
    security_id     TEXT     REFERENCES securities(id)    ON DELETE RESTRICT,
    cash_account_id TEXT     REFERENCES cash_accounts(id) ON DELETE CASCADE,
    units           REAL     NOT NULL,
    price           DECIMAL(19,4),
    fees            INTEGER  NOT NULL,
    taxes           INTEGER  NOT NULL,
    cash_delta      INTEGER  NOT NULL,
    currency        TEXT     NOT NULL,
    source          TEXT     NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    -- The document this transaction was imported from, if any (see
    -- migrations/0004_transaction_document.sql).
    document_id     TEXT     REFERENCES documents(id) ON DELETE SET NULL,
    -- FX bond support (see migrations/0005_fx_rate.sql): NULL price_currency
    -- means Price is denominated in currency (the common case).
    price_currency  TEXT,
    fx_rate         DECIMAL(19,4),
    -- Shared by the two legs of a transfer between own accounts. Migration 0014.
    transfer_id     TEXT,
    -- Booked by a schedule, for this occurrence; document_id stays NULL until
    -- a statement confirms it. Migration 0017.
    schedule_id     TEXT,
    scheduled_for   TIMESTAMP,
    -- Free text: the statement's wording for the row, or the person's own.
    -- Lists show it as the title when set. Migration 0018.
    note            TEXT
);

-- Recurring cash flows (migration 0017): a schedule lands on cash_account_id;
-- a TRANSFER is paid from counterpart_account_id; a DIVIDEND names its
-- security. books = 1 means due occurrences are written as transactions.
CREATE TABLE schedules (
    id                     TEXT      PRIMARY KEY,
    person_id              TEXT      NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    display_name           TEXT      NOT NULL,
    -- DEPOSIT_CASH, WITHDRAW_CASH, INTEREST, ACCOUNT_FEES, DIVIDEND, TRANSFER
    type                   TEXT      NOT NULL,
    cash_account_id        TEXT      NOT NULL REFERENCES cash_accounts(id) ON DELETE CASCADE,
    counterpart_account_id TEXT      REFERENCES cash_accounts(id) ON DELETE CASCADE,
    security_id            TEXT      REFERENCES securities(id) ON DELETE CASCADE,
    -- MONTHLY, QUARTERLY, YEARLY
    recurrence             TEXT      NOT NULL,
    day_of_month           INTEGER   NOT NULL,
    start_date             TIMESTAMP NOT NULL,
    end_date               TIMESTAMP,
    books                  INTEGER   NOT NULL DEFAULT 0,
    created_at             TIMESTAMP NOT NULL DEFAULT (now())
);

-- The amount in force from a date on; the first step gates the schedule.
CREATE TABLE schedule_steps (
    schedule_id TEXT      NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
    from_date   TIMESTAMP NOT NULL,
    amount      INTEGER   NOT NULL,
    PRIMARY KEY (schedule_id, from_date)
);

-- Every document that describes a transaction: the one it was imported
-- from (also transactions.document_id) and every statement that confirmed
-- it since. Migration 0019.
CREATE TABLE transaction_documents (
    transaction_id TEXT      NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    document_id    TEXT      NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    linked_at      TIMESTAMP NOT NULL DEFAULT (now()),
    PRIMARY KEY (transaction_id, document_id)
);

-- A plan: where a person's net worth is heading. Migration 0020.
CREATE TABLE plans (
    id              TEXT      PRIMARY KEY,
    person_id       TEXT      NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    display_name    TEXT      NOT NULL,
    -- the first of a month, midnight UTC
    start_date      TIMESTAMP NOT NULL,
    horizon_months  INTEGER   NOT NULL,
    starting_amount INTEGER,
    contribution    INTEGER,
    -- annual cost drag on every growing bucket, in basis points
    cost_bp         INTEGER   NOT NULL DEFAULT 0,
    created_at      TIMESTAMP NOT NULL DEFAULT (now())
);

-- One row per kind of wealth: the share of the contribution it receives
-- (NULL = split like the current allocation) and its annual return and
-- volatility, in basis points.
CREATE TABLE plan_assumptions (
    plan_id       TEXT    NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    bucket        TEXT    NOT NULL,
    weight_bp     INTEGER,
    return_bp     INTEGER NOT NULL,
    volatility_bp INTEGER NOT NULL,
    PRIMARY KEY (plan_id, bucket)
);

CREATE TABLE staged_transactions (
    id            TEXT     PRIMARY KEY,
    document_id   TEXT     NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    type          TEXT     NOT NULL,
    time          TIMESTAMP NOT NULL,
    units         REAL     NOT NULL,
    price         DECIMAL(19,4),
    fees          INTEGER  NOT NULL,
    taxes         INTEGER  NOT NULL,
    cash_delta    INTEGER  NOT NULL,
    currency      TEXT     NOT NULL,
    security_hint TEXT,
    isin          TEXT,
    security_id   TEXT     REFERENCES securities(id) ON DELETE SET NULL,
    created_at    TIMESTAMP NOT NULL,
    price_currency TEXT,
    fx_rate       DECIMAL(19,4),
    -- The kind the parser suggests for a security yet to be created.
    security_kind TEXT,
    -- Which of the document's accounts the row belongs to, when a document
    -- carries more than one statement.
    account_hint  TEXT,
    -- The statement's wording for the row. Migration 0018.
    note          TEXT
);

CREATE TABLE sessions (
    id         TEXT     PRIMARY KEY,
    user_id    TEXT     NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    person_id  TEXT REFERENCES persons(id) ON DELETE SET NULL
);

CREATE TABLE dividend_announcements (
    security_id TEXT          NOT NULL REFERENCES securities(id) ON DELETE CASCADE,
    ex_date     TIMESTAMP     NOT NULL,
    pay_date    TIMESTAMP     NOT NULL,
    amount      DECIMAL(19,4) NOT NULL,
    currency    TEXT          NOT NULL,
    forecast    BOOLEAN       NOT NULL DEFAULT false,
    special     BOOLEAN       NOT NULL DEFAULT false,
    fetched_at  TIMESTAMP     NOT NULL,
    PRIMARY KEY (security_id, ex_date)
);

CREATE TABLE api_tokens (
    id           TEXT      PRIMARY KEY,
    user_id      TEXT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT      NOT NULL,
    token_hash   TEXT      NOT NULL UNIQUE,
    scope        TEXT      NOT NULL,
    created_at   TIMESTAMP NOT NULL,
    expires_at   TIMESTAMP NOT NULL,
    last_used_at TIMESTAMP
);
