# PHP 8.6 qualification and extension checks

## Inspect a server

Open **Tools & Settings → PHP Runtime Inventory → Compare required extensions**. Each column represents the CLI probe for one installed runtime. Missing means the probe ran and identified a required module as absent. Unknown means the probe could not confirm that module. Expand the affected version to review its errors, relevant package names and FPM service link.

Use the signed provider and the [maintenance procedure](PHP_SECURITY_MAINTENANCE.md) to review a repair. Check both SAPIs first. An enabled CLI module alone does not establish that a live pool loaded it. Confirm affected sites and recovery material before changing a shared runtime. After repair, validate the FPM configuration, review the matching service in Managed Services and repeat readiness and site checks. The inventory cannot install packages or disable required modules.

## Check supply

Run the following commands from the repository root with Python 3, curl and gpgv.

```sh
python3 -m unittest discover -s tools/php86
python3 tools/php86/supply.py
```

A cached review accepts `--cache DIRECTORY` with InRelease, amd64.xz and arm64.xz from the same snapshot. The verifier uses the pinned Surý key, the signed Resolute release and the recorded sizes and SHA-256 digests for both package indexes. It rejects stale metadata, mismatched core versions, unstable CLI versions and missing packages. The 14-day window bounds stale input for this diagnostic. A supply report always leaves hosting eligibility false.

## Rehearse a candidate

With Bash 5 and Multipass available, run `bash tools/php86/qualify.sh`. It creates a new Ubuntu 26.04 guest for the local architecture. The ownership marker controls cleanup. It installs the baseline first using the existing fresh-install PCRE2 policy. Only the guest can select the named candidate PHP packages using a temporary APT preference. A simulation must show only new candidate packages from the signed Resolute repository.

The guest validates each PHP CLI version and FPM configuration before a boot cycle. After boot, real FastCGI and CLI requests check the required modules and APCu for all four PHP versions. No panel credentials are needed. Never run the guest probe on an installed host.

## Promotion boundary

The installed profile and all hosting choices remain 8.3, 8.4 and 8.5. Internal tools remain on 8.5. This diagnostic does not promote 8.6 or change the permanent repository preferences. Promotion needs matching native checks on both architectures, reviewed runtime descriptors, isolated site pools, plan controls, WordPress and Laravel deployment tests, recovery drills and the normal signed release qualification.
