-- +goose Up
-- A subscription that is being deleted refuses every other change until its
-- websites, databases, mail and backups are gone from the server.
ALTER TABLE subscriptions ADD COLUMN deletion_requested_at TIMESTAMPTZ;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_assert_account_mutable(subscription_id_value BIGINT)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    provisioning_state_value TEXT;
BEGIN
    IF subscription_id_value IS NULL THEN
        RETURN;
    END IF;

    PERFORM pg_advisory_xact_lock(
        hashtextextended('nakpanel:subscription:' || subscription_id_value::TEXT, 0)
    );
    SELECT provisioning_state INTO provisioning_state_value
    FROM billing_accounts
    WHERE subscription_id=subscription_id_value
    FOR SHARE;

    IF provisioning_state_value IN ('terminating','terminated') THEN
        RAISE EXCEPTION USING
            ERRCODE = '55000',
            MESSAGE = 'billing account teardown has started';
    END IF;

    PERFORM 1 FROM subscriptions WHERE id=subscription_id_value AND deletion_requested_at IS NOT NULL;
    IF FOUND THEN
        RAISE EXCEPTION USING
            ERRCODE = '55000',
            MESSAGE = 'subscription deletion has started';
    END IF;
END;
$$;
-- +goose StatementEnd

-- Jobs that cover every subscription skip the ones that are going away. A write
-- to one of them is refused, and that must not stop the work for the others.
CREATE FUNCTION nakpanel_subscription_ending(subscription_id_value BIGINT) RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS(SELECT 1 FROM subscriptions WHERE id=subscription_id_value AND deletion_requested_at IS NOT NULL)
        OR EXISTS(SELECT 1 FROM billing_accounts WHERE subscription_id=subscription_id_value AND provisioning_state IN ('terminating','terminated'))
$$;

-- The teardown erases the mailbox on the mail server first, rules included, so
-- the rules no longer reserve the address.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_mail_rules_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('nakpanel.account_teardown', true)='on' THEN
        IF TG_OP='DELETE' THEN RETURN OLD; END IF;
        RETURN NEW;
    END IF;
    IF TG_TABLE_NAME='mail_domains' THEN
        IF (NEW.delete_requested OR NEW.domain<>OLD.domain OR NEW.subscription_id<>OLD.subscription_id)
           AND EXISTS(SELECT 1 FROM mailboxes WHERE mail_domain_id=OLD.id AND (autoresponder - 'revision') <> '{}'::jsonb)
        THEN RAISE EXCEPTION 'Clear mailbox rules before removing or moving a mail domain'; END IF;
    ELSIF (OLD.autoresponder - 'revision') <> '{}'::jsonb THEN
        IF TG_OP='DELETE' OR NEW.local_part<>OLD.local_part OR NEW.mail_domain_id<>OLD.mail_domain_id
        THEN RAISE EXCEPTION 'Clear mailbox rules before removing or renaming a mailbox'; END IF;
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_mail_rules_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME='mail_domains' THEN
        IF (NEW.delete_requested OR NEW.domain<>OLD.domain OR NEW.subscription_id<>OLD.subscription_id)
           AND EXISTS(SELECT 1 FROM mailboxes WHERE mail_domain_id=OLD.id AND (autoresponder - 'revision') <> '{}'::jsonb)
        THEN RAISE EXCEPTION 'Clear mailbox rules before removing or moving a mail domain'; END IF;
    ELSIF (OLD.autoresponder - 'revision') <> '{}'::jsonb THEN
        IF TG_OP='DELETE' OR NEW.local_part<>OLD.local_part OR NEW.mail_domain_id<>OLD.mail_domain_id
        THEN RAISE EXCEPTION 'Clear mailbox rules before removing or renaming a mailbox'; END IF;
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
DROP FUNCTION nakpanel_subscription_ending(BIGINT);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nakpanel_assert_account_mutable(subscription_id_value BIGINT)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    provisioning_state_value TEXT;
BEGIN
    IF subscription_id_value IS NULL THEN
        RETURN;
    END IF;

    PERFORM pg_advisory_xact_lock(
        hashtextextended('nakpanel:subscription:' || subscription_id_value::TEXT, 0)
    );
    SELECT provisioning_state INTO provisioning_state_value
    FROM billing_accounts
    WHERE subscription_id=subscription_id_value
    FOR SHARE;

    IF provisioning_state_value IN ('terminating','terminated') THEN
        RAISE EXCEPTION USING
            ERRCODE = '55000',
            MESSAGE = 'billing account teardown has started';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE subscriptions DROP COLUMN deletion_requested_at;
