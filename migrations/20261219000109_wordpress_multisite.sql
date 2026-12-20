-- +goose Up
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_kind_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_kind_check
    CHECK (kind IN ('install','discover','refresh','update','verify','harden','maintenance',
                    'password_reset','settings','detach','uninstall','add_component','activate','deactivate','repair_core',
                    'archive_subsite','unarchive_subsite'));
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_target_type_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_target_type_check
    CHECK (target_type IN ('','core','plugin','theme','all','subsite'));
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_subsite_check
    CHECK ((kind IN ('archive_subsite','unarchive_subsite')) = (target_type='subsite'));

-- +goose Down
-- Retain the audit trail. A downgrade fails once a subsite operation exists.
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_subsite_check;
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_target_type_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_target_type_check
    CHECK (target_type IN ('','core','plugin','theme','all'));
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_kind_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_kind_check
    CHECK (kind IN ('install','discover','refresh','update','verify','harden','maintenance',
                    'password_reset','settings','detach','uninstall','add_component','activate','deactivate','repair_core'));
