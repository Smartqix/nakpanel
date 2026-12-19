# Third-party extension publishing

An operator can trust one external publisher. This is disabled until a publisher key is enrolled. The panel verifies a local catalog for each listing and download. It never fetches, extracts, installs or runs the extensions. A verified signature authenticates the publisher. Review any executable content separately before deployment to an isolated external host.

## Publisher

Prepare a clean directory containing the ZIPs and a UTF-8 catalog.json. Each package needs a unique ID starting with `partner-`, followed by 2–43 lowercase ASCII letters, numbers or hyphens. Name the ZIP after its ID. Include a non-empty README.md at its root. Limit each archive to 2 MiB, 128 entries and 16 MiB uncompressed. Do not include symlinks, absolute paths, duplicate names or encrypted entries. Use one to eight packages. For example, replace the expiry and digest in this template with real values. Set an expiry in the next 90 days and publish a new signature before it lapses.

```json
{
  "schema": "nakpanel.extensions.v1",
  "publisher": "Example Reports",
  "expires": "YYYY-MM-DDT00:00:00Z",
  "packages": [{
    "id": "partner-reports",
    "name": "Usage reports",
    "version": "1.2.0",
    "description": "Produce a weekly traffic summary.",
    "requires": "Python 3.10",
    "sha256": "lowercase SHA-256 digest of partner-reports.zip"
  }]
}
```

Sign the exact file on the publisher's trusted system with an Ed25519 signing key. Distribute the public key through a separate verified channel. Keep the private key outside the directory.

    openssl pkeyutl -sign -rawin -inkey "$PUBLISHER_PRIVATE_KEY" -in feed/catalog.json -out feed/catalog.sig
    openssl pkey -in "$PUBLISHER_PRIVATE_KEY" -pubout -out publisher.pem

## Operator

Verify the public key independently. From a trusted Nakpanel checkout, run

    go run ./tools/catalog -dir ./feed -key ./publisher.pem

Review the printed package list and check the archives independently. On the Ubuntu 26.04 panel host, install only the reviewed catalog.json, catalog.sig and named ZIPs under /etc/nakpanel/extensions. Keep the directory and files root-owned, readable by the nakpanel group and unwritable by the service. Enroll the verified public key separately at /etc/nakpanel/extension-publisher.pem with the same ownership. Do not accept a key from the feed. To disable, remove the key. During replacement, disable the feed first or promote a prepared directory as a unit. Recheck **Tools & Settings → Extensions** as administrator. Any signature, expiry, archive or metadata failure pauses all external downloads. Built-in packages remain available. Installing a downloaded package and providing credentials are separate operator decisions.

    go test ./internal/control/integrations ./internal/control/http -run 'Publisher|ExtensionCatalog'
