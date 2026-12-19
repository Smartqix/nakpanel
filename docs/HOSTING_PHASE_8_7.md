# Phase 8.7 • Website REST API and signed webhooks

Open **Websites → your domain → API & webhooks** or search for the domain and “api” in the command palette. The same tool is available under **Domain tools** on mobile. The page at `/sites/{id}/api` lists the available JSON responses. It includes a request guide and delivery controls for administrators. Exit support view before inspecting the API.

This API uses the signed-in panel session and the current site permissions. Use signed webhooks for unattended monitoring. Credentials and operations under the billing API at `/api/v1` are independent.

## Site resources

Use the same origin and the base path `/api/workspace/sites/{id}/`. Supply the positive decimal website ID from the domain URL. Omit query parameters and the Authorization header. Reads return private, non-cacheable JSON. A feature outside the viewer’s scope returns 404.

| Method | Suffix | Result |
| --- | --- | --- |
| GET | `status` | Site snapshot with permitted service summaries |
| GET | `mail` | `mail` summary and `mailboxes` with ID, enabled status and `quota_mb` |
| GET | `cron` | `scheduled_tasks` counts and `cron` entries with ID, kind, enabled status, schedule, timezone, state and optional `last_run_state` and `last_run_at` |
| GET | `backups` | `backups` with ID, state, `created_at` and `size_bytes` |
| GET | `limits` | Effective policy ceilings under `limits` |
| POST | `backups` | Request a site backup with explicit domain confirmation |
| GET | `webhook` | Administrator only. Read settings, delivery state and retry time for an approved binding |
| POST | `webhook` | Administrator only. Save settings, request a new snapshot or pause delivery |

Mail, cron, backup and limits responses include `site_id`, `domain` and `truncated`. Lists contain at most 50 entries, newest ID first for mailboxes and tasks, newest creation time first for backups. When `truncated` is true, use the corresponding panel tool for older records. Summary counts cover all records. The mail state `not_configured` means there is no matching mail domain. An empty list means there are no matching records. Subscription-only tasks and server backups are excluded.

Limits report `disk_mb`, `traffic_mb`, `cpu_percent`, `memory_mb`, `max_processes` and, if visible, `max_mailboxes`, `max_mail_aliases`, `max_scheduled_tasks`, `max_backups` and `backup_storage_mb`. A value of -1 means unlimited and 0 disables a resource. These are policy ceilings. Other domains can share the subscription quota.

## Read one site

A same-origin example follows.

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
| 200 | Read or settings save succeeded |
| 202 | Backup queued |
| 400 | Unsupported parameters or malformed JSON |
| 401 | Missing or invalid session, or supplied Authorization header |
| 403 | Invalid origin or CSRF check |
| 404 | Invalid ID, missing site or site outside the viewer’s scope |
| 405 | Unsupported method for this resource |
| 409 | Stale settings, inactive site, domain mismatch or quota conflict |
| 503 | Inventory unavailable, timeout or invalid policy |

## Submit changes

Send a JSON object of at most 4096 bytes and the CSRF token from the current panel page. The following helper performs no mutation until called.

```js
async function sitePost(id, resource, body) {
  const response = await fetch(`/api/workspace/sites/${id}/${resource}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: {
      'Accept': 'application/json',
      'Content-Type': 'application/json',
      'X-Nakpanel-CSRF': document.querySelector('meta[name="nakpanel-csrf"]').content
    },
    body: JSON.stringify(body)
  })
  if (!response.ok) throw new Error(`Request failed (${response.status})`)
  return response.json()
}
```

Calling `await sitePost(42, 'backups', {confirm_domain: 'example.org'})` requests a real backup. The service resolves the subscription and owner, checks access and quota, verifies the active site ID under lock and uses the panel’s normal backup job. This includes subscription databases per the hosting backup policy. A 202 response contains `site_id` and `backup_id`. Check `GET /backups` before retrying an uncertain request. Creation consumes quota and repeated requests can create additional archives. The API does not expose download, restore or delete actions.

## Enable a webhook

The feature is disabled by default. Approve up to four distinct sites in one file, with one receiver per site. Configure it only for an approved receiver. It can disclose the selected site's domain, service status and counts. No panel login or billing credentials should be shared with the receiver.

1. Obtain the site ID, exact canonical domain and **client login user ID**. The customer and subscription IDs are separate identifiers.
2. Generate a fresh 32-byte random key with a trusted secret manager and share it privately with the receiver. Store the following JSON outside Git, for example in `/etc/nakpanel/site-webhook.json`. Replace the placeholder with the key’s 64 hexadecimal characters. Use a regular file owned by the panel service user `nakpanel`, mode `0600`, in an operator-controlled directory.
3. Add `NAKPANEL_SITE_WEBHOOK_FILE=/etc/nakpanel/site-webhook.json` to `/etc/nakpanel/panel.env` and restart `nakpanel.service` after applying the migration. Unset the variable and restart to disable delivery.
4. Sign in as an administrator, open **API & webhooks**, verify the receiver hostname and choose optional sections. Select **Enable delivery** and save. Refresh the page after the next minute check for delivery status.

```json
[{
  "url": "https://monitor.example.org/nakpanel/events",
  "secret_hex": "<64 hexadecimal characters>",
  "client_user_id": 17,
  "site_id": 42,
  "domain": "example.org"
}]
```

Use an HTTPS DNS hostname on the default port, with no explicit port, credentials, query, fragment or tokens in the path. The worker refuses redirects, bypasses proxies, rejects DNS answers containing private or reserved addresses and connects to a validated IP with hostname verification. Restrict network egress to your approved receiver as an additional boundary.

The receiver file is limited to 8192 bytes. Duplicate sites, invalid entries or unknown fields disable the whole list. The panel never returns signing keys, receiver paths or response bodies. A new site, client, domain or receiver URL starts paused. Restoring an earlier binding restores its saved preferences.

### Delivery controls

`GET /webhook` returns `receiver_host`, `state` (paused, pending, delivering, failed or sent), `failures`, optional `last_attempt_at` and `next_attempt_at`, and four writable fields. To request a new snapshot as administrator, fetch current preferences and submit just the four fields.

```js
const response = await fetch('/api/workspace/sites/42/webhook')
if (!response.ok) throw new Error(`Settings unavailable (${response.status})`)
const {binding, revision} = await response.json()
await sitePost(42, 'webhook', {
  binding, revision, enabled: true, topics: ['tls', 'backup']
})
```

A save returns `{"saved":true}`, resets the previous receipt and records a `site.webhook_saved` audit event. A stale revision or changed receiver requires a fresh GET and review. Every enabled save requests a fresh snapshot. Set `enabled` to false to pause future sends. A request already in flight can finish. Topics are optional sections drawn from `tls`, `deployment`, `backup`, `mail` and `scheduled_tasks`. An empty array sends only the client-visible core fields, including domain, hosting state and PHP version where allowed.

## Verify and acknowledge a POST

The body is the selected portion of the permitted client snapshot with the periodic `last_successful_check` timestamp omitted. The three headers below authenticate the **original bytes**. Do not parse and re-serialize the body before verification.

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

River checks the configuration on startup and once per minute. Each tick reloads the file. Each enabled delivery rechecks the client’s current access and domain. Invalid configuration fails closed. A renamed or inaccessible site produces no notification. To rotate a key, stage the new key at the receiver, replace the protected file atomically and retire the old key once in-flight requests have ended. Rotation alone does not force a resend.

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
go test -count=1 -run '^(TestSiteAPI|TestSiteStatus|TestSiteWebhook)' ./internal/control/http ./internal/control/workspace ./internal/control/sitehook
```

The receiver test exercises real HTTPS on loopback with an ephemeral CA. It checks invalid signatures, stale timestamps, wrong sites, excess data, deliberate failure and successful retry.

```sh
python3 -B deploy/multipass/site_api_guest_verify_test.py
```

## Disposable Ubuntu guest check

Run only on an authorized, idle Ubuntu 26.04 qualification guest after phase30 and phase34. The verifier restarts the panel twice. **The panel is reachable only inside its private network namespace for about two to four minutes.** Keep the guest agent and PostgreSQL on their normal Unix sockets. Use the default bootstrap certificate at `/var/lib/nakpanel/tls/panel.crt` and port 7443. An installed site webhook configuration blocks the check.

From the host in GNU Bash 5+, point the two variables at the qualification run’s private environment file and an existing private admin curl cookie jar. The command uses the local verifier source. The cookie travels only over stdin.

```bash
set -euo pipefail
source "$RUN_ENV"
source deploy/multipass/common.sh
assert_current_vm_identity </dev/null
multipass exec "$NAKPANEL_MULTIPASS_VM" -- sudo -n timeout 420s python3 -I -c \
  "$(cat deploy/multipass/site-api-guest-verify.py)" --disposable-guest < "$ADMIN_COOKIES"
```

The verifier uses the phase30 classic site for read and backup rejection checks and the latest phase34 client site for delivery. A temporary systemd drop-in isolates the panel, mounts a service-only hosts file and sets a temporary CA. The receiver address is assigned only to loopback after the verifier confirms namespace isolation. No public receiver, DNS setup, guest-wide CA installation or production exceptions are needed. The receiver verifies the original bytes, timestamp, delivery ID, site and allowed fields. It responds 503 once and 204 on the retry. The verifier checks both receipts, pauses the binding, verifies new audit rows and restores the service.

If the verifier is forcibly killed during isolation, inspect the owned guest and remove only its temporary `/run/systemd/system/nakpanel.service.d/90-site-api-guest.conf` drop-in. Run `systemctl daemon-reload` and `systemctl restart nakpanel.service`, then verify panel health. Restrict any cleanup of private fixture files under `/run/site-api-*` to this run.
