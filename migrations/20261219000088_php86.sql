-- +goose Up
-- Assignment still requires a ready installed runtime and an explicit plan offer.
ALTER TABLE sites DROP CONSTRAINT sites_php_version_check;
ALTER TABLE sites ADD CONSTRAINT sites_php_version_check
    CHECK (php_version IN ('8.2','8.3','8.4','8.5','8.6'));

-- +goose Down
ALTER TABLE sites DROP CONSTRAINT sites_php_version_check;
ALTER TABLE sites ADD CONSTRAINT sites_php_version_check
    CHECK (php_version IN ('8.2','8.3','8.4','8.5'));
