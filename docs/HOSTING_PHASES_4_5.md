# Nakpanel hosting readiness · Phases 4 and 5

12 December 2026 · 29.0.0 development tree · Local checks only

**Hold public hosting.** The implementation and local checks below cover the [original workstreams](HOSTING_READINESS_2026-12-12.md#07--implementation-sequence). Live acceptance remains open for both phases. No server was deployed, no public DNS was changed and no external messages were sent. The development bundles from [Phases 1–3](HOSTING_PHASES_1_3.md) predate this work.

## UI and workflow recheck

The four workflows below passed local checks after fixes. Screenshots show synthetic data from the local panel preview. No customer credentials, live mail accounts or remote backup objects were used.

### 1. Check status and protect the archive key · Passed locally

A failed status request previously left the tables loading and offered key generation. Now the page clears outdated results and offers **Refresh status**. The panel and CLI distinguish an absent key from an unreadable key. PostgreSQL tests cover initial setup, an incorrect keyring, concurrent initialization and rotation.

The key request previously started before the operator answered the dialog. In Chrome, **Cancel** sent zero requests. Confirming sent one, and hiding the test key cleared the displayed text. The mobile dialog now opens at the bottom with a primary action and a separate cancel button.

![Unavailable backup status with a refresh action](../output/phase-4-5/recheck/01-unavailable.png)
![One-time archive key confirmation before submission](../output/phase-4-5/recheck/01-confirm.png)

### 2. Schedule, authorize and verify a backup · Passed locally

**Add remote storage** accepts S3 or SFTP with presets or a custom schedule. A duplicate name can no longer silently replace another schedule through this form. A failed authorization opens the password form and moves focus to it. The operator can return to the same draft, re-enter credentials and retry. The panel clears secrets after submission and does not replay actions on its own.

![SFTP host verification and fingerprint focus](../output/phase-4-5/recheck/02-sftp.png)
![S3 custom schedule and retention](../output/phase-4-5/recheck/02-schedule.png)
![Password focus after authorization expires](../output/phase-4-5/recheck/02-password.png)

**Test** confirms access. **Run now** creates a job. The status follows the job ID so a completed backup no longer leaves a queued message. The table requires verification evidence before labeling an active archive verified.

![Backup summary, destination actions and verified archive](../output/phase-4-5/recheck/02-verified.png)

### 3. Review mail readiness · Passed locally

Mail now distinguishes DNS setup from webmail verification. A pending check explains why the link is unavailable. After verification, **Open webmail** appears beside each eligible mailbox. The browser checked both states without opening the external endpoint.

![Mail service active with DNS and webmail checks pending](../output/phase-4-5/recheck/03-pending.png)
![Verified mailboxes with webmail and app setup actions](../output/phase-4-5/recheck/03-ready.png)

### 4. Investigate DNS for the selected domain · Passed locally

**Review DNS** keeps the selected domain and support scope. Mail and DNS share the cached replication result. The DNS page separates the authoritative serial comparison from the two resolver results. **Check public DNS** requests those results only on demand. The preview supplied simulated answers.

![Authoritative status and separate resolver results for addresses, nameservers, mail and policy records](../output/phase-4-5/recheck/04-dns.png)

### Recheck coverage

- `make generate`, `go test ./...` with disposable PostgreSQL fixtures, `go vet ./...`, `go mod verify` and `git diff --check` passed. All 44 Go packages with tests passed. Hosted tests stayed off.
- Chrome at 390 and 1440 pixels in light and dark themes, plus 1024 in light. The run covered ten simulated schedule saves, HTTP 503 recovery, expired authorization, keyboard opening, focus, invalid fingerprints, credential clearing, domain navigation and 65 existing site views. No page overflow or script errors appeared in those checks.
- The measured mobile controls for confirmation, refresh, authorization, scheduling, testing, running and reviewing DNS met the 44-pixel height target. Password and fingerprint fields show focus. Screen reader announcements, physical touch devices and browser zoom remain unverified.
- The Go race detector passed five focused tests across server administration, HTTP and web rendering. The JavaScript suite passed 347 tests, including confirmation cancellation, repeated clicks and expired authorization.

## Phase 4 · Operations

| Workflow | What changed | Evidence |
| --- | --- | --- |
| Remote backups | Administrators can schedule S3 and SFTP storage, choose retention and mail coverage, test access, run a backup and refresh its verification status. SFTP requires a pinned host key. S3 requires HTTPS outside loopback tests. | [Desktop backup screen](../output/phase-4-5/recheck/02-verified.png) · [Mobile SFTP form](../output/phase-4-5/recheck/02-sftp.png) |
| Backup integrity | Readback checks archive size, entry count, checksum, PostgreSQL catalog and requested mail coverage. Missing tenant dump files and missing RocksDB inventory fail verification. Server archives include Certbot renewal state when present. | [Archive inventory](../internal/backup/coverage.go) · [Transport and corruption tests](../internal/backup/remote_recovery_test.go) |
| Recovery safeguards | Concurrent key initialization produces one winner. Rotation clears old verification evidence. Busy destinations reject changes. Retention protects the newest verified copy even after the age limit and retries interrupted deletion. | [PostgreSQL tests](../internal/control/serveradmin/recovery_health_test.go) |
| Monitoring | The backup sweep checks disk and inode headroom at 10%, queued work more than 15 minutes overdue, missing scheduled backup keys and overdue verification. Repeated incidents are grouped and resolved on recovery. | [Recovery monitor](../internal/control/serveradmin/recovery_health.go) |
| Application updates | The default local PostgreSQL rollback stages a full restore before exchanging database names in one transaction. A failed staged restore preserves the migrated database. Custom connections require manual rollback. | [Installer drill](../deploy/install/recovery_test.go) · [Recovery guide](RECOVERY.md#destinations-and-schedules) |
| Plan enforcement | Concurrent requests competed for the last available domain, database, mailbox and alias slots. Tenant and policy checks ran with disposable schemas. | [Hosting limits](../internal/control/provision/web_delivery_test.go) · [Mail limits](../internal/control/quota/subdomain_mail_limits_test.go) |

### Operator procedure

1. Open **Tools & Settings → Server Backups & Disaster Recovery**. Confirm your administrator password if requested. Generate the archive key once and keep a separate offline copy. Store previous keys for the lifetime of older archives.
2. Add independently administered storage. Confirm the SFTP fingerprint with the storage operator. Keep mail enabled for complete mail recovery and schedule the brief Stalwart pause. Confirm the schedule against server time.
3. Select **Test**, then **Run now**. Refresh until the archive has a verification time. Review mail pause duration, retention and failures. A successful connection alone cannot establish recoverability.
4. Configure notification delivery and prove that a failure reaches an off-host recipient. Arrange separate external probes for website availability, certificate expiry, DNS and panel availability. A stopped server cannot raise its own incident.

### Local recovery evidence

A real PostgreSQL custom dump went through an encrypted, loopback S3-compatible fixture, then into another disposable database. Both tenant records matched. The measured data path took 0.54 seconds in one small fixture run. A separate installer test truncated a dump that still passed the catalog check. The live fixture retained its single current row. Repeating with the valid dump restored 2,000 rows. The installer test replaced operating-system service control and privilege switching with local test functions. These timings do not establish customer recovery objectives.

## Phase 5 · Mail and DNS

**Shared webmail** uses one operator-controlled HTTPS login across entitled domains. Only the matching host serves Roundcube. Other managed HTTP webmail names redirect to the shared root without passing query parameters. An unconfigured endpoint returns 503. The UI requires an active, in-scope domain and a fresh check of the HTTPS page, IMAPS and SMTP STARTTLS. Failed checks hide the link. The check verifies the login form without sending credentials.

1. Follow [Service TLS](SERVICE_TLS.md#domain-webmail-setup). Set the same mail and webmail hostnames in the agent and panel environments. Configure trusted certificates, enable the provider site first and reconfigure each entitled domain.
2. Keep independent domains in separate subscriptions. Create each mailbox, set quotas, configure same-subscription aliases and check signing policy. Review [mail scope](MAIL.md) before offering forwarding or filters.
3. For managed DNS, provision a separate secondary on another network. Configure that server with the primary address. On the primary, allow the secondary's exact transfer address using a /32 or /128. These entries receive explicit notifications. The secondary caches transferred zones under `/var/cache/bind` and denies onward transfers. Configure delegation and check TCP and UDP port 53 separately.
4. In the panel environment, set `NAKPANEL_DNS_PRIMARY_IP` and `NAKPANEL_DNS_SECONDARY_IP` to distinct literal addresses, then restart the panel. This pair applies to all active managed zones. The five-minute monitor compares authoritative SOA serials and the expected local primary serial. Two addresses alone cannot establish network independence.
5. Open **Domains → DNS** to review agreement. **Check public DNS** queries Cloudflare and Google on demand. It shows address, NS and MX answers and reports SPF, DKIM selector nak1 and DMARC observations, duplicates and differences from available managed TXT records. A matching TXT value alone does not prove authenticated delivery.
6. Review **Domains → Mail** to confirm the shared link appears only after verification. Use a test mailbox on each domain. Rehearse initial import, resume and final catch-up, then compare messages, flags, attachments and folder counts before switching MX.

[Verified mail fixture](../output/phase-4-5/recheck/03-ready.png) · [Pending verification](../output/phase-4-5/recheck/03-pending.png) · [Mobile DNS](../output/phase-4-5/recheck/04-dns.png)

## Original implementation checks

| Local check | Outcome |
| --- | --- |
| Generation and full Go suite | `make generate` succeeded. All 44 packages with tests passed with local PostgreSQL fixtures enabled. Optional hosted tests were excluded. |
| Focused concurrency checks | Go race detector passed selected tests across six packages covering backups, DNS, webmail, quotas, provisioning and import. |
| Local protocol tests | Encrypted S3 and SFTP readback, tamper rejection, trusted and untrusted HTTPS, login form detection, expired checks and two UDP DNS responders. Simulated primary failure preserved the secondary observation. Stale, unrelated and non-authoritative answers were rejected or flagged. |
| Browser | Chrome at 390 and 1440 pixels in light and dark mode, plus 1024 in light mode. Tested keyboard opening, fingerprint validation, ten simulated schedule submissions, credential clearing, verified and pending mail states, DNS and the 65 existing site workflow checks. The browser used fixture data and intercepted backup requests. |
| Tooling | 344 JavaScript tests and 18 release tests passed. Go vet, module verification, installer syntax and Git whitespace checks passed. Panel, agent and panelctl cross-compiled for Linux AMD64 and ARM64. |

The first full run exhausted the disposable PostgreSQL lock table and still expected a tenant link without a verified endpoint. The rerun used 512 locks per transaction on that temporary cluster and checked the shared endpoint supplied to the HTTP handler. No production configuration changed.

## Remaining acceptance work

| Phase | Required evidence before release |
| --- | --- |
| 4 | Restore the exact offsite object with an independently held key onto clean Ubuntu 26.04. Time the rebuild and compare data loss and downtime with agreed targets. Verify MariaDB, PostgreSQL, mail, ownership, certificates, websites, jobs, scheduled backups and PHP 8.3, 8.4 and 8.5. Reboot twice. Exercise service failure, update rollback, host isolation, PHP pool saturation, representative load and off-host alerts. |
| 5 | Run real BIND transfers and delegation on independent networks. Take the primary offline in an approved test environment, confirm answers and recovery, and verify certificate renewal. Log into two unrelated mail domains, send and reply through two independent providers, inspect authentication results, bounces, abuse controls and queues, then reconcile a real incremental mailbox import. |

Local fixtures cannot certify a hosted deployment, a public certificate, Internet mail delivery, external monitoring or provider availability. Production rollout and the operational soak remain separate decisions.
