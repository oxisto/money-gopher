-- +goose Up
-- The income tax assumed on what an asset pays, in basis points: rent
-- arrives before tax, unlike a dividend, and is taxed with the income.
ALTER TABLE securities ADD COLUMN tax_rate_bp INTEGER;

-- +goose Down
