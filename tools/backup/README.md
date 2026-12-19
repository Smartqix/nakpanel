# Incremental website snapshots

This optional operator command adds encrypted, deduplicated file snapshots with Restic. Keep the native `.nkbk` backup and restore procedure for the panel, tenant databases, mail, system configuration and full recovery. The script does not modify the site's files or publish a restored copy.

## Before use

* Use a root-controlled copy of this script on Ubuntu 26.04 Resolute and install the signed Ubuntu Restic package. Tested with Restic 0.18.1 on arm64. A trusted root-owned unpacked binary can be selected with `--restic /absolute/path/to/restic`.
* Use one empty mode 0700 state directory per website or selected subtree under `/var/backups` or `/mnt`. The private lab also allows `/var/lib/nakpanel-qualification`. All ancestors must be root-owned and protected from group and other writes. State includes the repository, source binding and complete snapshot IDs. Keep them together when copying recovery data.
* Provide a separate root-owned mode 0600 password file outside the state directory. Use a unique, strong password stored in a separate secure recovery location. Restic encrypts repository data. Staging and recovered files are plaintext. Use trusted, encrypted local storage with space for one entire source copy plus the repository and each restored copy. A local copy alone does not protect against server loss.
* Pick an exact path of the form `/home/nps34/domains/example.test/public_html` or a subdirectory such as `public_html/wp-content/uploads`. Only files and directories owned by the site's managed account, on one filesystem, are supported. Links (including Laravel storage links), special files, unsafe names and mixed ownership fail the operation. Select an eligible subtree when needed. A snapshot includes hidden files, which may contain sensitive data.

## Example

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

The tool serializes operations for a repository. Nonzero exit means failure. Review failed operations before retrying. An interrupted backup can leave a private `source-files` staging directory. Verify that no operation is in progress and inspect it before cleanup. Retention, replication, cleanup, scheduling and alerts are operator-managed. There is no automatic pruning, remote backend configuration, panel UI or live overwrite.

## Verification

Run `python3 -B -m unittest discover -s tools/backup` for path, ownership, device, race and special-file tests. In an isolated Ubuntu guest, create two snapshots with an unchanged large file, a duplicate and a changed small file. Confirm that the second snapshot references the first and adds little data. Run `check` and restore each ID to separate staging directories. Verify each file's bytes and confirm that the live tree did not change. Reject attempts with another source path, an incorrect password or a symlink in the tree.
