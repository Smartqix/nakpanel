-- +goose Up
ALTER TABLE login_attempts DROP CONSTRAINT login_attempts_stage_check;
ALTER TABLE login_attempts ADD CONSTRAINT login_attempts_stage_check
    CHECK (stage IN ('password', 'totp', 'recovery', 'passkey'));

-- New sessions (including SSO) are not explicit password confirmations.
ALTER TABLE sessions ADD COLUMN password_confirmed_at TIMESTAMPTZ;

CREATE TABLE passkey_accounts (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    handle BYTEA UNIQUE NOT NULL CHECK (octet_length(handle) = 32)
);

CREATE TABLE passkeys (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES passkey_accounts(user_id) ON DELETE CASCADE,
    credential_id BYTEA UNIQUE NOT NULL CHECK (octet_length(credential_id) BETWEEN 1 AND 1023),
    credential JSONB NOT NULL,
    label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    used_at TIMESTAMPTZ
);
CREATE INDEX passkeys_user_idx ON passkeys(user_id);

-- One outstanding ceremony per sign-in browser or authenticated session.
CREATE TABLE passkey_ceremonies (
    binding TEXT PRIMARY KEY,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    label TEXT NOT NULL DEFAULT '',
    data JSONB NOT NULL,
    address TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT now() + interval '2 minutes'
);
CREATE INDEX passkey_ceremonies_expiry_idx ON passkey_ceremonies(expires_at);
CREATE INDEX passkey_ceremonies_address_idx ON passkey_ceremonies(address);

-- +goose Down
DROP TABLE passkey_ceremonies;
DROP TABLE passkeys;
DROP TABLE passkey_accounts;
ALTER TABLE sessions DROP COLUMN password_confirmed_at;
DELETE FROM login_attempts WHERE stage='passkey';
ALTER TABLE login_attempts DROP CONSTRAINT login_attempts_stage_check;
ALTER TABLE login_attempts ADD CONSTRAINT login_attempts_stage_check
    CHECK (stage IN ('password', 'totp', 'recovery'));
