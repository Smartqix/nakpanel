-- name: CreateUser :one
INSERT INTO users (
    email,
    password_hash,
    role
) VALUES (
    $1,
    $2,
    $3
)
RETURNING id, email, password_hash, role, created_at, updated_at, login_disabled;

-- name: GetUser :one
SELECT id, email, password_hash, role, created_at, updated_at, login_disabled
FROM users
WHERE id = $1;

-- name: ListUsers :many
SELECT id, email, password_hash, role, created_at, updated_at, login_disabled
FROM users
ORDER BY id;

-- name: FindUserByEmail :one
SELECT users.id, users.email, users.password_hash, users.role, users.created_at, users.updated_at, users.login_disabled
FROM users
WHERE lower(users.email) = lower($1)
  AND users.login_disabled = false
  AND (
    role = 'admin'
    OR (role = 'client' AND EXISTS (SELECT 1 FROM customers WHERE customers.login_user_id = users.id AND customers.status = 'active'))
    OR (role = 'reseller' AND EXISTS (
      SELECT 1 FROM reseller_accounts r JOIN reseller_subscriptions rs ON rs.reseller_id=r.id
      WHERE r.login_user_id=users.id AND r.status='active' AND rs.status='active'
    ))
  );

-- name: CreateSession :exec
INSERT INTO sessions (
    token_hash,
    user_id,
    expires_at,
    ip_address,
    user_agent
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5
)
ON CONFLICT (token_hash) DO UPDATE
SET
    user_id = EXCLUDED.user_id,
    expires_at = EXCLUDED.expires_at,
    ip_address = EXCLUDED.ip_address,
    user_agent = EXCLUDED.user_agent,
    created_at = now(),
    authenticated_at = now(),
    password_confirmed_at = NULL,
    last_seen_at = now(),
    revoked_at = NULL,
    revoked_reason = '';

-- name: GetSessionUser :one
SELECT users.id, users.email, users.role, sessions.authenticated_at, sessions.last_seen_at,
  COALESCE(brand.panel_brand, '')::text AS panel_brand,
  COALESCE(brand.panel_theme, 'default')::text AS panel_theme
FROM sessions
INNER JOIN users ON users.id = sessions.user_id
LEFT JOIN LATERAL (
    SELECT r.panel_brand, r.panel_theme
    FROM reseller_accounts r
    WHERE r.status='active'
      AND EXISTS (SELECT 1 FROM reseller_subscriptions rs WHERE rs.reseller_id=r.id AND rs.status='active')
      AND (
        (users.role='reseller' AND r.login_user_id=users.id)
        OR (users.role='client' AND r.id=(SELECT MIN(c.reseller_id) FROM customers c
            WHERE c.login_user_id=users.id AND c.status='active'
            HAVING COUNT(*)=1))
      )
    LIMIT 1
) brand ON TRUE
WHERE sessions.token_hash = $1
  AND sessions.expires_at > $2
  AND sessions.revoked_at IS NULL
  AND users.login_disabled = false
  AND (
    users.role = 'admin'
    OR (users.role = 'client' AND EXISTS (SELECT 1 FROM customers WHERE customers.login_user_id = users.id AND customers.status = 'active'))
    OR (users.role = 'reseller' AND EXISTS (
      SELECT 1 FROM reseller_accounts r JOIN reseller_subscriptions rs ON rs.reseller_id=r.id
      WHERE r.login_user_id=users.id AND r.status='active' AND rs.status='active'
    ))
  );

-- name: MarkSessionReauthenticated :execrows
UPDATE sessions
SET authenticated_at = now(),
    password_confirmed_at = now(),
    last_seen_at = now()
WHERE token_hash = $1
  AND expires_at > now()
  AND revoked_at IS NULL;

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = $1;
