# Optional Node.js and Python hosting

Administrators can publish one self-contained HTTP application per classic website. The service is off by default. Enabling the server feature leaves all existing websites unchanged. Customers, resellers and Support View cannot deploy applications or read source in the panel.

## Enable a server

On an installed Ubuntu 26.04 server using the signed Resolute Surý profile, run `sudo deploy/install/enable-native-apps.sh` from a trusted copy of the release source. The helper checks the existing installation, validates the Ubuntu APT candidates for Node.js and Python 3, installs them and creates the root-only marker `/etc/nakpanel/native-apps.enabled`. Maintain both runtimes through Ubuntu package updates. Restart the application after a runtime update using Stop and Start.

Choose an active subscription and website with hosting permission. The CPU quota must be positive, memory at least 64 MB and the process limit at least 8. Unlimited (-1) also works. Zero disables the resource. Allow headroom in the subscription for the old and candidate processes to run together. The application caps are 100% CPU, 512 MiB and 64 tasks, further restricted by the effective site and subscription policies.

## Deploy and operate

1. Open **Websites → Applications → Node.js and Python** as a provider administrator. Select **Deploy a single-file application** or **Deploy from a ZIP archive**. Managed PHP releases, static sites, redirects, mail and DNS names are ineligible.
2. Choose a runtime, then paste reviewed UTF-8 source up to 64 KiB and select **Deploy application**, or choose a self-contained ZIP and select **Deploy ZIP**. Keep the original in version control. Never include credentials. There is no package installation, build step, external network access, shell command field or secrets service.
3. Implement HTTP on inherited file descriptor 3. For `GET /healthz`, return HTTP 200 and the exact text `ok `, the decimal value of the environment variable `NAKPANEL_RELEASE_ID`, and one newline. The first health check allows up to eight seconds for systemd to start the application and receive its response. Routine checks allow two seconds. Neither check follows redirects. Working examples are [app.mjs](../internal/nativeapp/testdata/app.mjs) and [app.py](../internal/nativeapp/testdata/app.py). Add your own handlers for public paths. The examples intentionally return 404 on other paths.
4. Refresh Applications to check the selected release and health. For diagnostics run `sudo journalctl -u UNIT -n 100 --no-pager` with the service name shown in the panel. Treat application output as untrusted and private. Failed candidates are retired. Their journal records remain subject to server retention.
5. **Roll back** probes the previous retained release and publishes it on success. **Stop** disables the socket and returns 503 on the application route. **Start** checks the release again. **Remove application** deletes both retained releases and restores the classic website. Remove all apps before deleting the enable marker.

The native route preserves TLS, redirects, ACME, request limits, address rules and protected-directory handlers. Existing protected paths continue to use classic hosting. A graceful nginx reload changes routing after configuration validation. Long-running connections can end during retirement. The admin form is synchronous. A stale revision is rejected. If a request times out, refresh the page and check the actual route before retrying.

## Multi-file packages (Phase 11.3)

Optionally add a second **Dependency ZIP** containing only a reviewed node_modules/ tree for Node.js or vendor/ tree for Python. Build these trees on a trusted workstation. The isolated Python entry point must explicitly add its own vendor directory to the import path. Only package file types supported by the native ZIP validator are accepted. Native binary extensions, symlinks and hidden files are rejected. Both uploads together and the generated package must fit 512 KiB. The combined release is limited to 128 files and 4 MiB uncompressed. Nakpanel rejects overwrites and case collisions. The resulting package is independently checked by the agent, activated only after the same health check and retained as one release for rollback.

Use **Check ZIP and dependencies** before **Deploy ZIP**. The panel validates the archive and reads bounded metadata in memory. It does not publish files, run scripts, install code or send the ZIP to the agent. Changing the runtime or file clears the report. The review is advisory. Deployment repeats the required archive validation in the panel and agent.

For Node, the report counts direct dependencies from a root package.json and looks for bundled package metadata or an index.js entry under node_modules. It flags missing bundles, absent package-lock.json and package scripts. Use a local build environment to review the full dependency tree and test compatible versions. For Python, requirements.txt is checked for simple name==version pins and other non-comment lines. The report does not resolve dependencies, verify checksums or prove imports work. Keep private registry URLs and credentials outside the package.

Put `app.mjs` for Node.js or `app.py` for Python directly at the ZIP root. A parent folder around the application will cause validation to fail. Include only files the application needs. Build and review any local dependencies before upload. Node can import a module using `import './lib/server.mjs'`. For Python, isolated mode omits the working directory from module lookup. To load a bundled `lib/server.py`, use this `app.py`.

```python
import os
import sys

sys.path.append(os.path.dirname(os.path.abspath(__file__)))
import lib.server
```

Use stored or deflated ZIPs up to 512 KiB and 128 entries. The expanded limit is 4 MiB, with 64 KiB for the entry point and 1 MiB for each other file. Paths may have eight directory levels, at most 240 characters overall, and ASCII segments of up to 100 characters. Use letters, digits, underscores, hyphens and @, with spaces and periods allowed internally. Remove hidden files, links, duplicate or case-conflicting names, `__MACOSX`, `__pycache__`, native binaries and encrypted entries.

Supported code and data formats include UTF-8 JS, MJS, CJS, PY and JSON. Static files may use HTML, CSS, TXT, MD, CSV, XML, SVG, PNG, GIF, ICO, JPG, JPEG, WebP, WOFF and WOFF2. Serve static files through the application. Empty directories and ZIP metadata are discarded.

The panel and agent independently validate the archive. The agent writes root-owned directories and files readable by the subscription group, records a digest of sorted paths and file hashes, and verifies the tree again before activation. Full server backup readback checks both retained generations and their modules. Changing or dropping a module prevents activation of that release.

## Isolation and recovery

Applications execute as the subscription user in its systemd slice, using only `/usr/bin/node ./app.mjs` or `/usr/bin/python3 -I -B ./app.py`. The root agent checks the managed account marker, UID, GID, canonical home and site lease. The service has a read-only tree, protected home, private network and no capabilities. The proxy connects to a root-owned Unix socket accessible to www-data. Sites in one subscription share the same Linux identity. Use separate subscriptions for mutually untrusted applications.

The agent stores the selection in `/var/lib/nakpanel-native/site-ID.json`, and at most two retained releases under `/var/lib/nakpanel-native/releases/SUBSCRIPTION/SITE/`. Only the selected running socket is enabled for boot. A new request activates the process. Suspension stops native hosting. After reactivation, choose **Start** explicitly. Subscription reconciliation also stops an application if runtime permissions, identity or effective service limits no longer match. Site and subscription deletion remove their own units and release directories.

Website backups cover the classic site tree only. Full server backups include both retained native releases, the selected revision, systemd units and socket enablement links. Keep your own copy of the source. The opt-in marker belongs to the target host and is excluded from the backup.

For automatic recovery, enable native hosting on the destination before starting a full server restore. Recovery sets aside any previous native tree, disables existing native sockets and holds restored routes at HTTP 503. It recreates units for previously running sites only after checking the runtime, database revision, active account, identity and policy. The health check must pass before publishing a route. Review recovery warnings and verify each site's public response. If a runtime is absent, hosting is disabled or convergence was skipped, enable hosting and choose **Start** after review. Stopped sites remain stopped.

If a restored reservation has no local release, choose **Remove application** to clear it before switching to managed PHP. For a host interruption during publication, check the current public response and enabled units against the selection. Redeploy or remove the application to clean up incomplete generations. A failed nginx test or release probe restores the previous selection. The SQL reservation, files and systemd operations are separate commits.

## Verification

Run `go test ./...` and `go test -race ./internal/nativeapp`. For a disposable installed guest, use a fresh active HTTP test website ending in `.test`, an authenticated administrator curl cookie jar and a trusted panel certificate. Run the following from the source tree on that guest.

```sh
PANEL_URL=https://panel.example.test COOKIE_JAR=/root/panel-cookies \
SITE_ID=7 SITE_DOMAIN=native.example.test PANEL_CA=/root/test-ca.pem \
deploy/multipass/native-app-smoke.sh
```

Set `NAKPANEL_ZIP_SMOKE=1` to repeat the guest smoke with bundled modules and test rejection of an unsafe ZIP. The smoke switches Node.js to Python, rejects an unhealthy replacement, checks rollback, stop, start and removal. Verify boot by restarting the guest with a running application and comparing the release returned by the website before and after. Verify suspension and deletion against a second subscription and check that its route remains unchanged.
