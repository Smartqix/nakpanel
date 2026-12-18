# Native hosting on Ubuntu 26.04

Phase 7 targets fresh installations and same-version backups. The platform runs
HTML, classic PHP, WordPress and managed PHP (including Laravel) with nginx,
PHP-FPM and systemd. PHP 8.3, 8.4 and 8.5 remain required.

## Existing installations

Do not apply this development build over an older installation. It removes the
OCI application schema and runtime. Before any replacement, inventory every
subscription's running and stopped applications, routes, persistent volumes,
secrets and cache clients. A root-only process listing misses per-user workloads.
Retain the previous release and a tested matching restore point. Move dependent
workloads and verify traffic on their new destinations before retiring the host.
Keep unrelated software and its data intact. No automatic package purge or
cross-version archive import is provided.

## Valkey

The installer uses Ubuntu's valkey-server and valkey-tools packages. It refuses
an active distribution service and masks valkey-server.service before installing
the packages. Leave it masked. Enable the service-plan cache permission,
allocate memory within server capacity and open **Subscriptions → Valkey cache**.
Every site in a subscription shares that cache. Use different subscriptions for
sites requiring separate trust boundaries.

Use the socket shown in the panel, the user **app** and the credential revealed
at rotation. Store it privately. Rotation affects every client in the subscription.
From **Websites → Valkey cache**, follow the subscription link to manage the
same service. **Copy socket** is available once the service is running.
Changes to limits and credential rotation can restart the service and empty it.
**Flush cache** clears every site's keys without changing settings. A stopped
or pending cache cannot be flushed. Zero disables idle expiry when the plan
permits it. The native service uses the plan's eviction policy (allkeys-lru by
default, allkeys-lfu or volatile-lru).

There is no TCP listener. Database dumps and append-only files are disabled.
Entries can be evicted or lost at any time. Keep persistent sessions, queues and
authoritative records elsewhere.

Each nakpanel-valkey@ID.service runs with its subscription's numeric UID and
GID. The service receives root-managed configuration through systemd credentials.
CPU and process limits apply to the service. Its memory ceiling includes
allocator headroom above the key budget. Troubleshoot using systemctl status
and journalctl for the individual unit. Check socket access as the subscription
user. Never open a network port or make the socket world-readable.

## Verification

The Ubuntu qualification suite checks native HTML and PHP delivery, suspension
and reactivation, absence of obsolete runtime dependencies, cache authentication,
access restrictions, service limits, idempotence, agent restart and reboot.
The recovery drill restores configuration and service state on a fresh VM.
Cache entries are disposable and are excluded from recovery.

## Recovery on a fresh host

The optional database manager uses a key paired with its local PHP service.
Server archives exclude this key and the two service enablement links. Restoring
onto a host with the manager installed preserves its own credentials. For a
fresh target that needs phpMyAdmin, run the matching verified release's
`deploy/install/database-manager-install.sh --yes` as root and restart
`nakpanel.service`. Verify the restricted database sign-in before cutover.

Restore retains measured monthly traffic and resets the log position because
nginx access logs belong to the individual host. Provision any private CA
trust required by hosted mail or web certificates on the target independently.
A normal restore requires the panel health check, agent ping and reconciliation
queue to succeed. Check the completed reconciliation and hosted sites before
directing users to the recovered server.
