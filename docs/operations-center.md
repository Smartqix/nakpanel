# Activity, notifications and recovery

Activity provides Issues, Tasks, History and a personal Notifications inbox.
Every request uses current ownership and role; support and subscription views
keep their resource scope. Reading is personal. Acknowledgement records that
someone is looking; it never resolves an issue. Original failed attempts remain
in history after a retry or verified recovery. Global task results show manual
completions, cancellations, failures and verified recovery, including results
received after a hidden tab reconnects. Routine successful reconciliation stays
quiet. Navigation retains the consumed cursor within the current user/resource
scope; changing scope clears the old result surface.

The bell opens a compact preview of at most five notifications. All/Unread in
the preview is independent of the inbox search and pagination. View all
notifications opens Activity's full inbox, which supports search over the safe
published title, message and resource, date groups and Show more pagination.
The unread badge caps its visual count at 99+ while retaining the exact count
for assistive technology.
After Show more, the loaded inbox window continues refreshing through the same
poller. Pagination is cancelled and fenced by mount, identity and owning view so
late results cannot populate a different scope.

Opening a notification marks its personal receipt read only after authorized
details load successfully. Linked issues/tasks retain their existing detail
workflow; standalone notices open a read-only message dialog. This never
acknowledges or resolves an issue. Closing before details load leaves it unread.
Failed receipt changes stay visible with Retry; other viewers keep their own
state. Archive hides your receipt from the inbox, not the issue, task or hosted
resource. Mark all read refreshes the authoritative count so a new concurrent
notification is not incorrectly marked read in the interface.

Notification GET requests recheck current role, ownership and optional resource
scope. They create no receipts. Archived messages remain readable only while
currently authorized. Unknown notification kinds receive a safe fallback
summary; neither detail nor search exposes their raw stored message. No new
notification producers, email rules, retention or schema are added by the
compact interface.

Rows retain their DOM identity, scroll position and focused action while the
single Operations poller refreshes. Dialogs support Escape, focus trapping and
restoration to a visible opener or the bell. Menus close before their preview.
Mobile notification actions have 44px minimum targets, and domain pages retain
topbar notification access. Connection loss retains last-known rows; expired
sessions have distinct sign-in guidance.

The first automatic recovery action is backup retry. Its preflight checks current
ownership, permissions, quota, conflicting work, agent reachability, Ubuntu 26.04
and a minimum free-space reserve. It does not promise the backup will fit or that
the destination is writable. The worker reloads current intent before execution.
Issue details link directly to the relevant current resource settings. Customer
support links keep their customer context. Removed resources have an unavailable
settings state, and each destination checks current access again.
Restores have no generic retry.

The current issue count and list exclude sites that were removed or whose
subscription was cancelled. Choose **All including past issues** under
**Activity → Issues** to inspect retained incidents within your access scope.
Their recovery state stays unchanged. Reactivating a subscription brings its
outstanding issues back into the current list. Scheduled site verification
waits until the site and its subscription are active.

Scheduled observation checks certificates within 14 days of expiry and overdue
backup protection, with UTC schedule evaluation and 30 minutes of grace. A
current independent probe must verify recovery. Queue completion, metadata,
reading or acknowledgement cannot do so. Verifier receipts state their limits:
archive checksum/size is not a restore rehearsal; local TLS is not public DNS;
local mail/webmail readiness is not verified external delivery. All hosting
PHP 8.3/8.4/8.5 requirements remain in place on Ubuntu 26.04.

## Email policy and preferences

Notification email is off by default at both server and personal levels. In
Activity → Notification preferences, an administrator enables the server policy;
each user chooses Off, Immediate or Daily digest. Critical and security notices
always remain available in app. Preferences never backfill old email.

The operator configures `NAKPANEL_SMTP_HOST`, `NAKPANEL_SMTP_FROM` and the existing
SMTP port/TLS/credential settings privately. SMTP passwords are never returned
by the preferences API. Server backup destination notification addresses select
registered, authorized administrators who have opted into email; an arbitrary
unscoped address does not receive an alert. Security notices follow the current
account audience; the old standalone security `--alert-email` override is removed.

Daily digests close at 00:00 UTC and are sent on the following delivery tick.
Events are deduplicated per user. Immediately before transmission, delivery
rechecks current role, ownership, address, preferences and server policy. Identity
rows remain locked during the bounded SMTP call so a concurrent transfer cannot
race this final authorization. Digests summarize up to 50 updates and explicitly
count additional authorized updates available in Activity.

**Accepted by SMTP** means the configured server accepted the message. Recipient
inbox arrival is not established. A transient or uncertain send can be retried;
SMTP does not provide exactly-once delivery. Each batch has at most eight tries,
with increasing delays. Stored failures contain safe codes, not raw transport
errors or credentials. Delivery failure creates one private in-app incident;
that incident and its recovery never generate further email. Later SMTP
acceptance verifies only the delivery incident, never the underlying hosting issue.

## Development schema and release validation

This is the current development design. The schema replaces address-only email
delivery records with scoped user batches; it does not migrate historical email
receipts. Development databases and fixtures may be recreated. Detailed history
is retained; the earlier 30/90-day retention proposal is not an active deletion
policy. No automatic pruning is enabled by this change.

Run operations PostgreSQL tests only against a dedicated loopback database whose
name starts with `nakpanel_operations_`, using `NAKPANEL_OPERATIONS_TEST_DSN`.
Fixtures create private schemas. No hosted server is launched by these tests.
`NAKPANEL_OPERATIONS_UI_PREVIEW=1 go test ./internal/control/web -run
'^TestOperationsBrowserPreview$' -v` starts a loopback-only fictional UI fixture
for visual checks; it never contacts an agent or sends external mail.

Hosted Ubuntu 26.04 acceptance, external mail, a PR, merge and deployment require
separate authorization. Local results do not establish hosted acceptance.

The owner authorized focused hosted Operations acceptance on 2026-10-23. It
passed on Ubuntu 26.04 with PHP 8.3/8.4/8.5 at `40a3faf`; see the
[hosted evidence report](verification/2026-10-23-operations-hosted.md). That result
does not authorize PR creation, required PR CI, merge, external mail or deployment.

## Local browser acceptance

The opt-in `TestOperationsBrowserPreview` fixture uses fictional data and does
not access PostgreSQL, the agent or external recipients. Start it with instant
navigation enabled for the fragment and draft-preservation checks.

```sh
NAKPANEL_OPERATIONS_UI_PREVIEW=1 NAKPANEL_OPERATIONS_UI_NAVIGATION=1 \
  go test ./internal/control/web -run '^TestOperationsBrowserPreview$' -count=1 -v
```

Run the browser checks
with `NP_OPERATIONS_PREVIEW_URL` pointing to its printed loopback URL,
`NP_PLAYWRIGHT_MODULE` pointing to an installed Playwright module and
`NP_CHROME_BINARY` pointing to Chrome.

```sh
node internal/control/web/operations_browser_acceptance.cjs
node internal/control/web/operations_fragment_acceptance.cjs
```

The streaming check sends twelve results to the notification stack, scrolls
to both ends on desktop and mobile and changes customer scope. The polling
checks simulate a missing toast script and verify the fallback list, cursor
continuity, replay deduplication, scope clearing, delayed preference loading and
mobile overflow. Backend authorization, transaction and delivery checks use
separate PostgreSQL/River/SMTP fixtures.

The focused UX regression script uses the same loopback preview and browser
environment variables described above:

```sh
node internal/control/web/operations_ux_acceptance.cjs
```

The compact-notification implementation was exercised in two manual local
browser passes using the approved computer-use browser, not by running the
Playwright script externally. See the
[28 October local evidence](verification/2026-10-28-compact-notifications.md)
for exact coverage, screenshots and the native-zoom limitation.
