#!/usr/bin/env python3
"""Assemble matching assets and manifest; only build.sh invokes this writer."""
import hashlib
import json
from pathlib import Path
import shutil
import sys

root, bundle, version, commit, architecture, development = sys.argv[1:]
root, bundle = Path(root), Path(bundle)
# Include the toolchain pin/verifier required by source and bundle installers.
# Every included installation/configuration asset has a signed digest.
exclude = shutil.ignore_patterns('multipass', '__pycache__', '*.pyc', '.DS_Store', '._*',
                                  '*_test.go', '*_test.php', '*_test.py', 'test_*.py')
for folder in ('deploy', 'migrations', 'tools', 'tools/backup'):
    if (root / folder).is_symlink():
        raise SystemExit(f'release source cannot be a symlink: {folder}')
# Preserve links so the inventory rejects them instead of following them.
shutil.copytree(root / 'deploy', bundle / 'deploy', symlinks=True, ignore=exclude)
# Operator tooling ships signed but activation is always explicit.
(bundle / 'tools/backup').mkdir(parents=True)
for name in ('README.md', 'scheduled.py', 'site_snapshots.py', 'nakpanel-incremental@.service', 'nakpanel-incremental@.timer'):
    asset = root / 'tools/backup' / name
    if asset.is_symlink() or not asset.is_file():
        raise SystemExit(f'expected a regular backup asset: {asset}')
    shutil.copy2(asset, bundle / 'tools/backup' / name)
(bundle / 'migrations').mkdir()
for migration in (root / 'migrations').glob('*.sql'):
    if migration.is_symlink() or not migration.is_file():
        raise SystemExit(f'expected a regular SQL migration: {migration}')
    shutil.copy2(migration, bundle / 'migrations' / migration.name)
manifest = dict(schema_version=1, version=version, commit=commit,
                go_toolchain='go' + (root/'deploy/release/GO_VERSION').read_text().strip(),
                cgo_enabled=False, os='linux', architecture=architecture,
                cpu_baseline={'amd64':'v1','arm64':'v8.0'}[architecture],
                development=development == 'true', files={})
for path in sorted(bundle.rglob('*')):
    if path.is_symlink():
        raise SystemExit(f'release assets cannot contain symlinks: {path}')
    if path.is_file():
        manifest['files'][path.relative_to(bundle).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
(bundle/'manifest.json').write_text(json.dumps(manifest, indent=2, sort_keys=True) + '\n')
