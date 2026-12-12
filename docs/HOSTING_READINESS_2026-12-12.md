# Nakpanel hosting readiness

[See implementation progress, local verification and recovery steps for phases 1–3](HOSTING_PHASES_1_3.md)

[See operations, mail and DNS work, test evidence and live acceptance requirements for phases 4–5](HOSTING_PHASES_4_5.md)

[See the Phase 6.1 review, current development packages and outstanding release checks](HOSTING_PHASE_6_1.md)

## 01 / Release decision

> **Hold public customer hosting.** Keep the existing architecture and prepare a controlled pilot. An operator should be able to take a new customer from an empty subscription to a working, recoverable HTTPS site without editing server configuration by hand.

12 December 2026 · Version 29.0.0 · Local main at `2ce0012` plus 20 modified UI files. This assessment covers the working tree and repository evidence. No live infrastructure was inspected or changed.

### How close is Nakpanel?

| Service | What works in the project | What still blocks the offer |
| --- | --- | --- |
| Domains | Customers, plans, sites, subdomains and removal | Complete alias, forwarding and DNS-only workflows |
| DNS | BIND zones, templates, record validation and revision tracking | Independent DNS service and public checks |
| SSL / TLS | Site ACME, custom certificates and renewals | Coverage of every advertised name and service |
| HTML | nginx serves static files | Explicit static mode with PHP disabled |
| PHP | Classic and Git releases, three PHP versions, database tools | Repeat runtime and recovery tests on the release build |
| Laravel | Framework defaults, Composer, workers and rollback | Real application deployment, scheduler and data recovery |
| WordPress | Guided setup, Toolkit maintenance and backups | Prove updates and full recovery on the release build |
| Email | Stalwart, Roundcube, aliases, imports and signing | Trusted multi-domain webmail and external delivery |
| Recovery | Scheduled encrypted backups and restore tools | Offsite rebuild, mail continuity and measured recovery time |

### Recommended launch order

Start with operator-owned test domains, external DNS and existing external mail. Qualify static HTML, Classic PHP and WordPress first. Add Laravel once its release and data recovery tests pass. Enable provider DNS and hosted email separately. Keep existing MX records unchanged until mail is accepted.

This sequence targets everyday Plesk-style hosting. Defer billing, advanced reseller features, multisite automation and registrar sales. The [feature inventory](FEATURES.md) and [platform requirements](PLATFORM_QUALIFICATION.md) describe the current scope.

## 02 / Domains, DNS and SSL

> **Fix hostname coverage first.** nginx can accept the apex and www together. The ACME order and certificate request name only the site domain. A visitor can see a certificate error before the preferred-domain redirect runs.

### 1. Make one inventory of names

For each subscription, record the root domain, www, children, aliases, redirects and webmail names. Identify the owner, DNS provider, target, expected certificate names and verification time. Reject ownership conflicts before making changes. Keep domain registration, renewal, nameserver delegation and glue as explicit external steps.

### 2. Prove DNS outside the server

Keep external DNS as the first option. Show exact records to copy and report missing or conflicting answers. For Nakpanel DNS, retain BIND primary, secondary and disabled modes. Use an independent secondary on a separate network and monitor serial agreement. Two names pointing to one host share a failure point. See [RFC 2182](https://www.rfc-editor.org/info/rfc2182/).

Compare parent delegation, glue, authoritative SOA and NS, A/AAAA, CNAME, CAA, MX, TXT and relevant SRV records from independent networks. Publish IPv6 only after reachability passes. Preserve custom mail records during template updates. DS record support alone cannot establish managed DNSSEC signing or key rotation.

### 3. Issue and renew the right certificates

Build the ACME order from validated names. Use one certificate covering each related set or separate certificates by hostname. Validate every name before switching traffic or enabling redirects. Keep the previous valid configuration on failure. Show site, panel, mail, webmail and FTPS expiry independently. Add DNS-01 for wildcards only when needed. See [Plesk SSL It!](https://docs.plesk.com/en/reseller-documentation/domains/securing-domains-with-ssltls-certificates/securing-connections-with-the-ssl-it-extension/) and [ACME challenge types](https://letsencrypt.org/docs/challenge-types/).

**Example** · For example.com with www redirected to the root, publish the root A record and a www CNAME pointing to example.com. Check both names in the certificate. Leave existing MX and email authentication records in place when only the website moves.

**Pass when** two independent networks resolve the intended targets, HTTPS works on every name before and after renewal, a failed renewal alerts the operator, and the secondary still answers with the primary offline.

**Evidence** · [nginx names](../internal/agent/ops/create_site.go#L379) · [ACME order and CSR](../internal/agent/ops/acme_issuer.go#L115) · [renewal worker](../internal/control/maintenance/maintenance.go#L100) · [DNS template rules](DNS_TEMPLATES.md) · [policy limits](../internal/control/policy/plan_contract.go#L73)

## 03 / Website and domain management

> **Make the website type explicit.** Add website currently offers PHP, WordPress and Git. Git is a source of files. A customer also needs to know which runtime serves those files and which services remain active.

### 4. Separate the domain from its website

Preserve the existing subscription, plan and site controls. Offer website, forwarding and no web hosting, following [Plesk hosting settings](https://docs.plesk.com/en-US/obsidian/administrator-guide/website-management/websites-and-domains/hosting-settings/general-settings.72050/). Allow DNS or mail to keep working without a PHP site. Add alias ownership, target selection, quotas, removal and certificate coverage. The plan has an alias allowance, but the subscription view reports zero usage and I found no complete alias workflow.

### 5. Give HTML its own path

The agent creates a placeholder index.php and nginx defaults to index.php before index.html. On an existing Classic site, inspect the placeholder before replacing it or change index order. Uploading only index.html can leave the placeholder visible.

Add a static option with index.html first, no PHP pool or handler, no PHP source downloads, genuine 404s and optional single-page routing. Adapt provisioning, TLS reconfiguration, readiness, suspension and restore together. Today's readiness check expects a FastCGI socket.

### 6. Finish the customer workflow

Create a customer and plan, assign an active subscription, choose the domain and app, then publish using File Manager, SFTP or Git. Keep PHP selection, databases, logs, scheduled tasks, backups, DNS, mail and certificates accessible from the domain. Show queued, applied locally, externally verified and needs attention separately.

**Plan enforcement** · Show usage next to each limit. Test the last available domain, mailbox and database slot with simultaneous requests. Distinguish measured traffic from hard limits. Hide settings that the server only stores until the service enforces them.

**Pass when** an operator and a customer can each complete the permitted steps on mobile and desktop. Upload an HTML site, change a PHP version, connect MariaDB, suspend only the website, verify mail survives, restore the site and remove an alias without affecting its target. Check a second subscription remains unchanged.

**Evidence** · [site form](../internal/control/web/site_create.templ#L18) · [index order](../internal/agent/ops/create_site.go#L318) · [placeholder](../internal/agent/ops/create_site.go#L1182) · [readiness](../internal/agent/ops/site_readiness.go#L57) · [alias count](../internal/control/web/subscription_detail.go#L132) · [removal rules](DOMAIN_REMOVAL.md)

## 04 / PHP, Laravel and WordPress

> **Use the two hosting modes already in the product.** Classic PHP fits mutable applications such as WordPress. Managed PHP fits versioned Laravel releases with a health check and persistent application data.

### 7. Qualify all PHP runtimes

Keep Ubuntu 26.04 LTS only, the signed Resolute Surý provider, validated PHP 8.5 for internal tools, and PHP 8.3, 8.4 and 8.5 for hosting. For each version, verify extensions, OPcache, isolated FPM and CLI identities, sessions, uploads, database reads and writes, logs and scheduled jobs. Repeat after a version change, restart and restore. Reject unsupported hosts before mutation.

### 8. Prove Laravel from a new remote repository

The Laravel profile selects public, /up, storage and bootstrap/cache. The phase 30 verifier seeds a hosted repository and uses a small PHP fixture. A new customer connects a remote repository. Test that real path with a supported Laravel application and a locked dependency set.

- Fetch a reviewed commit. Build front-end assets in CI. Run Composer under the selected PHP version. Set a stable APP_KEY, production settings, debug off and encrypted database credentials.
- Test writable storage, uploaded media and release-specific cache refresh. Add a reviewed migration step with a backup and a database recovery decision. Reverting Git alone cannot reverse schema or customer writes.
- Bind the scheduler to the active release and its environment. The generic PHP task starts under public_html. Run artisan schedule:run each minute and restart queue workers on release. Prove a queued job, a scheduled event and an upload survive switching releases and reboot.

### 9. Qualify WordPress maintenance

Use a dedicated tracked MariaDB database. Install through Toolkit, log in, publish a post, upload media, check permalinks and cron, then update core, a plugin and a theme. Rehearse failed-update recovery with files and SQL. Verify detach preserves data and uninstall respects database ownership. Leave cloning and automatic update policies for later.

**Pass when** a failed Laravel release leaves the previous version healthy, a worker processes a real job on the new version, each scheduled event runs once and a restored WordPress site matches its posts, users and media.

**References** · [Laravel profile](../internal/agent/ops/php_application.go#L202) · [task root](../internal/agent/ops/hosting_toolkit.go#L1364) · [test fixture](../deploy/multipass/phase30-verify.sh#L578) · [Git](GIT.md) · [Laravel deployment](https://laravel.com/php/docs/deployment) · [scheduler](https://laravel.com/php/docs/scheduling) · [WordPress updates](https://wordpress.org/documentation/article/updating-wordpress/)

## 05 / Email and webmail

> **Keep existing mail routing until delivery is proven.** Earlier tests covered local delivery and imports. External inbox placement, reliable sending and simultaneous HTTPS for several customers still need independent tests.

### 10. Close the webmail readiness gap

Stalwart handles mailbox delivery, aliases, DKIM, quotas and outbound limits. Roundcube provides webmail. The agent first renders HTTP and switches to HTTPS only for one configured matching hostname. The UI can mark an active host Ready and construct an HTTPS link without independently confirming that endpoint.

Choose a trusted shared webmail address for the first release or provision renewable certificates for every customer hostname. Ensure credentials are submitted only over trusted HTTPS. Require the mail TLS hostname so Roundcube verifies its loopback IMAP and SMTP peer. Test two unrelated domains at once, including renewal and reboot. Show setup pending until the public login page works.

### 11. Establish delivery and abuse controls

- Verify inbound SMTP on port 25, authenticated submission on 587 or 465 and IMAPS on 993. Use a verified relay if direct outbound delivery is unavailable. A relay does not provide inbound delivery.
- Publish MX, a reachable mail address, one accurate SPF policy, the generated DKIM key and DMARC with reporting. For direct sending, arrange matching forward and reverse DNS with the IP provider. Check [Google's sender guidance](https://support.google.com/mail/answer/81126).
- Monitor queues, bounces, spam reports and unusual sending. Test limits, quarantine handling and mailbox recovery. Review the root-run service and pinned Stalwart and Roundcube releases before public use. Reconcile the outdated relay certificate note in MAIL.md with the current renderer.

### 12. Verify the whole journey

With approval, receive, reply and send through two independent external providers. Record actual arrival, authentication results, message IDs, attachments and bounce handling. Test aliases, password changes, quota, suspension and reactivation. Same-subscription aliases are supported. Keep external forwarding, catch-all and vacation replies out of the offer until implemented and tested.

**Evidence** · [webmail rendering](../internal/agent/ops/phase6.go#L722) · [UI state](../internal/control/web/mail_helpers.go#L235) · [relay TLS](../internal/agent/ops/configure_mail.go#L398) · [service unit](../deploy/systemd/stalwart-mail.service) · [service certificates](SERVICE_TLS.md) · [mail scope](MAIL.md) · [import results](verification/2026-10-15-mail-transport.md)

## 06 / Recovery and operations

> **Make a successful rebuild a release condition.** A completed archive job answers whether data was written. Only a restore drill shows which customer services return and how much downtime to expect.

### 13. Protect a complete copy offsite

Keep site recovery points for routine mistakes. Schedule encrypted server backups to an independent S3 or SFTP destination, verify readback, rotate retention and keep the recovery key separately under tested operator custody. Confirm mail data is included. Measure the Stalwart pause during its data copy at realistic mailbox volume.

The documented webmail setup may reference /etc/letsencrypt. That directory is absent from the server archive tree list. Include the required renewal state in a protected backup or prove an automated reissue path. Verify nginx, the panel, mail, webmail and FTPS serve the correct certificates after a clean rebuild.

### 14. Set recovery targets and test failure

Agree on maximum tolerable data loss (RPO) and downtime (RTO) before onboarding. As a planning example, target 24 hours and 4 hours for a brochure site. Mail, orders and other writes need stricter, separately agreed targets. Measure actual recovery and document any unmet target before offering it.

Restore the exact offsite archive to a fresh supported host. Compare customer ownership, files, MariaDB and PostgreSQL records, keys, DNS, messages, queues, cron, PHP workers and website responses. Reboot twice. Require a new successful scheduled backup. Exercise failed application update recovery and ensure another tenant stays unaffected.

### 15. Give operators early warning

Add independent public probes alongside the existing loopback HTTPS check. Alert off-host on DNS drift, certificate expiry, failed backups, queue age, mail deferrals, disk and inode pressure and PHP pool saturation. Require admin two-factor access and rehearse recovery. Load-test the intended tenant mix, measure latency and backup impact, then set plan limits and reserve capacity.

**Isolation check** · Use separate subscriptions for unrelated customers. Verify file access, database grants, backups, mail, jobs and admin actions stay scoped after suspension, restore and domain reuse. Stop release on any cross-customer access.

**Evidence** · [archive inventory](../internal/agent/ops/server_backup.go#L74) · [mail copy](../internal/agent/ops/server_backup.go#L417) · [local check](../internal/site/website_https.go#L20) · [recovery guide](RECOVERY.md) · [Operations Center](operations-center.md)

## 07 / Implementation sequence

> **First engineering change** · Add a regression test that creates a domain with www enabled, checks the requested certificate names, and verifies both HTTPS endpoints after renewal. Use that hostname inventory for DNS, aliases and webmail.

The phases below are recommendations. Report each phase before continuing. Hosted qualification, external delivery tests, soak, pilot and deployment each need explicit authorization. No phase is started by this report.

| Phase and lead | Deliverable | Evidence needed to proceed |
| --- | --- | --- |
| 1 · Release engineering | Review the local UI changes. Select one commit and signed build. | Clean generation, automated checks, release manifest, dependency review and rollback instructions |
| 2 · Web and DNS | Hostname ownership, SSL coverage, public DNS status and static mode | Root, www, child, redirect and HTML fixtures survive renewal, suspension and recovery |
| 3 · Applications | Classic PHP, WordPress and Laravel journeys | Three PHP versions, real remote Git deployment, working jobs and data-safe rollback |
| 4 · Operations | Offsite disaster recovery, monitoring and plan enforcement | Timed rebuild, service checks, update failure recovery, capacity and tenant isolation |
| 5 · Mail and DNS | Independent secondary and multi-domain mail | DNS failover, trusted webmail, verified external receipt and reply, import catch-up |
| 6 · Release owner | Native qualification, maintenance and sustained operation | All required gates, approved scope, elapsed soak and signed go/no-go record |

### What the pilot should prove

Use synthetic tenants first. Keep the original host available and retain the previous DNS and MX state. If moving existing Plesk customers, separately rehearse R2 application and SQL exceptions, R3 final mail synchronization, R4 public DNS and SSL, and R5 fresh-host recovery and rollback with late writes.

Before switching, lower relevant TTLs in advance, freeze or reconcile writes and compare final file, SQL and mail counts. Stop on missing data, certificate failure, routing errors or tenant mix-ups. If the target accepted new orders, uploads or mail, reconcile those writes before reverting traffic. Keep the source until sign-off.

**Plan references** · [Plesk rehearsal scope](superpowers/plans/2026-10-26-plesk-migration-rehearsals.md) · [Ubuntu support plan](superpowers/plans/2026-10-18-ubuntu-26-04-support.md) · [soak](SOAK.md)

## 08 / Evidence and limits

> **Local checks passed with the workstation defaults.** The working tree still needs a reproducible release build and independent Ubuntu qualification. A local pass cannot establish public DNS, trusted renewal or Internet mail delivery.

### Checks performed on 12 December 2026

| Check | Result | Scope |
| --- | --- | --- |
| Generation and build | Passed | Isolated tracked-file copy, make generate and go build ./cmd/... with matching generated sources |
| Go tests | 44 packages passed | 3,977 test and subtest passes, 26 skips, four packages without tests |
| JavaScript | 341 passed | Web and static client unit tests |
| Release policies | 18 passed | Local manifest and release checks |
| Static checks | Passed | go vet ./... and git diff --check |

Used macOS ARM64, Go 1.26.9, Node 26.14.0 and PostgreSQL 17.11. Five disposable databases covered the native fixture, plan PHP, domain removal, Operations and platform inventory. Both temporary database servers were stopped. No customer database was used.

The initial go test ./... -count=1 run failed in four packages under umask 077. Permission-sensitive fixtures differed from expectations. A full rerun with normal umask 022 passed without source changes. Make fixture modes explicit to improve repeatability. Skips included opt-in SSL and other database fixtures, browser previews, nginx, live agent and Stalwart tests. No hosted tests ran.

### What the earlier evidence covers

- [AMD64 qualification](PLATFORM_QUALIFICATION.md) records all 16 gates on 63c00f6 and a scheduled local backup and restore on 0654aa3. Neither result covers this working tree.
- [Subdomain mail](verification/2026-10-23-subdomain-mail-deployment.md) on 3879f77 proved local delivery and preservation. [Webmail repair](verification/2026-10-23-webmail-repair.md) verified one public login. [DNS checks](verification/2026-10-15-dns-template.md) preserved custom records without changing delegation.
- [Plesk R0/R1](verification/2026-10-27-plesk-r0-r1-hosted.md) on 75b9bd0 passed three synthetic imports and reboot. It did not exercise Plesk extraction, a complete Laravel deployment or a public cutover.

**Release decision** · Repeat the current-version gates on the selected build. Complete native AMD64 and ARM64 qualification under the repository policy, a genuine PHP security-version advance, offsite recovery and the 30-60 day soak. Keep unsuccessful runs and skipped checks visible. Require owner approval before rollout.
