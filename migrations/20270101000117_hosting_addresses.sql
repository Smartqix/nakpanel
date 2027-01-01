-- +goose Up
-- Only an operator can publish an address already bound to this server.
CREATE TABLE hosting_addresses (
    address inet PRIMARY KEY,
    subscription_id bigint REFERENCES subscriptions(id) ON DELETE CASCADE,
    is_default boolean NOT NULL DEFAULT false,
    CHECK (subscription_id IS NULL OR NOT is_default),
    CHECK (masklen(address)=CASE family(address) WHEN 4 THEN 32 ELSE 128 END)
);
CREATE UNIQUE INDEX hosting_default_family ON hosting_addresses(family(address)) WHERE is_default;
CREATE UNIQUE INDEX hosting_reservation_family ON hosting_addresses(subscription_id,family(address)) WHERE subscription_id IS NOT NULL;
ALTER TABLE dns_zones ADD COLUMN service_address text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE dns_zones DROP COLUMN service_address;
DROP TABLE hosting_addresses;
