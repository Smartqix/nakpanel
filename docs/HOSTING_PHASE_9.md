# Phase 9 · Optional native Node.js and Python hosting pilot

## Scope

`internal/nativeapp` is an isolated, default-off proof. No control-panel route, RPC, installer flag, service, package source, public listener or proxy route enables it. Existing hosted sites keep their current runtime. The pilot does not install a language runtime or modify a host. It can render service plans and test a local release switch. Do not advertise Node.js or Python hosting as available to customers.

## Runtime contract

A trusted caller must explicitly enable the pilot and supply a current subscription account snapshot and a separately verified managed Linux identity. Derive those values from the server. A request from a customer cannot establish ownership or choose a UID. Planning checks the subscription and site IDs, username, dedicated tenant UID/GID range, canonical home and website paths, active status, hosting permission and resource limits. It rejects redirects, static or mail/DNS-only domains, existing managed PHP deployments and ambiguous website ownership.

The account remains the trust boundary. Sites sharing one subscription share an identity and its aggregate systemd user slice. Use separate subscriptions for mutually untrusted sites. The per-release limits take the smallest applicable account, site and pilot ceilings. The pilot caps CPU at one core, memory at 512 MiB and tasks at 64. It rejects disabled or insufficient resources.

Only fixed entry points are supported.

| Runtime | Command | HTTP interface |
| --- | --- | --- |
| Node.js | `/usr/bin/node ./app.mjs` | Inherited Unix listener on descriptor 3 |
| Python | `/usr/bin/python3 -I -B ./app.py` | Inherited Unix listener on descriptor 3 |

The systemd plan derives every path from positive server IDs. A root-owned socket with group `www-data` and mode `0660` allows the web proxy to connect. The application only inherits the listening descriptor. The service runs under the tenant UID/GID with a private network, Unix-only address families, no capabilities, a private temporary directory, protected home and a read-only release tree. Native dependency installation and network access are outside this pilot.

A local check requests `GET /healthz` with the site's Host header. Only status 200 and the exact body `ok <release-id>\n` count as healthy. Checks have a two-second deadline, bounded headers and body, and never follow redirects or dial TCP. A readiness check cannot establish ownership. A process-local slot accepts only a current revision and the same owner/site. It checks the target before switching and checks the previous target again before rollback. A failed check or concurrent stale request leaves the selected release unchanged.

## Verification

- Run `go test -race ./internal/nativeapp` for plan validation, concurrent selection, failed health and rollback checks.
- On a non-root development account with direct Node.js and Python executables on PATH, run `NAKPANEL_NATIVE_APP_PROOF=1 go test -race -count=1 -v ./internal/nativeapp`. If a runtime shim needs access to a home directory, select the real binary directory first. The fixture deliberately passes a minimal environment and refuses root.
- On a disposable Ubuntu 26.04 guest with the runtime executables at the documented paths, also set `NAKPANEL_NATIVE_UNIT_VERIFY=1`. This runs `systemd-analyze verify` against temporary service/socket pairs. It does not install or start the units.
- A guest without Go can use a cross-compiled test binary. Build with `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o bin/nativeapp.test ./internal/nativeapp` using the guest architecture. Place the binary beside a copy of `internal/nativeapp/testdata` and run it as an unprivileged user from that directory with the same flags in the environment and `-test.v` as the argument.

The opt-in runtime proof executes only the bundled fixture files. It passes private Unix listeners to real child processes, checks Node, activates Python and rolls back to Node. The proof runs under the calling user. It does not establish live systemd confinement, tenant separation, public HTTP service, restart persistence or production readiness.

## Remaining work before customer availability

1. Establish signed runtime provenance and patch ownership for Ubuntu 26.04. Define supported versions, a dependency lockfile policy, isolated non-root builds and application secrets handling.
2. Introduce an explicit plan entitlement and an authenticated job pipeline with quotas, operator audit, active lease checks and revalidation of managed UID/GID markers. Refuse unsupported platforms before mutation.
3. Implement root-owned staging and publication with safe file traversal, ownership checks, per-release ACLs and a durable state machine. Verify the unit sandbox, resource enforcement and cross-subscription denial in Ubuntu before running tenant code.
4. Integrate the proxy using validated socket targets, persisted revisions, configuration testing, atomic rollback and connection draining. Preserve the previous release until it is safe to retire. Test suspension, cancellation, removal, reboot and backup/restore.
5. Add the domain setup, status, logs, rollback and recovery flows only after the backend and guest isolation gates pass. Keep the feature disabled until all acceptance checks are complete.
