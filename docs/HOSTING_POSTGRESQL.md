# Optional hosted PostgreSQL 18

A provider can offer a local PostgreSQL database per application on Ubuntu 26.04. Nakpanel keeps its control database separate. The hosting service has its own operating system user, data directory, port, socket, access rules and systemd unit. It ships disabled. The provisioning API accepts no customer-selected database server, socket or administrative credentials.

## Enable the service

1. Check free disk, memory and port 5447. The supported host needs Ubuntu 26.04 and its native PostgreSQL 18 server and client tools. The setup script uses the existing binaries.
2. Verify the signed release before running any installer. From its unpacked root run the following commands as a provider administrator.

```sh
sudo bash deploy/install/hosting-postgresql.sh --yes
sudo systemctl is-active nakpanel-hostpg.service
sudo ss -ltn 'sport = :5447'
```

3. Confirm that only 127.0.0.1 listens on this port. Open **Tools & Settings → Hosted PostgreSQL** and choose **Check again**. The agent checks the cluster identity and private peer mapping, hosting registry, SCRAM authentication rules, socket, port and bind address. Investigate any failure before granting access.
4. In **Service plans**, allow databases and PostgreSQL, set database and user limits, and synchronize the subscription. Verify reseller delegation where applicable.
5. In **Websites → Databases → Create database**, choose PostgreSQL and save the generated password securely. Names use 2–48 lowercase letters, digits and underscores, begin with a letter and must be unique. Reserved service names are blocked. Each provisioned database consumes one database and one user slot.
6. Open **Connection details** for local settings and Laravel or PDO examples. Point the application to 127.0.0.1 port 5447. Check that its runtime supports the PostgreSQL driver and can reach loopback. PHP requires PDO_PGSQL. This installer does not install PHP extensions. Use MariaDB for WordPress and phpMyAdmin.
7. Use **Storage and largest tables** to inspect the public schema. Subscription usage includes the database's total size. To rotate the password, choose **Reset password** and update application secrets after the task completes.

Installation refuses pre-existing service files, accounts, sockets, data paths and port collisions. On failure inspect the unit and installer output. Preserve existing data. The panel service uses its own PostgreSQL installation. Never point the hosting configuration at its paths or make its socket available to applications.

## Boundaries and recovery

The service runs as `nphostpg` under systemd. Its data is under `/var/lib/nakpanel-hostpg/data`, configuration under `/etc/nakpanel-hostpg` and private socket under `/run/nakpanel-hostpg`. Only root maps to database roles over that socket. Local application logins require SCRAM. Tenant roles cannot create databases or roles. The provider owns each database and public schema. The application owns its objects and has no right to grant database access to a second tenant. The cluster shares capacity across applications. The unit limits aggregate resources and each application has a 12-connection limit. PostgreSQL system catalogs can show other role and database names.

Manual and scheduled website backups include active databases in the subscription. Each hosted database has a custom-format dump. Restore requires the registered database, principal and engine and runs SQL as the application role. Each PostgreSQL restore is transactional. Objects outside the dump may remain, and the set of databases and website files does not form a single transaction. Take a fresh recovery point and quiesce application writes before restore. Website backup does not rotate passwords. Incremental file snapshots omit databases.

Full encrypted server archives also carry the SCRAM verifier for each hosted account. Before disaster recovery to a clean machine, install the optional service there using the signed bundle and confirm the private service is healthy. Use the server recovery procedure with trusted encrypted archives. Preserve the existing control cluster and avoid copying physical PostgreSQL files. Verify each application's login, content, usage and reconciliation after recovery. A missing or mismatched service is a blocking failure.

Removing a grant blocks new provisioning, retries and password changes. It preserves existing data and logins. Keep this service available for backups and recovery while databases are registered. Site or subscription removal checks the exact hosting registry binding before dropping a database and role. There is no public PostgreSQL listener, browser SQL console, remote access grant or arbitrary SQL import endpoint in this workflow.

## Local checks

Run the isolated cluster tests as an unprivileged user with PostgreSQL client and server binaries available.

```sh
NAKPANEL_TEST_POSTGRES_BIN=/usr/lib/postgresql/18/bin go test -count=1 -v ./internal/hostpg
go test ./internal/agent/ops ./internal/control/http ./internal/control/web -run 'Database|HostedPostgres'
```

The isolated suite uses an ephemeral cluster. It covers cross-database access denial, privileged operation denial, ownership checks, password rotation, storage, dump, failed restore rollback, recovery and removal. The policy fixture also requires the project's dedicated disposable removal-test database.

See the PostgreSQL documentation for [peer username mapping](https://www.postgresql.org/docs/18/auth-username-maps.html) and [transactional restore options](https://www.postgresql.org/docs/18/app-pgrestore.html).
