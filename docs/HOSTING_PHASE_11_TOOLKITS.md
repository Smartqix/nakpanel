# Website application tools

## WordPress components and core repair

On a healthy Classic PHP installation with a tracked database, open **WordPress → Plugins** or **Themes**. Enter the final slug from the WordPress.org directory, review the component, and confirm. Installation leaves it inactive. Use **Activate** separately to enable a plugin or switch themes. Plugins can also be deactivated. Special plugin types and active themes have no deactivation button. Local archives, URLs and custom package switches are rejected.

**Security → Repair WordPress core files** reinstalls the same stable version and original package language. It overwrites custom core edits and skips content. It does not remove extra files or clean a compromised database. Check the operation result, refresh and verify the website independently.

Each change waits for a site recovery point with the tracked database in its manifest. Activity links to backups and reports the verified result. A lost reply requires a refresh and review before a new operation. The Toolkit keeps manual updates. It does not provide vulnerability intelligence, visual Smart Updates, automatic sign-in or multisite orchestration.

## Staging and promotion

Select two active sites in one subscription, choose a destination and type its domain. Matching files are overwritten. The destination keeps its own environment and WordPress configuration. Files found only on the destination remain. The database option pairs databases by creation order. The transfer can overwrite orders, posts, customers and account credentials. Verify independent backups and suspend writes before transferring. This workflow is for trusted, related installations.

For WordPress, first install WordPress with the Toolkit on the second domain. Protect access, use a separate managed MariaDB database on each site, and keep the standard single-site configuration. Both installations must be healthy with maintenance mode off. Use the database option. The target retains its own configuration and salts. WP-CLI runs under the subscription user with the target PHP runtime, rewrites the source URL including serialized values, skips GUIDs and verifies the resulting site addresses. Refresh the destination inventory and review login, mail settings, payment integrations, public visibility and cron before opening traffic. This is a full database transfer. It does not merge orders or support selective tables. External changes performed by application code cannot be rolled back.

## Laravel Toolkit

Choose the Laravel profile in Managed PHP. The overview displays the public root, probe path, key and debug configuration state plus queue and scheduler status. The environment screen is the only screen with plain-value editing. Store APP_KEY and credentials as encrypted secrets. Configure the workers under **Queues and scheduler**.

**Deploy Laravel** can run a fixed route cache build before any migration. Enter a reviewed full commit hash, use public as the web root, keep bootstrap/cache release-specific and remove APP_ROUTES_CACHE overrides. The plan must permit Composer code execution. The candidate runs Artisan under the subscription identity with the configured environment. Its output is withheld because it can contain secrets. Cache build failure blocks migration and activation. The release health message records a successful cache build. Database migrations still require separate approval and a recent database backup. Rolling back code does not undo database changes.

This release has no arbitrary shell input, visual deployment pipeline designer or failed queue job replay UI. Native Node.js and Python are covered separately.

## Deployment

Apply the release migrations including 20261219000101 before running the new panel and matched agent. The migration extends the allowed operation kinds. A database downgrade after using those actions is blocked to preserve operation history.
