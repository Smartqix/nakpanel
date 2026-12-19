-- +goose Up
-- Stalwart keys persistent mailbox data by address. Keep that address reserved
-- until Nakpanel's rules have been removed and the removal verified.
-- +goose StatementBegin
CREATE FUNCTION nakpanel_mail_rules_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER mail_rules_box BEFORE DELETE OR UPDATE OF local_part,mail_domain_id ON mailboxes
FOR EACH ROW EXECUTE FUNCTION nakpanel_mail_rules_guard();
CREATE TRIGGER mail_rules_domain BEFORE UPDATE OF delete_requested,domain,subscription_id ON mail_domains
FOR EACH ROW EXECUTE FUNCTION nakpanel_mail_rules_guard();

-- +goose Down
DROP TRIGGER mail_rules_domain ON mail_domains;
DROP TRIGGER mail_rules_box ON mailboxes;
DROP FUNCTION nakpanel_mail_rules_guard();
