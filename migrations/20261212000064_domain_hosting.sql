-- +goose Up
ALTER TABLE sites
    ADD COLUMN web_mode text NOT NULL DEFAULT '' CHECK (web_mode IN ('','static','spa','forward','alias','dns','mail')),
    ADD COLUMN web_target text NOT NULL DEFAULT '',
    ADD COLUMN alias_site_id bigint REFERENCES sites(id) ON DELETE RESTRICT,
    ADD CONSTRAINT site_web_destination CHECK (
        (web_mode IN ('alias','forward')) = (web_target <> '')
        AND (web_mode='alias') = (alias_site_id IS NOT NULL)
        AND alias_site_id IS DISTINCT FROM id
    );
CREATE INDEX sites_alias_target ON sites(alias_site_id) WHERE alias_site_id IS NOT NULL;

-- +goose Down
ALTER TABLE sites DROP COLUMN alias_site_id, DROP COLUMN web_target, DROP COLUMN web_mode;
