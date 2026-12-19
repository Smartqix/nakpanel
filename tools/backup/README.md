# Incremental website snapshots

This optional operator command adds encrypted, deduplicated file snapshots with Restic. Keep the native `.nkbk` backup and restore procedure for the panel, tenant databases, mail, system configuration and full recovery. The script does not modify the site's files or publish a restored copy.

## Before use

* Use a root-controlled copy of this script on Ubuntu 26.04 Resolute and install the signed Ubuntu Restic package. Tested with Restic 0.18.1 on arm64. A trusted root-owned unpacked binary can be selected with `--restic /absolute/path/to/restic`.
* Use one empty mode 0700 state directory per website or selected subtree under `/var/backups` or `/mnt`. The private lab also allows `/var/lib/nakpanel-qualification`. All ancestors must be root-owned and protected from group and other writes. State includes the repository, source binding and complete snapshot IDs. Keep them together when copying recovery data.
* Provide a separate root-owned mode 0600 password file outside the state directory. Use a unique, strong password stored in a separate secure recovery location. Restic encrypts repository data. Staging and recovered files are plaintext. Use trusted, encrypted local storage with space for one entire source copy plus the repository and each restored copy. A local copy alone does not protect against server loss.
* Pick an exact path of the form `/home/nps34/domains/example.test/public_html` or a subdirectory such as `public_html/wp-content/uploads`. Only files and directories owned by the site's managed account, on one filesystem, are supported. Links (including Laravel storage links), special files, unsafe names and mixed ownership fail the operation. Select an eligible subtree when needed. A snapshot includes hidden files, which may contain sensitive data.

## Standalone local example

Run as root. Replace the site, storage, script and pre-provisioned password file paths before use.

```bash
umask 077
state=/var/backups/example-uploads
mkdir -m700 "$state"
snapshot() {
  /usr/bin/python3 -I /opt/nakpanel/tools/backup/site_snapshots.py \
    --site /home/nps34/domains/example.test/public_html/wp-content/uploads \
    --state "$state" --password-file /etc/nakpanel/example-uploads.password "$@"
}
snapshot init
snapshot backup
snapshot list
snapshot check
snapshot restore --snapshot "$FULL_SNAPSHOT_ID"
```

Initialize once. Subsequent `backup` calls use Restic parent snapshots and content deduplication. Each call reads and stages all selected files through pinned descriptors. Unchanged content adds no duplicate file data to the repository. This saves repository space but still requires local staging space and reads. A quiet website or a maintenance window gives the best consistency. Files and directories observed changing during the copy cause the command to fail. The command cannot provide a transactionally consistent database snapshot.

`list` shows complete snapshot IDs and parents. `check` runs Restic's full data verification. `restore` accepts only a complete 64-character ID, creates a new private `recovery-*` directory inside state and verifies restored file content. Review the returned directory as root. Recovered copies use private staging permissions and are for selective recovery. Reapply appropriate tenant ownership and permissions when publishing approved files separately.

The tool serializes operations for a repository. Nonzero exit means failure. Review failed operations before retrying. An interrupted backup can leave a private `source-files` staging directory. Verify that no operation is in progress and inspect it before cleanup. The standalone command leaves scheduling to the operator. Scheduled profiles below use dedicated repositories. Neither mode automatically prunes files or overwrites live content.

## Schedule an independent repository

The signed release includes the two scripts and both systemd unit templates. Installing the panel alone leaves this optional service off. Install or refresh the following files from a verified release as root on Ubuntu 26.04. First install the signed Ubuntu packages `restic` and `openssh-client`. The runner expects the standard local Nakpanel cluster and Unix socket with peer authentication as the nakpanel account.

```bash
install -d -m 0755 /usr/local/lib/nakpanel-incremental
install -m 0644 tools/backup/scheduled.py tools/backup/site_snapshots.py /usr/local/lib/nakpanel-incremental/
install -m 0644 tools/backup/nakpanel-incremental@.service tools/backup/nakpanel-incremental@.timer /etc/systemd/system/
systemctl daemon-reload
install -d -m 0700 /etc/nakpanel-incremental
mkdir -m 0700 /var/backups/example-uploads
```

Create `/etc/nakpanel-incremental/example.json` as root, mode 0600. Replace all examples, including the site ID from the panel and a unique random repository label from `openssl rand -hex 16`. Each website has one registered profile. Choose either the full eligible document root or one eligible subtree. Use a dedicated empty destination. Omit the entire `sftp` property for a local repository in the private state directory.

```json
{
  "site_id": 42,
  "site": "/home/nps34/domains/example.test/public_html/wp-content/uploads",
  "state": "/var/backups/example-uploads",
  "password_file": "/etc/nakpanel-incremental/example.password",
  "repository_id": "d79b12e5ae0564d3736b5889765b167c",
  "max_source_mb": 1024,
  "max_snapshots": 30,
  "sftp": {
    "host": "backup.example.net",
    "port": 22,
    "username": "example",
    "directory": "/archives/example",
    "identity_file": "/etc/nakpanel-incremental/example.identity",
    "known_hosts": "/etc/nakpanel-incremental/example.hosts"
  }
}
```

Keep the password, dedicated non-interactive SSH identity and known-hosts file outside state, root-owned mode 0600. Validate the SFTP host key independently and pin it in OpenSSH format. Use `[host]:port` for a nonstandard port. Use a dedicated restricted SFTP account with access only to its repository, a storage quota and independent deletion protection. The [Restic SFTP backend](https://restic.readthedocs.io/en/v0.18.1/030_preparing_a_new_repo.html#sftp) uses SSH with strict host verification and public-key authentication. Protect the profile, passwords, SSH material and state metadata (`source`, `operator-id`, `restic-id`, `snapshots/`) separately off-server. Refresh the metadata copy after each backup. Recovery after losing the panel host requires access to this material. Keep plaintext staging on trusted encrypted storage with space for twice the source size plus Restic temporary files, retained recoveries and any local repository.

```bash
runner=/usr/local/lib/nakpanel-incremental/scheduled.py
python3 -I -B "$runner" register example
systemctl enable --now nakpanel-incremental@example.timer
systemctl list-timers nakpanel-incremental@example.timer
```

Registration initializes and binds a new repository, leaving its schedule paused. Grant hosting, backups and incremental backups on the subscription plan. Administrators open **Tools & Settings → Server Backups → Incremental website backups**, choose every six hours, daily or weekly, and select **Enable**. Confirm the administrator password if prompted. Enabling makes the first run due immediately. **Run now** requests another run on the next timer poll. **Pause** leaves existing data in place and lets an active verification finish. Change frequency by pausing and enabling again. The timer checks every minute with jitter. Refresh the panel to see the next run and last successful verification in UTC. An overdue run can indicate a stopped timer. Review `journalctl -u nakpanel-incremental@example.service` privately for failures.

The runner rechecks site identity, plan permissions and active status before each due run. Plan revocation blocks the next run. Dedicated provider limits cover logical source size in MiB (1–102400), 100000 entries per run and snapshot count (1–1000), separate from customer-managed recovery points. Each run restores to private staging and compares paths, file types and SHA-256 hashes before approving the snapshot for recovery. A failed verification can occupy a repository slot without becoming an approved restore point. Capacity stops scheduling without deleting data. Monitor destination usage and over-limit failures independently.

```bash
python3 -I -B "$runner" list example
python3 -I -B "$runner" check example
python3 -I -B "$runner" restore example --snapshot "$FULL_SNAPSHOT_ID"
```

Use the restore instructions above to inspect recovered files. After panel recovery verify the site, owner, repository and active schedule before re-enabling any timer. For a server without the original panel, the profile's list, check and restore commands work from recovered metadata without database access. Check the underlying repository separately with Restic if the approval metadata is lost. Never fabricate approved IDs.

## Rotate storage without deleting previous snapshots

Pause the schedule, wait for any active run to finish and disable the previous timer with `systemctl disable --now nakpanel-incremental@example.timer`. Keep that profile, repository, state and password for recovery. Prepare a fresh profile named `example-next` with a different repository identifier, empty state directory, separate destination and new password for the same website. Run `python3 -I -B "$runner" rotate example-next --previous-id "$PREVIOUS_REPOSITORY_ID"`, using the previous profile’s repository label. This replaces the paused registration only if the current identifier still matches. Start the new timer and explicitly enable the paused schedule in the panel. The prior profile remains available for operator list, check and restore commands.

## Verification

Run `python3 -B -m unittest discover -s tools/backup` for ownership, path, device, race, capacity and special-file checks. Set `NAKPANEL_RESTIC_TEST_BIN` to an absolute path to Restic 0.18.1 and rerun the tests, then run `go test -count=1 ./tools/backup`. The local and loopback SFTP tests create disposable repositories, verify a parent snapshot, read back all data, restore an earlier revision without modifying the source, check capacity and reject an incorrect host pin. They use temporary paths and simulate the panel transport. Qualify the actual timer, profile, plan checks and independent storage on a disposable Ubuntu site before operating this on customer data.
