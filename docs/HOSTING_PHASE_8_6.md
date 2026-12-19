# Optional PHP 8.6 hosting and extension management

## Enroll a host

Start with a completed Ubuntu 26.04 Surý installation running the matching verified release. Keep PHP 8.3, 8.4 and 8.5 installed and healthy. Panel tools use PHP 8.5 and the default site runtime remains 8.4. Review current backups and schedule a maintenance window. From the verified bundle, run

```sh
sudo bash deploy/install/php86-enable.sh --yes
```

The command checks the installed platform and both PHP interfaces, refreshes the signed Resolute source and simulates adding the named PHP 8.6 packages. It rejects upgrades, removals, other package changes, inconsistent versions and unexpected origins. It installs the selected versions, checks the extension directory, validates CLI and FPM and records the four-version profile. The separate APT preference covers only those named packages. A repeated command on an enrolled host rechecks the runtimes.

If installation stops after APT changes, review the transaction and restore from recovery material as needed. The command refuses to adopt a partial or pre-existing 8.6 package set. Keep the [PHP maintenance procedure](PHP_SECURITY_MAINTENANCE.md) and check all four versions when servicing an enrolled host. Baseline-only maintenance rehearsals do not qualify a four-version host.

Open **Tools & Settings → PHP Runtime Inventory**. PHP 8.6 becomes available after the agent verifies trusted paths, the declared version, required CLI and FPM modules, OPcache and isolated pool startup. Enable it explicitly in the appropriate service plan, wait for synchronization, then choose it for a website or managed deployment. Enrollment leaves existing plans and sites unchanged.

Before restoring a server archive from an enrolled host, enroll and check the recovery host too. A target missing a ready source runtime or an execution requirement will fail restore preflight. Check APCu settings independently on a replacement host.

## Manage extensions

Expand a runtime or open **Compare required extensions**. Each table reports the module inventory for one interface. Missing identifies a required module absent from a completed probe. Unknown indicates that the probe could not confirm its status. For required modules, inspect the listed packages and use the signed provider maintenance procedure. The panel keeps required modules protected.

An administrator can enable or disable the packaged APCu extension per PHP version. Confirm the password within ten minutes of the change. The action applies to CLI and FPM together and restarts the running shared service and matching dedicated site pools. Schedule this around ongoing work. Long-running CLI workers retain their previous configuration until restarted. Track the action in Tasks, refresh the inventory and verify affected sites. The agent rejects mismatched CLI and FPM states and attempts to restore the previous setting if a change fails. Review any rollback error before retrying.

## Local qualification

Run these checks from the repository root with Python 3, curl, gpgv, Bash 5 and Multipass.

```sh
python3 -m unittest discover -s deploy/install -p 'test_php86_plan.py'
python3 -m unittest discover -s tools/php86
python3 tools/php86/supply.py
bash tools/php86/qualify.sh
```

The supply diagnostic checks the pinned key and signed Resolute metadata for amd64 and arm64. A cached review accepts `--cache DIRECTORY` containing InRelease, amd64.xz and arm64.xz from a single snapshot. The diagnostic alone never confers hosting eligibility.

The disposable Multipass check installs the baseline, seeds a guest-only platform record, runs enrollment twice and verifies all four CLI and FastCGI interfaces before and after reboot. This covers the local architecture only.

For the signed site rehearsal, first complete the normal signed baseline gate on an owned disposable guest. Keep its Phase 30 plain managed application, live WordPress website and isolated second subscription. Run the following from the host after loading the private qualification environment and obtaining a fresh administrator curl cookie jar for `https://$(vm_ip):7443`. Complete two-factor verification first. Keep the jar private and remove it after the rehearsal.

```sh
NAKPANEL_PHP86_COOKIES=/absolute/path/to/admin.cookies bash tools/php86/hosting.sh
```

The script verifies guest ownership and release identity, enrolls the host from its signed bundle, changes the Phase 30 plan, switches WordPress, redeploys the known-good managed commit, tests tenant boundaries and APCu, then restores WordPress files and MariaDB from a site backup. It leaves those fixtures on PHP 8.6. Run Laravel deployment and full server recovery checks separately. Record results per architecture and distinguish local results from hosted qualification.
