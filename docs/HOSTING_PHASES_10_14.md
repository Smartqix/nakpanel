# Hosting improvements from 10.1 through 14.1

This is a capability map for development builds. An entry describes what an operator can use today. It does not certify a particular server or establish production acceptance.

| Phase | What to try | Limits and remaining work |
| --- | --- | --- |
| 10.1 | Check the signed release, install completion record and service health. An interrupted install no longer passes the same-version shortcut. | Run a restore rehearsal and collect long-term uptime and upgrade evidence before release. |
| 10.2 | Open a mailbox in [Mail](MAIL.md) to configure automatic replies, forwarding and junk handling. Test delivery before removing the source. | Confirm public PTR, sender reputation and two-way delivery separately. |
| 10.3 | Inspect public DNS, DS and DNSKEY results alongside the certificate workflow. Compare authoritative records using the [DNS cutover check](../tools/dns/README.md). | Record presence alone cannot validate a chain of trust. Managed signing, coordinated secondary DNS and automated wildcard DNS challenges remain open. |
| 10.4 | Search a website recovery point, download a verified file or restore a missing file. For encrypted remote storage see [Recovery](RECOVERY.md). | File restoration cannot replace an existing file. The optional [incremental snapshot command](../tools/backup/README.md) covers website files only. It needs temporary staging space. Full server backups and independent production storage drills are still required. |
| 10.5 | As an administrator run a ClamAV scan from Security. Check the outcome and investigate any findings before acting. | Scans do not remove files. WAF policy management and automated remediation remain open. |
| 11.1 | Install directory components, manage activation and repair WordPress core in [application tools](HOSTING_PHASE_11_TOOLKITS.md). | No automatic update policy, multisite management or visual comparison. |
| 11.2 | Check Laravel deployment prerequisites and route caching before publishing. | Test the actual application, queues, scheduled tasks and migrations on a disposable target. |
| 11.3 | Deploy self-contained Node.js or Python applications from ZIP on [enabled subscriptions](HOSTING_PHASE_9.md). Verify the new release and rehearse rollback. | Package dependencies ahead of time. No general npm or pip build runner. |
| 11.4 | Review the source and destination for staged file and database transfers. Preserve target configuration. | This is an operator-driven transfer. Database copying can replace live data. See the [staging precautions](HOSTING_PHASE_11_TOOLKITS.md). |
| 12.1 | Follow the website overview into application tools, backups, security and usage. | Visibility depends on role, subscription and installed capabilities. |
| 12.2 | Review [MariaDB storage](DATABASE_STORAGE.md), copy connection examples or launch phpMyAdmin with panel authorization. | PostgreSQL for hosted customers and additional database engines remain open. |
| 12.3 | Open a subscription's Resources tab for up to 14 days of UTC disk and traffic samples. Run the monitor on a separate host. | An external scheduler must detect missed checks and deliver alerts. |
| 12.4 | An administrator can set a reseller display name. Check the sidebar in a reseller session and a linked customer session. Clear it to return to the default. | Text branding only. Custom hostnames, themes and sender identities remain open. |
| 13.1 | Convert [Plesk XML or cPanel JSON metadata](../tools/migration/README.md). Open Tools & Settings → Migration and paste up to 100 inventory rows such as `shop.example.com,8.5,mariadb,imap`. Review conflicts and the prefilled site form. | Prepare this four-column CSV separately. No source credentials, remote discovery, unattended copy or DNS switch. Transfer files, import data, verify mail and test HTTPS before switching traffic. |
| 13.2 | Download the OpenAPI document under Extensions. List provisioning accounts with the key that created them. | The document covers the provisioning API. A provider key has broad privileges. Keep keys separate per integration. |
| 13.3 | Install the WHMCS module on an isolated billing host and use a dedicated IP-restricted key. Test provisioning, plan changes, suspension, activation and cancellation. | Fixture tests cannot qualify a commercial WHMCS installation. Cancellation retains data. Billing stays on the billing host. |
| 13.4 | Use [release staging](../tools/release/README.md) to fetch and verify a selected bundle. Confirm the installed commit before and after an upgrade. | A managed release channel, phased rollouts and unattended upgrades remain open. |
| 14.1 | Download reviewed packages from Tools & Settings → Extensions and compare the displayed SHA-256 digest. | The catalog ships with the panel. Extensions run externally. There is no third-party publishing, in-process plugin loader or public marketplace. |

## Update and recovery

Use Ubuntu 26.04 and retain the required PHP 8.3, 8.4 and 8.5 runtimes. Check optional [PHP 8.6](HOSTING_PHASE_8_6.md) separately on enrolled servers. Record the current commit, service state and recovery point. Stop writers and back up the panel database before applying the signed bundle's Goose migrations. They add mailbox guards, WordPress operation types and reseller branding. Apply them before starting the new panel. Confirm the health endpoint, agent, session lookup and job processing.

Keep the previous signed bundle and pre-update database together. If checks fail before reopening access, stop the services and restore a consistent pair. After accepting new writes, review those writes with the operator before any rollback. A blind downgrade can lose new data or invalidate operation history.
