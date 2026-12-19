# Operator release staging

Use a trusted checkout, Python 3.10+ and OpenSSL. Select the channel by supplying an approved HTTPS mirror URL or a locally transferred archive. Obtain the approved version, full commit, archive SHA-256 and trusted public key independently. Never run a verifier shipped inside an untrusted download.

    install -d -m 700 "$HOME/nakpanel-staging"
    python3 -IB tools/release/stage.py "$ARCHIVE" \
      --public-key "$TRUSTED_KEY" --version "$VERSION" --architecture amd64 \
      --commit "$COMMIT" --sha256 "$SHA256" --staging "$HOME/nakpanel-staging"

Use a local private filesystem and a single writer. The tool rejects redirects, development signatures, extra files, symlinks, mismatched platforms and unexpected revisions. It prints the final directory only after the [release verifier](../../deploy/release/README.md) accepts the staged tree. Both architectures use the same procedure. Test changes with `python3 -B -m unittest discover -s tools/release`.

Staging never executes the archive. Qualify the exact build in an isolated guest first. Before installing on Ubuntu 26.04, verify a recoverable backup, check runtime enrollment, schedule an upgrade window and use the trusted installation procedure. Recheck health, the installed commit and the agent before continuing to another host.

## Signed channels and staged rollout

Publish a candidate or stable channel from a trusted signing workstation. Place the production-signed release archives alongside the signed index on an HTTPS mirror or in a local directory. Filenames follow `nakpanel-VERSION-linux-ARCH.tar.gz`. Supply one or both supported architectures. Replace every placeholder in this example and choose an expiry within 30 days.

```json
{
  "schema": "nakpanel.channel.v1",
  "channel": "stable",
  "sequence": 42,
  "expires": "YYYY-MM-DDT00:00:00Z",
  "rollout": 10,
  "version": "1.2.3",
  "commit": "full lowercase 40-character source commit",
  "archives": {"amd64":"lowercase 64-character archive SHA-256"}
}
```

Every change requires a higher sequence number and a new signature. Use an independently controlled channel signing key. Publish the signature at the index path with .sig appended.

    openssl dgst -sha256 -sign "$CHANNEL_PRIVATE_KEY" -out stable.json.sig stable.json

Run channel.py on the trusted deployment controller. Pin both public keys independently. Keep the last approved sequence per channel outside the mirror and pass it as the minimum. Record an increased sequence after accepting each verified update. A lower local floor can admit an older, still valid rollout. Supply the actual installed version and a stable opaque deployment ID for the intended host. The tool computes the host's cohort locally. It sends no host identifier.

    python3 -IB tools/release/channel.py https://mirror.example.org/releases/stable.json \
      --name stable --channel-key "$CHANNEL_PUBLIC_KEY" --min-sequence 42 \
      --host-id host-17 --installed 1.2.2 --architecture amd64

Only an eligible host may stage the build. Append `--stage "$HOME/nakpanel-staging" --release-key "$TRUSTED_KEY"` to run the existing full bundle verifier. A held or current host fetches no archive. A downgrade, expired feed, invalid signature or missing architecture fails the check. Keep each version immutable. After verifying a pilot group, increase rollout toward 100 percent. Publish zero to pause further staging. Previously staged or installed releases require separate operator action. The command never installs a build, modifies a service or migrates a database.
