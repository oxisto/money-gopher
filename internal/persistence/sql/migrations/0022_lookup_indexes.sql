-- +goose Up
-- lightsql answers an equality on every column of an index through that
-- index (v0.8.0); a prefix of a multi-column index still reads the whole
-- table. These are the single columns the queries filter or join on.
CREATE INDEX IF NOT EXISTS idx_user_person_access_user ON user_person_access(user_id);
CREATE INDEX IF NOT EXISTS idx_user_person_access_person ON user_person_access(person_id);
CREATE INDEX IF NOT EXISTS idx_cash_accounts_person ON cash_accounts(person_id);
CREATE INDEX IF NOT EXISTS idx_portfolios_person ON portfolios(person_id);
CREATE INDEX IF NOT EXISTS idx_securities_person ON securities(person_id);
CREATE INDEX IF NOT EXISTS idx_security_identifiers_security ON security_identifiers(security_id);
CREATE INDEX IF NOT EXISTS idx_listings_security ON listings(security_id);
CREATE INDEX IF NOT EXISTS idx_quotes_listing ON quotes(listing_id);
CREATE INDEX IF NOT EXISTS idx_documents_person ON documents(person_id);
CREATE INDEX IF NOT EXISTS idx_transactions_portfolio ON transactions(portfolio_id);
CREATE INDEX IF NOT EXISTS idx_transactions_security ON transactions(security_id);
CREATE INDEX IF NOT EXISTS idx_transactions_cash_account ON transactions(cash_account_id);
CREATE INDEX IF NOT EXISTS idx_transactions_document ON transactions(document_id);
CREATE INDEX IF NOT EXISTS idx_transactions_schedule_only ON transactions(schedule_id);
CREATE INDEX IF NOT EXISTS idx_schedules_person ON schedules(person_id);
CREATE INDEX IF NOT EXISTS idx_schedules_cash_account ON schedules(cash_account_id);
CREATE INDEX IF NOT EXISTS idx_schedule_steps_schedule ON schedule_steps(schedule_id);
CREATE INDEX IF NOT EXISTS idx_transaction_documents_transaction ON transaction_documents(transaction_id);
CREATE INDEX IF NOT EXISTS idx_transaction_documents_document ON transaction_documents(document_id);
CREATE INDEX IF NOT EXISTS idx_plans_person ON plans(person_id);
CREATE INDEX IF NOT EXISTS idx_plan_assumptions_plan ON plan_assumptions(plan_id);
CREATE INDEX IF NOT EXISTS idx_sessions_person ON sessions(person_id);

-- +goose Down
DROP INDEX IF EXISTS idx_user_person_access_user;
DROP INDEX IF EXISTS idx_user_person_access_person;
DROP INDEX IF EXISTS idx_cash_accounts_person;
DROP INDEX IF EXISTS idx_portfolios_person;
DROP INDEX IF EXISTS idx_securities_person;
DROP INDEX IF EXISTS idx_security_identifiers_security;
DROP INDEX IF EXISTS idx_listings_security;
DROP INDEX IF EXISTS idx_quotes_listing;
DROP INDEX IF EXISTS idx_documents_person;
DROP INDEX IF EXISTS idx_transactions_portfolio;
DROP INDEX IF EXISTS idx_transactions_security;
DROP INDEX IF EXISTS idx_transactions_cash_account;
DROP INDEX IF EXISTS idx_transactions_document;
DROP INDEX IF EXISTS idx_transactions_schedule_only;
DROP INDEX IF EXISTS idx_schedules_person;
DROP INDEX IF EXISTS idx_schedules_cash_account;
DROP INDEX IF EXISTS idx_schedule_steps_schedule;
DROP INDEX IF EXISTS idx_transaction_documents_transaction;
DROP INDEX IF EXISTS idx_transaction_documents_document;
DROP INDEX IF EXISTS idx_plans_person;
DROP INDEX IF EXISTS idx_plan_assumptions_plan;
DROP INDEX IF EXISTS idx_sessions_person;
