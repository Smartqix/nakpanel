# Phase 8.7 • Site status API and signed webhooks

Use the read-only site status API from a signed-in panel session. For unattended monitoring, the operator can enable one outbound site webhook per panel installation. Billing credentials, provisioning operations under `/api/v1` and billing webhooks are independent.

## Read one site

`GET /api/workspace/sites/{id}/status` accepts a positive decimal site ID and the existing panel session cookie. Use the site ID displayed in the website URL. No query parameters or Authorization header are accepted. A same-origin example follows.

```js
const response = await fetch('/api/workspace/sites/42/status', {
  credentials: 'same-origin',
  headers: { Accept: 'application/json' }
})
if (!response.ok) throw new Error(`Site status failed (${response.status})`)
const status = await response.json()
console.log(status.domain, status.state, status.tls?.state)
```

Admins can read all sites. Clients can read their own customer’s sites and resellers can read sites belonging to their customers. The panel verifies the viewer’s current role and account, customer, subscription and reseller scope on each read. Non-admin access requires active customer and subscription records and, when applicable, an active reseller and reseller subscription.

A successful response uses JSON and `Cache-Control: no-store`. Example values follow.

```json
{
  "site_id": 42,
  "domain": "example.org",
  "mode": "php",
  "state": "active",
  "desired_state": "active",
  "settings_state": "in_sync",
  "php_version": "8.5",
  "last_successful_check": "2026-12-19T12:00:00Z",
  "tls": {"state":"active","expires_at":"2027-02-18T00:00:00Z","auto_renew":true,"https_redirect":true},
  "deployment": {"active_id":14,"latest_id":15,"latest_state":"failed","created_at":"2026-12-19T11:30:00Z"},
  "backup": {"id":7,"state":"active","created_at":"2026-12-19T03:00:00Z","size_bytes":1048576},
  "mail": {"enabled":true,"effective_enabled":true,"state":"in_sync","mailboxes":5,"enabled_mailboxes":4,"aliases":1},
  "scheduled_tasks": {"total":2,"enabled":2,"configuration_failed":0,"running":0,"last_run_failed":1,"last_run_at":"2026-12-19T10:00:00Z"}
}
```

Only the six top-level keys through `settings_state` are required. Missing sections can indicate insufficient permissions or unavailable records. Interpret a missing section as unknown. Status values describe the panel’s stored inventory and do not trigger live probes.

- PHP version requires PHP mode. The deployment summary covers managed PHP, including the last attempt and the active release ID when available. A failed attempt can leave the previous release active.
- Backup metadata describes the newest site backup. Server backups are excluded.
- Mail counts are scoped to the site’s mail domain. Tasks include only jobs attached to this site. Run counts reflect each task’s most recent run, with timeouts counted as failures.
- Non-admin results respect the effective permissions for each feature. The response excludes commands, addresses of mailbox users, logs, repository references, secrets, archive paths and download links.

| HTTP status | Meaning |
| --- | --- |
| 200 | Current snapshot |
| 400 | Unsupported query parameters |
| 401 | Missing or invalid session, or supplied Authorization header |
| 404 | Invalid ID, missing site or site outside the viewer’s scope |
| 405 | Unsupported method, including mutations |
| 503 | Inventory unavailable, timeout or invalid policy |

## Enable a webhook

The feature is disabled by default. Configure it only for an approved receiver. It can disclose the selected site's domain, service status and counts. No panel login or billing credentials should be shared with the receiver.

1. Obtain the site ID, exact canonical domain and **client login user ID**. The customer and subscription IDs are separate identifiers.
2. Generate a fresh 32-byte random key with a trusted secret manager and share it privately with the receiver. Store the following JSON outside Git, for example in `/etc/nakpanel/site-webhook.json`. Replace the placeholder with the key’s 64 hexadecimal characters. Use a regular file owned by the panel service user `nakpanel`, mode `0600`, in an operator-controlled directory.
3. Add `NAKPANEL_SITE_WEBHOOK_FILE=/etc/nakpanel/site-webhook.json` to `/etc/nakpanel/panel.env` and restart `nakpanel.service` after applying the migration. Unset the variable and restart to disable delivery.

```json
{
  "url": "https://monitor.example.org/nakpanel/events",
  "secret_hex": "<64 hexadecimal characters>",
  "client_user_id": 17,
  "site_id": 42,
  "domain": "example.org"
}
```

Use an HTTPS DNS hostname on the default port, with no explicit port, credentials, query, fragment or tokens in the path. The worker refuses redirects, bypasses proxies, rejects DNS answers containing private or reserved addresses and connects to a validated IP with hostname verification. Restrict network egress to your approved receiver as an additional boundary.

## Verify and acknowledge a POST

The body is the permitted client snapshot with the periodic `last_successful_check` timestamp omitted. The three headers below authenticate the **original bytes**. Do not parse and re-serialize the body before verification.

| Header | Value |
| --- | --- |
| `X-Nakpanel-Timestamp` | Unix seconds |
| `X-Nakpanel-Delivery` | Opaque ID, stable on retries |
| `X-Nakpanel-Signature` | `sha256=` followed by the lowercase hex HMAC-SHA256 |

Example receiver verification in Python uses the same key from a private secret store.

```python
import hashlib
import hmac
import time

def verified(headers, raw_body, secret_hex):
    timestamp = headers.get("X-Nakpanel-Timestamp", "")
    delivery = headers.get("X-Nakpanel-Delivery", "")
    signed = headers.get("X-Nakpanel-Signature", "")
    if not (timestamp.isascii() and timestamp.isdecimal() and len(timestamp) <= 12):
        return False
    if abs(time.time() - int(timestamp)) > 300 or not delivery.isascii() or not delivery:
        return False
    prefix = f"{timestamp}.{delivery}.".encode("ascii")
    digest = hmac.new(bytes.fromhex(secret_hex), prefix + raw_body, hashlib.sha256)
    return signed.isascii() and hmac.compare_digest("sha256=" + digest.hexdigest(), signed)
```

Reject stale, malformed or invalid signatures. After verification, check the expected site ID and domain. Deduplicate by delivery ID in persistent storage. Return a 2xx response within eight seconds once the request is durably accepted, including when the ID was already processed.

## Delivery behavior

River checks the configuration on startup and once per minute. Each attempt reloads the file and rechecks the client’s current access and domain. Invalid configuration fails closed. A renamed or inaccessible site produces no notification. To rotate a key, stage the new key at the receiver, replace the protected file atomically and retire the old key once in-flight requests have ended. Rotation alone does not force a resend.

The worker sends the first snapshot, then only changes. It coalesces intermediate states. This feed cannot reconstruct a complete event history or guarantee a final deletion notification. Timeouts, redirects and non-2xx responses retry on subsequent checks with delays of 1, 2, 4, 8, 16 and then 32 minutes. A changed snapshot supersedes a pending retry. Receivers must tolerate duplicates after a lost acknowledgement.

Operators can check River jobs of kind `notify_site_status` and inspect receipts locally. A delivery lease expires after one minute. Receipts store identifiers, digests and retry state. They contain no URLs, body, signing keys or receiver response text.

```sql
SELECT site_id, user_id, state, failures, next_attempt_at, updated_at
FROM site_webhook_delivery
ORDER BY updated_at DESC;
```

## Local verification

Supply `NAKPANEL_REMOVAL_TEST_DSN` for a disposable local PostgreSQL database using the repository’s removaldb test fixture conventions. The HTTP transport in the delivery tests is in memory. No external webhook endpoint is contacted.

```sh
go test -count=1 -run '^(TestSiteStatus|TestSiteWebhook)' ./internal/control/http ./internal/control/workspace ./internal/control/sitehook
```
