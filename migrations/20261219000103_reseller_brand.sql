-- +goose Up
ALTER TABLE reseller_accounts ADD COLUMN panel_brand text NOT NULL DEFAULT ''
    CHECK (char_length(panel_brand)<=48 AND panel_brand !~ '[[:cntrl:]]');

-- +goose Down
ALTER TABLE reseller_accounts DROP COLUMN panel_brand;
