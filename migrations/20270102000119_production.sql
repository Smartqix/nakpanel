-- +goose Up
CREATE TABLE mail_recipient_usage (
  domain_id bigint NOT NULL REFERENCES mail_domains(id) ON DELETE CASCADE,
  local_part text NOT NULL,
  window_start timestamptz NOT NULL,
  accepted integer NOT NULL CHECK (accepted >= 0),
  PRIMARY KEY(domain_id,local_part)
);
-- Empty local part counts the domain. Serialize all three checks on the
-- customer's existing lock. Count uncapped submissions too, so changing a
-- plan cannot reset a sender's usage partway through an hour.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_reserve_mail_recipient(login_address text) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    domain_id_value bigint;
    domain_max integer;
    mailbox_max integer;
    sender text := lower(split_part(login_address,'@',1));
    owner_id bigint;
    allowance integer;
    hour_start timestamptz := date_trunc('hour',statement_timestamp(),'UTC');
    state record;
BEGIN
    SELECT s.customer_id, limits.hourly_limit,d.id,
        coalesce((o.policy_patch#>>'{mail,domain_recipients_per_hour}')::integer,
                 (e.hosting_policy#>>'{mail,domain_recipients_per_hour}')::integer,0),
        coalesce((o.policy_patch#>>'{mail,mailbox_recipients_per_hour}')::integer,
                 (e.hosting_policy#>>'{mail,mailbox_recipients_per_hour}')::integer,0)
    INTO owner_id, allowance, domain_id_value, domain_max, mailbox_max
    FROM stalwart_accounts mailbox
    JOIN mail_domains d ON d.domain=split_part(mailbox.name,'@',2)
    JOIN subscriptions s ON s.id=d.subscription_id
    JOIN subscription_entitlements e ON e.subscription_id=s.id
    LEFT JOIN subscription_policy_overrides o ON o.subscription_id=s.id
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
    IF state.paused OR state.accepted >= allowance OR sender='' OR EXISTS (
        SELECT FROM mail_recipient_usage u
        WHERE u.domain_id=domain_id_value AND u.window_start>=hour_start
          AND ((u.local_part='' AND domain_max<>0 AND u.accepted>=domain_max)
            OR (u.local_part=sender AND mailbox_max<>0 AND u.accepted>=mailbox_max))
    ) THEN
        UPDATE mail_sending SET window_start=hour_start, accepted=state.accepted, refused=state.refused+1 WHERE customer_id=owner_id;
        RETURN false;
    END IF;
    INSERT INTO mail_recipient_usage AS u(domain_id,local_part,window_start,accepted)
    VALUES(domain_id_value,'',hour_start,1),(domain_id_value,sender,hour_start,1)
    ON CONFLICT(domain_id,local_part) DO UPDATE
    SET accepted=CASE WHEN u.window_start=hour_start THEN u.accepted+1 ELSE 1 END,
        window_start=hour_start;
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

CREATE TABLE production_checks (
    name text PRIMARY KEY,
    result boolean NOT NULL,
    checked_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    reference text NOT NULL,
    actor text NOT NULL
);
CREATE TABLE production_feed(id boolean PRIMARY KEY CHECK(id), published timestamptz NOT NULL);
CREATE TABLE production_advisories(
 kind text NOT NULL,slug text NOT NULL,version text NOT NULL,reference text NOT NULL,
 severity text NOT NULL CHECK(severity IN ('low','medium','high','critical')),
 PRIMARY KEY(kind,slug,version,reference)
);
CREATE TABLE production_staging(
 copy_id bigint NOT NULL REFERENCES staging_operations(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('plugin','theme')),slug text NOT NULL,version text NOT NULL,
 actor text NOT NULL,reference text NOT NULL,result boolean NOT NULL,
 checked_at timestamptz NOT NULL,starts_at timestamptz NOT NULL,
 PRIMARY KEY(copy_id,kind,slug,version)
);
CREATE INDEX production_staging_source ON staging_operations(source_site_id,id DESC);
-- +goose Down
DROP INDEX production_staging_source;
DROP TABLE production_staging;
DROP TABLE production_advisories,production_feed;
DROP TABLE production_checks;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_reserve_mail_recipient(login_address text) RETURNS boolean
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

DROP TABLE mail_recipient_usage;
