# Website transfer, billing and release controls

## Stage a migration

In **Tools & Settings → Website migration**, review the source inventory. The metadata reader supports the Plesk and WHM export formats in [tools/migration](../tools/migration/README.md). Leave the source in place and verify each prepared destination, subscription and administrator before transferring any files.

1. Make a clean ZIP of one website’s files only. Exclude credentials, private keys, environment files, SQL dumps, email and links. Scan and inspect the source independently. Calculate the source digest with `shasum -a 256 website.zip` or `sha256sum website.zip`.
2. In **Stage website files**, select the active website and type its exact domain. Select the ZIP, enter the 64-character source digest and choose **Verify and stage ZIP**. An administrator must submit the transfer. The active subscription must allow hosting and staging, including applicable overrides. Redirects and mail-only sites are ineligible.
3. Review the staged files as the subscription account or with the server administrator. The directory is `/home/USER/domains/DOMAIN/migration-PREFIX`, where PREFIX is the first 16 lowercase characters of the checksum. The audit event `migration.stage` records the directory, digest and archive byte count. An identical transfer cannot overwrite the directory. If a request is interrupted, inspect the directory and audit history before retrying.
4. Restore SQL separately using **Databases** and move mail through **Mail import**. Configure new application secrets on the destination, review permissions and test on a private staging site. Take a backup and prepare a rollback before publishing or changing DNS. After review the server administrator can remove the specific temporary directory. It consumes subscription storage until removed.

A transfer is limited to 32 MiB compressed or the server’s lower upload limit, 128 MiB expanded, 4,096 entries and 32 path components. The agent validates the source digest again, rejects unsafe entries and checks file data as it extracts. A private directory is released to the subscription account only after validation. Files have mode 0600 and directories 0700. The directory is outside the document root. The transfer does not activate an application, extract a whole hosting account backup, import SQL, change credentials or switch traffic. A checksum establishes byte identity only. It does not establish trust in the contents.

## WHMCS usage and API

Download the module and OpenAPI 3.1 file from **Tools & Settings → Extensions & API**. Follow the [module instructions](../internal/control/integrations/whmcs/README.md) on the billing host. The [WHMCS admin service tab](https://developers.whmcs.com/provisioning-modules/admin-services-tab) displays read-only disk and bandwidth readings in MiB. No invoice adjustments are made.

`GET /api/v1/accounts/{ref}/usage` takes an account public ID or external reference. The authenticated enrolling key receives the account identity, status, over-limit flag, collection time, disk and bandwidth bytes, and both limits in MiB. A zero limit is unlimited. This endpoint returns HTTP 404 for an account outside the key’s inventory, and HTTP 409 for an unavailable, incomplete, future or older-than-30-minute snapshot. A rotated key does not inherit the original key’s usage inventory. Existing lifecycle endpoints still give provisioning keys provider-wide rights. Restrict these keys by source IP and keep them off customer hosts.

## Signed publisher downloads

Pause or resume third-party downloads under **Extensions & API**. A pause covers both the listing and the direct partner ZIP routes. Built-in downloads remain available. Resuming requires a valid publisher key, signed index and verified archives before any third-party ZIP becomes available. Follow the [catalog instructions](../tools/catalog/README.md) for review and enrollment. Public keys and package files are installed outside the panel. No package runs in the control process.

## Review a signed release channel

The channel selector defaults to **Off**. It only reviews local files. It never fetches, installs, restarts or changes trust anchors. The administrator can select **Stable** or **Release candidate** and return to **Off** at any time. Changes to the channel and publisher controls are audited as `integrations.preference_updated` and stored under `/var/lib/nakpanel/integrations`.

An operator prepares the following regular files in the root-managed, panel-readable `/etc/nakpanel/release-channels` directory.

| File | Contents |
| --- | --- |
| channel.pem | Independently trusted RSA public key in PKIX PEM format, at least 2048 bits |
| host-id | A durable local rollout identifier, 1–128 ASCII letters, digits, dots, underscores or hyphens |
| stable.minimum | Independently approved positive sequence floor, raised as releases are accepted |
| stable.json | Exact signed bytes of a nakpanel.channel.v1 index |
| stable.json.sig | Detached RSA SHA-256 signature over the index |

For candidates use `candidate.minimum`, `candidate.json` and `candidate.json.sig`. The panel checks signature, channel, sequence floor, architecture, release version, digest and expiry within 30 days. A stable per-host bucket determines eligibility. Development versions without a comparable three-part version cannot report eligibility. The displayed checksum is the signed index’s claim until the bundle has been verified separately.

Use the [release staging procedure](../tools/release/README.md) with the same host ID, sequence floor, architecture and independently provisioned release key. Keep private signing keys off the target server. Review the staged bundle before scheduling an installation.

## Queue diagnostics

Large Stalwart responses are retried with smaller result pages. A single message that still exceeds the metadata limit produces HTTP 422 and a prompt to narrow the domain filter or inspect it locally. The panel never presents a partial recipient list as a complete message.
