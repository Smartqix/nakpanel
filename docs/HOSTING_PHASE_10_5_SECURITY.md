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

## Optional request inspection

On Ubuntu 26.04, install the distribution packages `libnginx-mod-http-modsecurity` and `modsecurity-crs` before granting the firewall. Test nginx configuration, reload and review **Tools & Settings → Server components**. The readiness probe checks the installed files. Applying the generated nginx configuration still requires a successful syntax check. Prepare the same packages before restoring a server with protected sites.

In a hosting plan, enable **ModSecurity web application firewall** in Services. A reseller needs the same permission in their allocation. In Advanced, choose **Firewall** to require inspection or a weaker minimum to let individual sites opt in. The fixed profile combines Strict restrictions with OWASP CRS, JSON parsing and rejection of malformed request bodies. Requests above 12.5 MiB or with more than 1 MiB of non-file body data are rejected. Test legitimate uploads and API traffic first. Removing the optional permission requires removing a mandatory firewall minimum first. Optional website overrides then fall back to Strict. Check the applied configuration and requests after changing any plan.

## Isolate one verified file

For classic sites only, suspend the website through Hosting settings and stop writers. Keep an independent recovery copy. Use the operator console to review ClamAV results privately. The panel deliberately omits filenames. For a confirmed detection, run the following from a verified release as root.

```sh
python3 -I deploy/install/quarantine.py --domain example.test --account nps42 \
  --file uploads/reviewed-file.php --sha256 "$reviewed_digest"
```

The tool requires a suspended site and an exact account, a single regular tenant-owned file up to 64 MiB, a matching SHA-256 digest and an independent positive scan as the tenant. It refuses symbolic links and ambiguous paths. It moves the file into a new private directory beside public_html and records the original relative path and digest. Never serve this directory or restore a detection directly to a public path. Review the incident, replace affected files from a known clean source, rotate affected credentials and verify the application before reopening access. A single file operation does not establish a clean site.
