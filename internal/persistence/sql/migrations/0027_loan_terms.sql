-- +goose Up
-- The terms of a loan account, for its repayment forecast: ANNUITY (a
-- fixed instalment of interest and repayment) or INTEREST_ONLY (endfällig:
-- interest only, repaid in one sum at the end); the nominal yearly rate
-- in percent; the monthly instalment of an annuity; and the end of the
-- fixed-rate period, or the day an interest-only loan falls due.
ALTER TABLE cash_accounts ADD COLUMN loan_type TEXT;
ALTER TABLE cash_accounts ADD COLUMN loan_rate DECIMAL(19,4);
ALTER TABLE cash_accounts ADD COLUMN loan_payment INTEGER;
ALTER TABLE cash_accounts ADD COLUMN loan_until TIMESTAMP;

-- +goose Down
