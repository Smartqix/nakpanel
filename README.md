# Nakpanel

![Nakpanel — Your hosting, under control.](docs/assets/readme/banner.svg)

<p align="center">
  <a href="https://github.com/Smartqix/nakpanel/actions/workflows/ci.yml"><img src="https://github.com/Smartqix/nakpanel/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI status on main" /></a>
  <img src="docs/assets/readme/status.svg" alt="Status: in development" />
  <img src="docs/assets/readme/ubuntu.svg" alt="Server OS: Ubuntu 26.04 only" />
  <img src="docs/assets/readme/php.svg" alt="Hosting PHP: 8.3, 8.4 and 8.5" />
</p>

**Nakpanel is a self-hosted control panel for Ubuntu 26.04, written in Go.**
Run websites, databases, mail and DNS on one server. Give customers and resellers
access to their own subscriptions, set limits through service plans and follow
each deployment or restore from the panel.

<p align="center">
  <a href="#hosting-options">Hosting options</a> ·
  <a href="#what-you-can-manage">Features</a> ·
  <a href="#backups-and-recovery">Recovery</a> ·
  <a href="#server-installation">Install</a> ·
  <a href="#quick-start">Develop</a> ·
  <a href="#documentation">Docs</a>
</p>

> **In active development.** Ubuntu 26.04 LTS is the only supported server OS.
> Release qualification is still experimental. Review the
> [tested configurations and remaining work](docs/PLATFORM_QUALIFICATION.md)
> before choosing a server.

## A closer look

Open a website to check its last successful HTTPS request, PHP version, certificate,
DNS and latest backup. The **Deployment guide** shows the next step for that site.

![Website overview for studio.example with hosting status, deployment tools, recovery points and subscription usage.](docs/assets/readme/hosting.png)

<details>
<summary><strong>Tools &amp; Settings</strong> · Find server and provider controls</summary>

Search for a task such as “mail queue” or “incremental backups”. Open
**Server components** to check installed services or **Hosting controls**
to compare permissions and security defaults across plans.

![Tools & Settings in dark mode with search, host health and grouped links for server, web, DNS, security, mail and database tools.](docs/assets/readme/settings.png)

</details>

<details>
<summary><strong>Operations Center</strong> · Follow an issue from failure to recovery</summary>

Use **Activity** to inspect a failed task, open the relevant settings and
follow a retry. The original failure stays in History. Acknowledging an issue
signals that someone is investigating. An independent check verifies recovery.

![Operations Center showing issues and retained task results.](docs/assets/readme/operations.png)

</details>

*All screenshots use fictional data. [Screenshot sources](docs/assets/readme/README.md)*

## Hosting options

Start with a domain and a subscription. The service plan, the installed software
and your account permissions determine which tools appear.

| For this workload | How to deploy and maintain it |
| --- | --- |
| **Static sites and Classic PHP** | Publish files with File Manager, SFTP or [Git](docs/GIT.md). Choose PHP per site, configure nginx and review logs and GoAccess traffic reports. |
| **[WordPress](docs/HOSTING_PHASE_11_TOOLKITS.md)** | Install or discover a site, verify core files and manage plugins and themes. Eligible sites can opt into automatic plugin and theme updates with a recovery point before each change. Manage supported Multisite networks and compare screenshots in the browser. |
| **Managed PHP and [Laravel](docs/HOSTING_PHASE_11_TOOLKITS.md#laravel-toolkit)** | Deploy a Git commit with Composer, encrypted secrets and a health check. Configure workers and scheduled tasks, review migration backups and roll back to a retained release. |
| **[Node.js and Python](docs/HOSTING_PHASE_9.md)** | On an enabled server, administrators can deploy one HTTP application per eligible Classic website from a single file or ZIP. Bundle prebuilt dependencies separately. |

For a change that needs review, use [staging](docs/HOSTING_PHASE_11_TOOLKITS.md#staging-and-promotion)
between two sites in the same subscription. Review file and database transfers
separately. Replacing a destination database overwrites its data.

## What you can manage

| Area | What you can do |
| --- | --- |
| **Customers and resellers** | Assign subscriptions, preview plan changes, check compliance and set disk and Valkey capacity limits. Configure [reseller branding and notification identities](docs/HOSTING_PHASE_12_BRANDING.md). |
| **Databases and cache** | Manage MariaDB with phpMyAdmin single sign-on. View [connection examples and largest tables](docs/DATABASE_STORAGE.md). Offer an optional [PostgreSQL 18 service](docs/HOSTING_POSTGRESQL.md) for applications and a Valkey cache per eligible subscription. |
| **Mail** | Manage [Stalwart mailboxes](docs/MAIL.md), aliases, forwarding, automatic replies, spam rules and webmail. [Import Maildir or IMAP mail](docs/MAIL_IMPORT.md), inspect the queue and trace delivery events. |
| **DNS and certificates** | Preview [DNS template changes](docs/DNS_TEMPLATES.md), check [authoritative answers](tools/dns/README.md) and manage [certificate renewals](docs/HOSTING_PHASE_8_8.md). [DNSSEC and wildcard certificates](docs/HOSTING_DNS_SIGNING.md) require separate setup. |
| **Access and protection** | Manage [passkeys, two-factor authentication and sessions](docs/PHASE_8_5_ACCOUNT_SECURITY.md). Run read-only [ClamAV scans](docs/HOSTING_PHASE_10_5_SECURITY.md) and apply optional ModSecurity rules with the OWASP Core Rule Set. |
| **Server operations** | Inspect services, simulate system updates and review logs. Track background work, audit history and notifications in the [Operations Center](docs/operations-center.md). Use [browser diagnostics](docs/HOSTING_PHASE_8.md#84-diagnostics) to investigate failures, with optional on-device AI when a model is already available. |
| **Migration** | Review [Plesk, cPanel/WHM or CSV inventory](tools/migration/README.md) and [stage verified website files](docs/HOSTING_PHASE_13_14_OPERATOR_GUIDE.md#stage-a-migration) outside the web root. Transfer databases and mail separately. |
| **Automation and billing** | Use the [website API and signed webhooks](docs/HOSTING_PHASE_8_7.md) for site workflows. Connect a billing system through the separate [provisioning API and WHMCS module](docs/HOSTING_PHASE_13_14_OPERATOR_GUIDE.md#whmcs-usage-and-api). |

## Backups and recovery

Choose the smallest restore that covers what you lost.

| Recovery need | Where to start |
| --- | --- |
| **One missing file** | In **Backups → Browse files**, search a recovery point by path. [Download a file or restore it](docs/RECOVERY.md#recover-one-website-file) to its original location if the path is free. |
| **A website and its data** | Use the [Website Backup Manager](docs/RECOVERY.md#website-backup-manager) to create, download and restore recovery points. Review the included databases before restoring. |
| **Scheduled backup retention** | Enable [website backup rotation](docs/RECOVERY.md#automatic-website-backup-rotation) in **Tools & Settings**. Set days, slots and storage in **Service Plans → Resources**. |
| **Frequent file snapshots** | Enable [incremental backups](docs/RECOVERY.md#incremental-website-files) with a dedicated encrypted Restic repository and timer. These snapshots cover website files only. |
| **A lost server** | Schedule encrypted full archives. Keep the recovery key separately and [rehearse a restore](docs/RECOVERY.md#rebuilding-a-destroyed-server) on a compatible fresh host. |

If you remove a site, [review which data is preserved](docs/DOMAIN_REMOVAL.md).
Retained recovery points remain accessible under the subscription.

## Platform and project status

| Component | Requirements |
| --- | --- |
| Server | **Ubuntu 26.04 LTS (Resolute) only** |
| Required hosting runtimes | **PHP 8.3 / 8.4 / 8.5** from the signed Resolute Surý source, with required extensions and isolated FPM and CLI execution |
| Default for eligible new sites | PHP 8.4 |
| Optional runtime | [PHP 8.6](docs/HOSTING_PHASE_8_6.md) requires host enrollment, runtime checks and an explicit plan grant |
| Internal tools | Validated PHP 8.5 |
| Control database | PostgreSQL, separate from customer databases |

The native PHP 8.5-only profile is for diagnostics. Keep all three required
hosting runtimes installed, including on hosts enrolled for PHP 8.6.
Ubuntu 24.04, cross-OS migration and in-place Ubuntu release upgrades are unsupported.

See [verification and evidence](docs/VERIFICATION.md) for the exact builds,
architectures and recovery scenarios tested. A passing CI run alone does not
establish production readiness.

## Server installation

Use a fresh, dedicated Ubuntu 26.04 host and a trusted checkout. Read the
[installation guide](docs/INSTALLATION.md) for prerequisites, source/bundle trust,
private credential setup and the panel hostname certificate.

Save your administrator password in `/root/nakpanel-admin-password`, owned by
root with mode `0600`. Replace the example email and run the following command
from the checkout on the target server.

```bash
sudo deploy/install/install.sh --fresh --yes \
  --php-provider sury \
  --admin-email admin@example.com \
  --admin-password-file /root/nakpanel-admin-password
```

Open `https://<server-address>:7443` and sign in with the administrator account
you supplied. The initial panel certificate is self-signed. Configure a
[trusted panel certificate](docs/RECOVERY.md) before using a public hostname.

For existing installations, follow the [application update and restore guide](docs/INSTALLATION.md#application-updates-and-restore)
and [Recovery](docs/RECOVERY.md). Do not treat a PHP-provider change or an Ubuntu
release upgrade as an ordinary application update.

## Quick start

For local development, install [Go 1.26.12](deploy/release/GO_VERSION), PostgreSQL, Git and
[Task](https://taskfile.dev/). Create an empty, disposable database. The example
assumes the local `postgres` role and `nakpanel` database already exist.
Adjust the connection string for your [local setup](docs/DEVELOPMENT.md).

```bash
git clone https://github.com/Smartqix/nakpanel.git
cd nakpanel
export NAKPANEL_DATABASE_URL='postgres://postgres@localhost:5432/nakpanel?sslmode=disable'

task goose:up
task river:up
task build
go test ./... -count=1
```

This builds `bin/panel`, `bin/agent` and `bin/panelctl` without installing the
hosting stack. Some tests require separate disposable databases. You can run
local checks on macOS. Server provisioning requires Ubuntu 26.04.

## Architecture

```mermaid
flowchart TB
    Browser[Browser] -->|HTTPS 7443| Panel[Go panel and workers]
    Panel <--> DB["Control database<br/>PostgreSQL · River queue"]
    Panel -->|Unix socket| Agent[Privileged agent]
    Agent --> Services["Hosted services<br/>nginx · PHP · mail · DNS · databases"]
```

The panel serves HTTPS on `7443` independently of the nginx listener for
websites on `80` and `443`. You can still reach a healthy panel if a website
configuration breaks nginx.

The panel queues work through River. A root-owned agent checks Linux peer
credentials on `/run/nakpanel/agent.sock` before provisioning
[native services](docs/NATIVE_HOSTING.md). If the web interface is unavailable,
use [`panelctl`](docs/CONFIGURATION.md#operator-cli) for operator and recovery tasks.

## Documentation

| Goal | Guides |
| --- | --- |
| Explore the product | [Feature guide](docs/FEATURES.md) · [Hosting capabilities and limits](docs/HOSTING_PHASES_10_14.md) · [Deployment workflows](docs/HOSTING_PHASE_8.md) |
| Run a server | [Installation](docs/INSTALLATION.md) · [Configuration and CLI](docs/CONFIGURATION.md) · [Recovery](docs/RECOVERY.md) · [Independent HTTPS monitoring](internal/control/integrations/monitor/README.md) |
| Plan an update | [Signed application bundles](deploy/release/README.md) · [Release channels](docs/HOSTING_PHASE_13_14_OPERATOR_GUIDE.md#review-a-signed-release-channel) · [PHP maintenance](docs/PHP_SECURITY_MAINTENANCE.md) |
| Work on the code | [Local development](docs/DEVELOPMENT.md) · [Repository map](docs/DEVELOPMENT.md#repository-map) · [Design system](docs/UI_UX_DESIGN_SYSTEM.md) |

## Contributing and support

[Report a reproducible bug](https://github.com/Smartqix/nakpanel/issues),
[propose a focused change](CONTRIBUTING.md), or read the
[development policy](AGENTS.md). Keep credentials, private keys, mailbox content
and production data out of public reports.

Changes should include the local checks appropriate to their scope. Hosted
Ubuntu validation, release promotion and deployment need explicit authorization.

## License

No project license is currently declared. Usage and redistribution rights remain
unspecified until the maintainers add one. Third-party component licenses do
not license Nakpanel itself.
