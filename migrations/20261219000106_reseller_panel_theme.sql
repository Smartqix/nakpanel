-- +goose Up
ALTER TABLE reseller_accounts ADD COLUMN panel_theme text NOT NULL DEFAULT 'default'
    CHECK (panel_theme IN ('default', 'plum', 'ocean'));

-- +goose Down
ALTER TABLE reseller_accounts DROP COLUMN panel_theme;
