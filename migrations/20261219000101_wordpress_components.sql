-- +goose Up
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_kind_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_kind_check
    CHECK (kind IN ('install','discover','refresh','update','verify','harden','maintenance',
                    'password_reset','settings','detach','uninstall','add_component','activate','deactivate','repair_core'));

-- +goose Down
-- Preserve operation history. Downgrade only before using the new actions.
ALTER TABLE wordpress_operations DROP CONSTRAINT wordpress_operations_kind_check;
ALTER TABLE wordpress_operations ADD CONSTRAINT wordpress_operations_kind_check
    CHECK (kind IN ('install','discover','refresh','update','verify','harden','maintenance',
                    'password_reset','settings','detach','uninstall'));
