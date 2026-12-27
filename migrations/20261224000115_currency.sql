-- +goose Up
-- The currency plan prices are shown in. Prices stay in hundredths of it.
ALTER TABLE settings ADD COLUMN currency TEXT NOT NULL DEFAULT 'USD' CHECK (currency ~ '^[A-Z]{3}$');

-- +goose Down
ALTER TABLE settings DROP COLUMN currency;
