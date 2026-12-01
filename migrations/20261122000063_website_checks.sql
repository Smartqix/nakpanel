-- +goose Up
CREATE TABLE site_website_checks (
    site_id bigint PRIMARY KEY REFERENCES sites(id) ON DELETE CASCADE,
    domain text NOT NULL,
    last_attempted_at timestamptz NOT NULL,
    last_successful_at timestamptz
);

-- +goose Down
DROP TABLE site_website_checks;
