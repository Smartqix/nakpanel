# Phase 10.5 · Website malware scans

An administrator can open **Hosting & security → Malware scan** on a website or **Tools & Settings → Security → Website malware scans**. Check the domain, select **Scan website**, then use **Refresh results**. The table lists the latest ten requests across the server. A scan runs in the background even if you close the page.

## What the results mean

- **Queued** or **Scanning** means the job is waiting or running. The dedicated queue accepts one website scan at a time. Allow up to five minutes of scanning plus queue time.
- **No alerts in scanned files** means ClamAV reported no alerts in the files it examined. Files beyond scanner limits, changing content, symbolic links and other mounted filesystems can affect coverage. This result does not establish that a site is safe.
- **Alerts found** includes detection signatures and scanner limit alerts. Restrict traffic to the affected website if appropriate. Preserve evidence and have an administrator inspect the site in isolation before replacing files from a known good release or backup. Review credentials, updates and logs. Scan again after recovery.
- **Incomplete** means no files were scanned or ClamAV reported scan errors. **Check required** includes a failed, interrupted or unavailable scanner, ownership change or unreadable report. Check site and account status, file permissions, system resources, the panel worker, ClamAV installation and signature freshness. A signature database older than seven days fails the scan. Resolve the cause and start a fresh scan.

## Boundaries

The panel accepts a domain. It checks hosting status on submission and again at execution, verifies that the website, subscription and Linux username still match, then calls the agent through its existing website identity guard. The agent derives the public_html directory for classic PHP, WordPress and static hosting and runs ClamAV under the subscription account in a read-only systemd sandbox with private networking, private temporary storage, resource limits and a 300-second runtime limit. The scan skips symlinks. The UI does not accept paths, commands or scanner flags.

The audit history records the requesting user and outcome. The panel receives only counts and completion status. Raw scanner output and tenant filenames stay out of the result. A read-only scan does not quarantine or remove files. This feature has no automatic scanning schedule, site-wide firewall rule editor or automated remediation. Managed release scanning remains separate.

Deploy the matched panel and agent with the standard ClamAV package and signature updates enabled. This workflow reuses the operations and audit tables. No additional schema or permanent systemd service changes are required. The Multipass Phase 32 verifier submits a scan of its disposable WordPress installation and checks the stored result. Focused Go tests cover permissions, CSRF, cold and duplicate queues, stale identities, unsafe paths, sandbox flags, malformed summaries, failure redaction and visible results.
