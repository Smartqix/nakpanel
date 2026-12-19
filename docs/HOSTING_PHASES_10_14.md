# Hosting improvements from 10.1 through 14.1

This is a capability map for development builds. An entry describes what an operator can use today. It does not certify a particular server or establish production acceptance.

| Phase | What to try | Limits and remaining work |
| --- | --- | --- |
| 10.1 | Check the signed release, install completion record and service health. An interrupted install no longer passes the same-version shortcut. | Run a restore rehearsal and collect long-term uptime and upgrade evidence before release. |
| 10.2 | Inspect and filter the server mail queue, retry failed reads and check message age. Configure automatic replies, forwarding and junk handling in [Mail](MAIL.md). | Large lists are bounded and flagged when incomplete. Confirm public PTR, reputation and two-way delivery separately. |
| 10.3 | Grant DNSSEC and wildcard TLS in service plans. See [signing and enrollment](HOSTING_DNS_SIGNING.md) and the [cutover check](../tools/dns/README.md). | Coordinate secondaries and registrar changes independently. Wildcard issuance needs an operator-provisioned challenge zone. |
| 10.4 | Download or restore a missing website file. Enable [scheduled incremental snapshots](../tools/backup/README.md) per plan and site from Tools & Settings → Backups. | Install the optional timer and enroll a dedicated encrypted repository. Snapshots cover files. Keep [server recovery](RECOVERY.md) and independent recovery drills. |
| 10.5 | Review plan filtering under Tools & Settings → Hosting controls. Standard blocks common sensitive paths. Strict also restricts HTTP methods and XML-RPC. Sites may tighten the plan minimum. Run ClamAV from Security. | Review application compatibility first. Path filtering does not inspect request bodies. Full WAF rule management and malware removal remain separate. |
| 11.1 | Manage [WordPress components](HOSTING_PHASE_11_TOOLKITS.md), repair core and permit daily automatic active plugin and theme updates. Opt in per site and inspect recovery points and paused jobs. | No multisite management or visual comparison. |
| 11.2 | Check Laravel deployment prerequisites and route caching before publishing. | Test the actual application, queues, scheduled tasks and migrations on a disposable target. |
| 11.3 | Allow Node.js and Python separately in reseller and hosting plans. Review ZIP dependency metadata and deploy self-contained [native apps](HOSTING_PHASE_9.md). | Review is static. Package dependencies in advance. No general npm or pip build runner. |
| 11.4 | Review staged files and database transfers. Check the refreshed destination WordPress inventory after transfer. | Database replacement is destructive. Follow [staging precautions](HOSTING_PHASE_11_TOOLKITS.md). |
| 12.1 | Follow the website overview into application tools, backups, security and usage. | Visibility depends on role, subscription and installed capabilities. |
| 12.2 | Review [MariaDB storage](DATABASE_STORAGE.md), copy connection examples or launch phpMyAdmin with panel authorization. | PostgreSQL for hosted customers and additional database engines remain open. |
| 12.3 | Inspect 14 days of resource history. Run the [monitor](../internal/control/integrations/monitor/README.md) independently for HTTPS outage and recovery notifications. | Provision an external scheduler, endpoint and independent missed-check detection. |
| 12.4 | Set the reseller name and [palette](HOSTING_PHASE_12_BRANDING.md). Confirm reseller and linked customer views in light and dark themes. | Custom hostnames and sender identities remain open. |
| 13.1 | Upload [Plesk XML or cPanel JSON metadata](../tools/migration/README.md) or paste CSV under Tools & Settings → Migration. Review exclusions and open the prefilled website form. | Inventory review only. Transfer data and mail separately and verify HTTPS before a DNS switch. |
| 13.2 | Download the OpenAPI document under Extensions. List provisioning accounts with the key that created them. | The document covers the provisioning API. A provider key has broad privileges. Keep keys separate per integration. |
| 13.3 | Install the WHMCS module on an isolated billing host and use a dedicated IP-restricted key. Test provisioning, plan changes, suspension, activation and cancellation. | Fixture tests cannot qualify a commercial WHMCS installation. Cancellation retains data. Billing stays on the billing host. |
| 13.4 | Select a signed release through a [rollout channel](../tools/release/README.md) and verify the staged package. | Explicit installation and recovery checks are required. No unattended upgrades. |
| 14.1 | Review built-in downloads and optional [signed external packages](../tools/catalog/README.md) under Tools & Settings → Extensions. | Operators approve the publisher and feed. Packages run externally. No public marketplace or in-process plugin execution. |

## Update and recovery

Use Ubuntu 26.04 and retain the required PHP 8.3, 8.4 and 8.5 runtimes. Check optional [PHP 8.6](HOSTING_PHASE_8_6.md) separately on enrolled servers. Record the current commit, service state and recovery point. Stop writers and back up the panel database before applying the signed bundle's Goose migrations. They include mailbox guards, WordPress maintenance, incremental schedules, reseller themes and primary zone signing. Apply them before starting the new panel. Confirm the health endpoint, agent, session lookup and job processing.

Keep the previous signed bundle and pre-update database together. If checks fail before reopening access, stop the services and restore a consistent pair. After accepting new writes, review those writes with the operator before any rollback. A blind downgrade can lose new data or invalidate operation history.
