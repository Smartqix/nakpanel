# Nakpanel hosting work, phases 1–3

12 December 2026 · Nakpanel 29.0.0 · Local verification only

**Release decision — hold public hosting.** The local changes cover the first three workstreams in the [original readiness assessment](HOSTING_READINESS_2026-12-12.md#07--implementation-sequence). They are ready for review. A release commit, operator signing and hosted qualification remain open. No server, DNS zone, certificate authority, public repository or mailbox was used for acceptance.

| Workstream | Delivered locally | Still required for release |
| --- | --- | --- |
| 1. Release preparation | Regenerated assets, Go module verification, release tests and signed development archives for both Linux architectures | Review the complete working tree, select a clean release commit, review current dependency advisories and sign with the operator key |
| 2. Web and DNS | Domain reservations, alias quotas, redirects, DNS-only and mail-only modes, www certificate coverage, static sites, public resolver comparison | Test delegation, actual nginx responses, independent DNS, renewal and full recovery on Ubuntu 26.04 |
| 3. Applications | PHP selection, Laravel setup path, migration and worker controls, stronger WordPress update checks | Deploy a real remote repository, process jobs, verify uploads, update WordPress and rehearse data recovery |

## Recheck findings

| Phase | What changed after review | Local result |
| --- | --- | --- |
| 1 · Release preparation | Rebuilt the development archives with the reviewed UI and application fixes. Changed the restore test to check a pending resource job and then its completion, replacing a one-millisecond timeout that could expire before the second query. | Both architecture manifests, archive hashes and restore checks passed. A clean release commit and operator signature remain outstanding. |
| 2 · Hosting and navigation | Unified the Add domain links. The subscription filter carries through to creation. The dashboard, expanded cards, search shortcuts, File Manager, subscription detail and certificate list follow the hosting mode. The file table scrolls inside its own panel at tablet width. | The two-plan browser fixture checked PHP choices, SSL availability, DNS and alias limits, and destination filtering. The PostgreSQL search test checks tenant scope and the tools returned for DNS-only names. |
| 3 · Application setup | WordPress setup opens Toolkit after the one-time login is acknowledged. Update and removal checks reject malformed backup hashes. Approved Laravel Composer scripts can write the candidate’s package cache. Worker shortcuts respect the process limit. | Local tests exercised malformed backup metadata, each PHP version, migration consent, a failed migration, restricted Composer writes and a full worker allocation. Simulated submissions reached WordPress, DNS and Git with one creation request each. |

## Customer workflow

Open **Websites → Add domain**. In the customer view, open **Websites & Domains**. Customers can choose PHP, WordPress, static HTML, Git, Laravel, an alias, forwarding, DNS only or mail only. The subscription governs access and capacity. On desktop the form sits beside the hosting choices. On mobile it follows a compact picker. Switching types within the panel carries over the domain and subscription when available. Passwords are excluded. Hosting mode is fixed at creation. Existing domains cannot be repurposed by submitting the form again.

The layout draws on [Plesk hosting settings](https://docs.plesk.com/en-US/obsidian/administrator-guide/website-management/websites-and-domains/hosting-settings/general-settings.72050/), [Plesk forwarding](https://docs.plesk.com/en/administrator-documentation/domains/adding-a-domain-forwarder/) and [cPanel domain creation](https://docs.cpanel.net/cpanel/domains/domains/create-a-new-domain/). Nakpanel keeps its own navigation and design system. The domain screen puts status, service-specific actions and the next setup step together.

[Desktop creation screen](../output/phase-1-3/create-domain.png) · [Mobile creation screen](../output/phase-1-3/create-mobile.png) · [Mobile static site](../output/phase-1-3/static-mobile.png) · [Mobile Laravel workers](../output/phase-1-3/laravel-mobile.png)

### Domains, DNS and certificates

1. Choose a name under the correct subscription. Nakpanel reserves the base name and its www counterpart together. It checks conflicts with webmail and other subscriptions. Use the parent domain's subdomain workflow for children.
2. For a **domain alias**, choose an active HTTPS website in the same subscription. The alias uses a domain slot and an alias slot. Remove dependent aliases before removing the destination. A **forwarder** can point to another hostname. Both use permanent HTTPS redirects and preserve paths and queries. An alias changes the address in the browser. It does not serve a second copy of the site under the original name.
3. For **DNS only** or **mail only**, complete configuration in the corresponding workspace. The agent creates no PHP pool and serves an HTTP 404 for the name. Registration, delegation, records and mailboxes remain separate operations. Keep existing MX and mail authentication records during a web-only move.
4. If using www, point both hostnames to the server. For example, set the apex A record to the server IPv4 address and the www CNAME to the apex. Publish AAAA only after IPv6 works. Select the www redirect to make the root canonical, or retain the plan preference. Request SSL once DNS is ready. Certificate issuance checks all requested names before installation.
5. **DNS → Check public DNS** queries Cloudflare and Google from the panel server for addresses, zone nameservers and mail exchanges. Root and www are shown separately where applicable. The comparison uses the zone's configured addresses. Hovering over the check link does not run a lookup. Proxies, custom records and intentional alternate targets can differ. These observations do not establish propagation on two independent networks or validate delegation, glue, DNSSEC, CAA, TXT or SRV records.

### Publishing and maintaining sites

- **Static HTML** — Upload index.html and assets to public_html, or deploy built files from Git. Missing paths return 404 unless client-side routing is enabled. The generated virtual host has no PHP handler and rejects PHP-like files. File recovery must preserve the mode.
- **Classic PHP** — Use the subscription default or select an allowed, ready PHP version. Check files, database credentials, access and quotas in the domain tools. Supported hosting versions remain 8.3, 8.4 and 8.5. Internal tools require validated PHP 8.5.
- **Laravel** — Choose Laravel, connect Git with **No deployment**, and pull the approved commit. In PHP applications choose managed PHP and the Laravel profile. Keep only public exposed, use /up for health, set APP_ENV to production, disable debug, and store APP_KEY and credentials as secrets. Use locked dependencies and build frontend assets in CI. The creation shortcut guides this workflow. It does not install an application automatically.
- **Migrations** — Use a full reviewed commit hash. Set plain DB_HOST to localhost or 127.0.0.1 and DB_DATABASE to a tracked active database. The migration gate excludes URL-based connections. Back up the site and its database. Explicitly approve backward-compatible migrations in the deployment dialog. Nakpanel checks the matching backup metadata, checksum format, size and completion time within the last hour at queue and dispatch. It runs Artisan under the selected tenant CLI with the release environment. A claim prevents automatic replay on ambiguous failure. Verify the archive separately and review application code for other database connections.
- **Workers** — After the first healthy release, open Workers and start the scheduler or queue worker. The scheduler uses one supervised artisan schedule:work process per application. The queue uses artisan queue:work. Both consume the existing plan allowance. Remove duplicate external schedules before enabling the scheduler. Uploaded storage persists and the default Laravel bootstrap cache is scoped to a release.
- **WordPress** — Start the guided setup, save the one-time credentials and use Toolkit for maintenance. Before a core, plugin or theme update, the worker now checks that the active backup belongs to this site and subscription and lists its active, tracked database. An untracked database needs an explicit recovery plan before updates can proceed.

## Local evidence

| Check | Result |
| --- | --- |
| Generation | make generate ran with sqlc, templ and Tailwind 4.3.5. Repeated generation produced identical web and store file hashes |
| Dependency integrity | go mod verify passed. The module list contains 62 dependencies. go.mod and go.sum are unchanged |
| Automated tests | go test ./... passed across 44 packages with tests, including isolated PostgreSQL fixtures. go vet ./... and git diff --check passed |
| UI and release tests | 343 Node tests and 18 release tests passed |
| Chrome | 13 fixture routes across five width and theme combinations, 65 page checks. Light and dark at 1440 and 390 pixels, plus light at 1024. Checked overflow, keyboard focus, migration consent, worker controls and desktop/mobile navigation |
| Runtime tests | Local fixtures exercised the PHP version matrix, creation, policy persistence, quota contention, suspend/resume, certificate names, DNS comparisons, Git export and rollback, migration failure and WordPress backup validation. Service, CA, DNS and runtime boundaries were simulated |

### Development artifacts

The build was based on 2ce001271d786de7af506324b20b4d268ae72abd plus the working tree, including pre-existing UI edits. Both manifests identify a development build. Go 1.26.9 built panel, agent and panelctl for each architecture. The release verifier checked the binaries and signatures. A temporary signing key was discarded. The [verification key](../output/phase-1-3/development-public.pem) is only for these development artifacts.

| Linux | Archive SHA-256 | Signed manifest |
| --- | --- | --- |
| [amd64](../output/phase-1-3/nakpanel-29.0.0-linux-amd64.tar.gz) | 01cca957eacef80673d379af3ae8927b8b8cd5883bcca148b7fc15335ed9f50a | [Manifest](../output/phase-1-3/amd64/manifest.json) · [Signature](../output/phase-1-3/amd64/manifest.sig) |
| [arm64](../output/phase-1-3/nakpanel-29.0.0-linux-arm64.tar.gz) | 9df92f2b217a58dd355ba8ff94f8e833daf8f262757b7cd7b6cdb36ac03d8427 | [Manifest](../output/phase-1-3/arm64/manifest.json) · [Signature](../output/phase-1-3/arm64/manifest.sig) |

The archives are local and excluded from Git. Before release, review the full change set and build from a clean approved commit using the [release procedure](../deploy/release/README.md). Do not trust the development key for installations.

## Recovery and remaining acceptance

1. **Panel update** — Record the current signed version and database migration level. Take and verify a matching recovery snapshot covering PostgreSQL, MariaDB, site files, secrets and configuration. Retain the previous signed binaries. If an update fails, stop writes, preserve failure evidence and restore the compatible binaries and snapshot together. Dropping the new columns alone loses domain and migration intent. Reconcile subscriptions, check TLS and isolation, and verify a trusted login before reopening traffic.
2. **Web qualification** — On an authorized Ubuntu 26.04 fixture, use the signed Resolute Surý provider and validate all three isolated FPM and CLI runtimes. Exercise two tenants, parent and child names, aliases, static assets, blocked PHP paths, quotas, suspension, restart and restore. Compare public answers from independent networks. Test DNS failover and certificate renewal, failure alerts and recovery on every advertised name.
3. **Laravel recovery** — Verify a real Git fetch, migration, job, scheduled event, uploaded file and restart. Deliberately fail a candidate and confirm the last healthy release still works. A code rollback retains database changes and shared uploads. Pause writers and workers before any database restore, preserve newer writes, inspect migration status, then reconcile data and retry only after review.
4. **WordPress recovery** — Publish a post and media, verify login, cron and permalinks, update core, a plugin and a theme. Rehearse a failed update. Restore matching files and SQL together on an isolated target. Verify users, content, uploads, settings and permissions. Check detach and removal ownership separately.

Hosted qualification needs separate authorization. External mail delivery, independent nameserver infrastructure, offsite recovery and the operational soak remain later release gates.
