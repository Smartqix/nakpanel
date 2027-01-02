# Production readiness

Open **Tools & Settings → Production readiness** with an administrator account. The same review is available from Activity, Service Plans and domain readiness. Use Plan checks for the published defaults. Active subscriptions shows saved limits including add-ons and overrides. Select a subscription to inspect its resources. The shared hourly mail allowance comes from the customer sending status in Mail Server Settings. Recheck reads current panel records and the existing inventory cache. It never starts an external operation. A failed query, stale inventory, a missing provider or an absent test cannot establish readiness.

## Operator workflow

1. Review administrator enrollment, unused recovery codes and enforcement. Test SSH keys and console recovery before tightening access. Keep signing material and recovery keys separately protected.
2. In Server Backups, configure an encrypted S3 or SFTP schedule with mail included. The dashboard checks for the latest active scheduled archive at every enabled remote destination. Both completion and verification must be within 26 hours. Mail must be included in the archive manifest and enabled on the schedule. Keep the offline key separately. Follow [recovery](RECOVERY.md) on a clean host and record recovery time and the last recovered transaction. Subscription retention and server recovery have separate limits.
3. Check delegated nameservers, transfers and serials. Compare records after edits and removal, then test a primary outage in isolation. Check public renewal on each enabled TLS endpoint. See [single-server hosting](SINGLE_SERVER_HOSTING.md).
4. Run the [monitor](../internal/control/integrations/monitor/README.md) independently. Use --zone with at least two distinct --authority IPs for authoritative SOA comparison, --mail-host for mail TLS and --expiry-days for the certificate horizon on HTTPS, SMTP submission and IMAP. Equal serials alone cannot establish network independence. Configure a second scheduler to alert when probe history stops advancing.
5. Review resource limits, unresolved incidents and free disk and inodes before provisioning. Investigate at or below 15% free. Run mixed traffic, quota and recovery tests on a representative host before setting sales limits.
6. Review WordPress inventory and imported advisories. Verify updates on a clone, including login, forms, key pages and new transactional data. Hold failed updates and schedule maintenance with the owner.
7. In **Service Plans → Resources**, set domain and mailbox recipient ceilings. Zero adds no narrower cap. The existing customer allowance and pause still apply. Reservations count external recipients of authenticated submissions per UTC hour. Check forwarding and application mail separately. Confirm PTR, delivery, replies, bounces and header alignment with controlled inboxes before offering local mail.
8. Follow the [endurance procedure](SOAK.md) and retain actual dates, four upgrades, a reboot, storage trends and the final recovery report. Assign an incident owner, publish supported configurations and agree recovery objectives before launch.

## Recording independent results

Run panelctl with the panel database environment and an explicit actor. The timestamp is the observation time in RFC 3339. Supply an opaque reference to retained evidence, without secrets. Each check retains its newest observation. Older or future observations are rejected. The dashboard distinguishes these reports from panel measurements.

```sh
panelctl --actor "$operator" readiness record "$check" "$result" "$observed_at" "$evidence_id"
```

Use pass or fail. Valid check names and maximum ages are monitor (15 minutes), secondary (one day), mail (seven days), restore, isolation and staging (30 days), access, renewal and endurance (90 days). Failures remain visible until superseded. Keep fixture evidence in the lab.

## WordPress advisory snapshots

Use `panelctl readiness advisories < reviewed.json` to replace the snapshot transactionally. Use a trusted source. Normalize version ranges into affected exact versions before import. This example illustrates the format only.

```json
{"published":"2026-12-01T12:00:00Z","entries":[{"kind":"plugin","slug":"sample","version":"1.0","severity":"high","reference":"sample-001"}]}
```

Kinds are core (slug wordpress), plugin and theme. Severity is low, medium, high or critical. Include 1–20000 entries in at most 4 MiB. The publication time must advance. Refresh within seven days and scan sites daily. A missing match only covers the supplied versions.

## Signed release gate

Before switching a server, run the following command from the clean release checkout. It verifies the signed bundle and checks the exact push to main, workflow result and required jobs using authenticated GitHub CLI access.

```sh
python3 deploy/release/check-promotion.py "$bundle" "$run_id" --architecture "$arch" --public-key "$trusted_key"
```

Preserve a verified backup, the prior signed bundle and a tested rollback procedure. A successful CI run cannot qualify skipped architectures or replace independent recovery evidence.

## Approve a staged update

Create a same-subscription WordPress staging copy including its database. Manually apply the proposed plugin or theme version on the clone. Check the login, forms and key pages, refresh the clone inventory, then report the result with the staging operation ID. Use RFC 3339 for the observation time and window start.

```sh
panelctl --actor "$operator" readiness stage "$copy_id" plugin "$slug" "$version" "$result" "$observed_at" "$start" "$evidence_id"
```

A pass opens one six-hour window beginning within 24 hours of observation. Record a newer failure to revoke it. The scheduled scan still needs an eligible active component, an opted-in site, the automatic updates and staging permissions, a backup slot, backup storage and a safety backup. The clone must remain healthy, current and on the requested version. The clone scan must be within 24 hours. A missing advisory snapshot, a publication older than seven days, future timestamps or a matching target advisory block the automatic operation. The worker checks approval again before execution. If the window closes before a scan or backup finishes, review and reschedule. Manual Toolkit actions remain separate.

## Monitoring details

The readiness page summarizes worker saturation warnings found in the latest 256 KiB of each required PHP-FPM log in the past hour. Rotation may hide earlier events. Mail queue alerts also flag a sampled sender domain when an observed message is at least one hour old. The sample is capped at 1000 messages.

Run a watchdog from a separate scheduler with read access to the probe history. The URL identifies the monitored host. This mode checks timestamps without contacting the site. Use separate state for each probe and watchdog.

```sh
python3 internal/control/integrations/monitor/check.py "$url" --watch-history "$probe_history" --max-age 900 --history "$watchdog_history" --webhook-file "$receiver_file"
```
