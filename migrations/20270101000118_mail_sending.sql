-- +goose Up
ALTER TABLE mail_domains ADD COLUMN dkim_public_record text NOT NULL DEFAULT '';
-- Only one row per customer. A pause survives the UTC hour rollover.
CREATE TABLE mail_sending (
    customer_id bigint PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    paused boolean NOT NULL DEFAULT false,
    window_start timestamptz NOT NULL DEFAULT date_trunc('hour',now(),'UTC'),
    accepted integer NOT NULL DEFAULT 0 CHECK (accepted >= 0),
    refused bigint NOT NULL DEFAULT 0 CHECK (refused >= 0)
);

-- A customer cannot multiply the allowance by adding domains or subscriptions.
-- Use the strictest active mail plan, including its subscription override.
CREATE VIEW mail_sending_limits AS
SELECT s.customer_id, min(coalesce(nullif(coalesce(
    (o.policy_patch #>> '{mail,external_recipients_per_hour}')::integer,
    (e.hosting_policy #>> '{mail,external_recipients_per_hour}')::integer
),0),200)) AS hourly_limit
FROM subscriptions s
JOIN subscription_entitlements e ON e.subscription_id=s.id
LEFT JOIN subscription_policy_overrides o ON o.subscription_id=s.id
WHERE s.status='active' AND EXISTS (
    SELECT 1 FROM mail_domains d WHERE d.subscription_id=s.id AND d.enabled AND d.effective_enabled AND NOT d.delete_requested
)
GROUP BY s.customer_id;

CREATE VIEW mail_sending_status AS
SELECT limits.customer_id,limits.hourly_limit,coalesce(m.paused,false) AS paused,
       CASE WHEN m.window_start=date_trunc('hour',now(),'UTC') THEN m.accepted ELSE 0 END AS accepted,
       CASE WHEN m.window_start=date_trunc('hour',now(),'UTC') THEN m.refused ELSE 0 END AS refused
FROM mail_sending_limits limits LEFT JOIN mail_sending m USING(customer_id);

-- Stalwart calls this only for an authenticated external RCPT. Resolve the
-- mailbox owner here, never from a client-provided envelope sender or ID.
-- +goose StatementBegin
CREATE FUNCTION nakpanel_reserve_mail_recipient(login_address text) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    owner_id bigint;
    allowance integer;
    hour_start timestamptz := date_trunc('hour',statement_timestamp(),'UTC');
    state record;
BEGIN
    SELECT s.customer_id, limits.hourly_limit INTO owner_id, allowance
    FROM stalwart_accounts mailbox
    JOIN mail_domains d ON d.domain=split_part(mailbox.name,'@',2)
    JOIN subscriptions s ON s.id=d.subscription_id
    JOIN customers c ON c.id=s.customer_id
    JOIN mail_sending_limits limits ON limits.customer_id=c.id
    WHERE mailbox.name=lower(login_address) AND s.status='active' AND c.status='active'
      AND d.enabled AND NOT nakpanel_subscription_ending(s.id);
    IF NOT FOUND OR allowance IS NULL OR allowance < 1 THEN
        RETURN false;
    END IF;

    INSERT INTO mail_sending(customer_id,window_start) VALUES(owner_id,hour_start)
    ON CONFLICT(customer_id) DO NOTHING;
    SELECT * INTO STRICT state FROM mail_sending WHERE customer_id=owner_id FOR UPDATE;
    IF state.window_start > hour_start THEN
        RETURN false;
    END IF;
    IF state.window_start < hour_start THEN
        state.accepted := 0;
        state.refused := 0;
    END IF;
    IF state.paused OR state.accepted >= allowance THEN
        UPDATE mail_sending SET window_start=hour_start, accepted=state.accepted, refused=state.refused+1 WHERE customer_id=owner_id;
        RETURN false;
    END IF;
    UPDATE mail_sending SET window_start=hour_start, accepted=state.accepted+1, refused=state.refused WHERE customer_id=owner_id;
    RETURN true;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION nakpanel_reserve_mail_recipient(text) FROM PUBLIC;
-- Pin the migration's own schema ahead of pg_temp, including isolated test schemas.
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('ALTER FUNCTION nakpanel_reserve_mail_recipient(text) SET search_path=pg_catalog,%I,pg_temp',current_schema());
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='stalwart_directory') THEN
        GRANT EXECUTE ON FUNCTION nakpanel_reserve_mail_recipient(text) TO stalwart_directory;
    END IF;
END;
$$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE mail_domains DROP COLUMN dkim_public_record;
DROP FUNCTION nakpanel_reserve_mail_recipient(text);
DROP VIEW mail_sending_status;
DROP VIEW mail_sending_limits;
DROP TABLE mail_sending;
