# Operator release staging

Use a trusted checkout, Python 3.10+ and OpenSSL. Select the channel by supplying an approved HTTPS mirror URL or a locally transferred archive. Obtain the approved version, full commit, archive SHA-256 and trusted public key independently. Never run a verifier shipped inside an untrusted download.

    install -d -m 700 "$HOME/nakpanel-staging"
    python3 -IB tools/release/stage.py "$ARCHIVE" \
      --public-key "$TRUSTED_KEY" --version "$VERSION" --architecture amd64 \
      --commit "$COMMIT" --sha256 "$SHA256" --staging "$HOME/nakpanel-staging"

Use a local private filesystem and a single writer. The tool rejects redirects, development signatures, extra files, symlinks, mismatched platforms and unexpected revisions. It prints the final directory only after the [release verifier](../../deploy/release/README.md) accepts the staged tree. Both architectures use the same procedure. Test changes with `python3 -B -m unittest discover -s tools/release`.

Staging never executes the archive. Qualify the exact build in an isolated guest first. Before installing on Ubuntu 26.04, verify a recoverable backup, check runtime enrollment, schedule an upgrade window and use the trusted installation procedure. Recheck health, the installed commit and the agent before continuing to another host.
