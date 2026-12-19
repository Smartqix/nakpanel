# Phase 8.8 SSL improvements and component update management

## Certificates

Open **SSL/TLS Certificates** to find failed and expiring certificates first. Select a domain to see the latest request error, recorded expiry in UTC, ACME renewal preference and HTTPS redirect state. A failed replacement can leave the last recorded expiry on file. Confirm the certificate currently served before assuming which certificate is in use.

- Check public DNS on the domain before an ACME request. This action uses the existing DNS permission and preserves support scope. Confirm the server can answer HTTP on port 80. Public DNS alone cannot prove challenge reachability.
- Pending requests refresh in place through the existing status checker. Wait for a result before starting another request. Review an error before retrying. An active queue retry can temporarily block a manual request.
- For custom certificates, verify the hostname, key and intermediate chain, then upload a replacement before expiry. Self-signed certificates are for testing. Switching to ACME requires reviewing the auto-renewal setting after installation.
- The renewal worker runs at startup and every six hours. It checks installed ACME certificates with fewer than 30 days left. The urgent expiry warning starts at 14 days. Before queuing, the worker locks the site, excludes concurrent jobs, checks current hosting, entitlement and renewal settings, and reads current ownership. A lost race leaves certificate state untouched.

## Server components

As administrator, open **Tools & Settings → Server Components → Check for updates**. This explicitly requested, time-bounded check uses the agent's existing read-only APT simulation. It does not refresh repository lists or install software. A regular visit or prefetch never requests this inspection.

The summary shows available security and standard updates, reported holds, the latest signed repository metadata file timestamp and whether a restart is required. A missing, future or stale timestamp warrants review. These timestamps do not prove every repository is current. Verify the host clock and signed sources and refresh repository lists using the established host maintenance procedure. Recheck before proceeding.

Review backups, then open **System Updates** to inspect candidate versions, simulate the changes and use the existing authenticated installation queue. Choosing all security updates selects the eligible set. Editing the selection switches to manual review. The agent rechecks package versions and origins before applying it. Schedule any restart separately and verify services afterwards.

This inventory covers APT candidates. Keep panel releases, separately managed tools and hosting PHP on their verified maintenance paths. Follow [PHP security maintenance](PHP_SECURITY_MAINTENANCE.md) for runtime updates. This change adds no package sources and does not change any installation allowlist.

## Verification

Run `make generate`, the Go tests and the Node UI tests. Start the loopback fixture with `NAKPANEL_DOMAIN_UI_PREVIEW=1 go test -count=1 -v -run '^TestDomainWorkspaceBrowserPreview$' ./internal/control/web`. Pass its printed URL as `NP_DOMAIN_PREVIEW_URL` to `node internal/control/web/certificate_maintenance_browser_acceptance.cjs` with Playwright available. The browser check uses simulated update inventory, cancels certificate issuance and verifies no POST requests occur. Stop the fixture by posting to its local `/__stop` route.

Live ACME, scheduled renewals, package installation and reboot require separate host qualification.

### Update approval

The update screen shows package origins and separates PHP maintenance from
operating system changes. PHP packages and packages listed by APT as held
cannot be selected, even by the security shortcut. Opening another page or
refreshing the inventory clears the typed confirmation. A change to the
reviewed inventory requires a fresh review. The agent binds the selected
versions and repeats the simulation for that exact selection. An unexpected
dependency or a changed candidate stops the install. Review the new inventory
and required dependencies before submitting again.

## Phase 10.3 checks

**Websites → DNS → Check public DNS** asks Cloudflare and Google for the
parent DS and zone DNSKEY over TLS as well as the existing public record
comparison. A delegated child is checked separately. For a child managed in
the parent zone, check that parent's signing data. Each resolver reports its
own validation result. Nakpanel requires authenticated answers for both
record sets before showing the DS key tags as validated. A failed lookup is
inconclusive. This is resolver-based validation, with no local chain-building,
zone signing, key rotation or registrar changes.

**Websites → SSL/TLS → Check served certificate** checks the hostname,
expiry and system trust chain via the server's local nginx listener. It uses
SNI for the domain and any configured www preference. This can differ from
the certificate served at a CDN edge. Both checks require an explicit action
and skip page prefetches. No private keys leave the host.

Built-in ACME issuance uses HTTP-01. For a wildcard, arrange DNS validation
with the external certificate provider, include the apex separately when
needed and install the matching key, leaf and chain through Upload
certificate. Schedule renewal with that provider. An uploaded certificate
does not receive automatic ACME renewals from Nakpanel.

Run the opt-in resolver integration with
`NAKPANEL_TEST_DNSSEC=1 go test ./internal/control/http -run '^TestDNSSECResolvers$' -count=1`.
This queries cloudflare.com through both public DNS-over-HTTPS services.
