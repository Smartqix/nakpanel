# Nakpanel hosting readiness · Phase 6.1

12 December 2026 · Version 29.0.0 · Local review of [Phases 1–3](HOSTING_PHASES_1_3.md) and [Phases 4–5](HOSTING_PHASES_4_5.md)

**Decision — hold public hosting.** The local review and development builds are complete. Hosted qualification, a controlled pilot and production release each need separate approval. No hosted server, customer data, public DNS records, certificate authority or external mailbox was used for acceptance.

## What changed

- **Domains and DNS.** A site page could retrieve a preview through the provider-wide lookup. The panel now checks DNS access and binds a single-zone preview to its author, the selected site and its current zone. The apply transaction checks the same scope. A duplicate request or incorrect token leaves queued changes intact. Public checks include `www` only when hosting policy calls for it.
- **DNS workflow.** Open **Domains → DNS → Preview DNS changes**. Adoption of matching records starts unchecked. Review the proposed changes and type `APPLY DNS TEMPLATE` to confirm. An unavailable preview offers a fresh review and contains no submission token. A queued request shows a notice. The keyboard and mobile layouts use the same confirmation.
- **Navigation.** The subscription selector extended beyond the viewport in Support view. On narrower panels the header now gives search and subscription selection their own row. A long subscription name no longer squeezes the phone search field. A browser regression test checks control sizes, focus and overlap down to 320 pixels.
- **Mail isolation.** The two-tenant test now uses a separate schema with current site ownership and entitlement data. It checks cross-tenant mailbox changes, alias destinations, plan limits, password verification, suspension and deletion in the Stalwart directory views. The verification script requires an explicit pass and rejects a skipped test.
- **Build and dependencies.** The initial Linux AMD64 scan reported 18 reachable advisories. The release compiler moved from Go 1.26.9 to [Go 1.26.12](https://go.dev/doc/devel/release#go1.26.12). The module minimum is now Go 1.26.0. Updated dependencies include pgx, SFTP, x/crypto and [x/net](https://pkg.go.dev/vuln/GO-2026-7052). Both final Linux scans reported zero findings within the scanned code.
- **Packaging.** The builder uses the pinned compiler throughout. Verification requires an explicit development flag and matching signed compiler metadata. Packaging excludes test sources, macOS metadata and Python caches and rejects links in the packaged inventory.

[Desktop DNS preview](../output/phase-6-1/preview1440.png) · [Mobile DNS preview](../output/phase-6-1/preview390.png) · [Mobile preview options](../output/phase-6-1/options390.png) · [Tablet support view](../output/phase-6-1/support1024.png) · [Phone with long subscription name](../output/phase-6-1/support390.png)

## Verification record

| Local check | Result |
| --- | --- |
| Build and static checks | Generation with sqlc, templ and Tailwind 4.3.5, Go vet, module verification, tidy diff, shell syntax and Git whitespace checks passed. |
| Go suite | 44 packages with tests passed. The standard run recorded 2,314 passing top-level tests and nine opt-in skips. Six of those nine passed separately as described below. |
| Race detector | 19 focused tests across nine packages passed with no skips, including two-tenant mail, DNS scope, concurrent quotas, Laravel approval, WordPress backup checks and encrypted PostgreSQL recovery. The SSL test also passed separately under the race detector. |
| Database and SSL | The packaged migrations applied to a fresh local PostgreSQL 17 database. All 70 application migrations and six River migrations ran. An injected certificate enqueue failure rolled back site creation. A retry preserved the installed certificate state and a suspended site stayed suspended. |
| UI and packaging | 347 JavaScript tests and 21 release tests passed. Chrome used synthetic data on loopback at 390 and 1440 pixels in both themes and at 1024 in light mode. Additional header checks spanned 320–1440 pixels. |
| Browser workflows | All five opt-in browser fixtures passed separately. Checks included 65 website views, 35 additional Mail, Operations, Services and Plans views, DNS confirmation and unavailable states, ten simulated backup schedule saves, authorization expiry, cancellation and credential clearing. |
| Dependency scans | For each of `amd64` and `arm64`, ran `GOOS=linux GOARCH=$arch CGO_ENABLED=0 govulncheck -show verbose ./cmd/...`. Each scan covered panel, agent, panelctl, 38 modules and the Go standard library. |

The three unexecuted integrations require a live Linux agent, real nginx for the ACME boundary and an isolated Stalwart service for IMAP compatibility. Database tests modeled certificate and mail state. Browser requests for backup operations and public resolver answers used fixtures. The scans cover Go dependencies and exclude operating system packages and third-party hosting services.

## Development packages

Built from `2ce001271d786de7af506324b20b4d268ae72abd` plus uncommitted changes, including the earlier UI work. The commit alone cannot reproduce these archives. Both signed manifests declare `development: true`. The temporary signing key was discarded. The accompanying [public key](../output/phase-6-1/development-public.pem) is for local verification only.

| Linux archive | SHA-256 | Signed inventory |
| --- | --- | --- |
| [AMD64](../output/phase-6-1/nakpanel-29.0.0-linux-amd64.tar.gz) | `1864b4390a89002fca51c0bb2afe9a16893a81b246ce9546fd6260720eaaaf77` | [Manifest](../output/phase-6-1/amd64/manifest.json) · [Signature](../output/phase-6-1/amd64/manifest.sig) |
| [ARM64](../output/phase-6-1/nakpanel-29.0.0-linux-arm64.tar.gz) | `c098446999d77cc586ded31a41befc5b54eab3166723cde75988c8731f69708a` | [Manifest](../output/phase-6-1/arm64/manifest.json) · [Signature](../output/phase-6-1/arm64/manifest.sig) |

Both archives passed [checksum verification](../output/phase-6-1/SHA256SUMS), safe extraction and the installer's private staging step. The verifier checked 155 signed files per architecture. All six binaries had matching build information, architecture and static linkage. The verifier rejected both packages in production mode.

To recheck archive integrity from the repository root, run `(cd output/phase-6-1 && shasum -a 256 -c SHA256SUMS)`. For signature verification, follow the [release guide](../deploy/release/README.md) using a private extraction directory, the trusted checkout verifier, the matching architecture and the development public key. Use `--allow-development` only for this local check.

## Next decision · Phase 6.2

1. Review the working tree and select a clean release commit. Regenerate assets, repeat the checks, sign with the release owner's key and record the exact candidate hashes. Keep a separately verified previous build and recovery key available.
2. After explicit hosted approval, qualify the candidate on clean Ubuntu 26.04 LTS for each advertised architecture. Verify the signed Resolute Surý provider, hosting PHP 8.3, 8.4 and 8.5 with isolated FPM and CLI, and PHP 8.5 for internal tools.
3. Use isolated tenants and approved test domains. Exercise HTML, PHP, Laravel deployment and rollback, WordPress updates and recovery, HTTPS issuance and renewal, authoritative DNS failover, and send and reply through independent mail providers. Check message import and reconciliation.
4. Time a clean offsite restore and a failed update rollback. Verify tenant isolation, two reboots, independent alerts and data consistency. Stop on ownership, delivery, certificate or recovery failures. Follow the [recovery guide](RECOVERY.md) before resuming.
5. Record results and obtain separate decisions for the controlled pilot, [30–60 day soak](SOAK.md) and public rollout. No pilot or soak has been scheduled.
