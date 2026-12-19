-- +goose Up
ALTER TABLE dns_zones ADD COLUMN dnssec_enabled boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT dnssec_primary CHECK (NOT dnssec_enabled OR mode='primary');

-- +goose Down
ALTER TABLE dns_zones DROP CONSTRAINT dnssec_primary, DROP COLUMN dnssec_enabled;
