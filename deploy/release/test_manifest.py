"""Exercise the actual release inventory writer on a disposable source tree."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


class BundleInventory(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.bundle = self.root / 'bundle'
        self.bundle.mkdir()
        self.assets = {'deploy/release/GO_VERSION': '1.26.12', 'deploy/install/install.sh': 'fixture',
                       'migrations/00001.sql': 'SELECT 1;'}
        self.assets.update({'tools/backup/'+name: 'fixture' for name in ('README.md', 'scheduled.py', 'site_snapshots.py', 'nakpanel-incremental@.service', 'nakpanel-incremental@.timer')})
        for path, content in self.assets.items():
            target = self.root / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content)

    def build(self):
        return subprocess.run([sys.executable, str(Path(__file__).with_name('manifest.py')),
                               self.root, self.bundle, '1.2.3', 'a' * 40, 'amd64', 'true'],
                              text=True, capture_output=True)

    def test_only_runtime_assets_and_sql_are_packaged(self):
        for name in ['tools/backup/secret', 'tools/backup/test_scheduled.py', 'deploy/.DS_Store', 'deploy/install/check_test.go',
                     'deploy/release/test_build.py', 'migrations/check_test.go']:
            (self.root / name).write_text('local fixture')
        result = self.build()
        self.assertEqual(result.returncode, 0, result.stderr)
        data = json.loads((self.bundle / 'manifest.json').read_text())
        self.assertEqual(set(data['files']), set(self.assets))

    def test_deployment_symlinks_are_rejected_before_signing(self):
        (self.root / 'deploy/install/link').symlink_to(self.root / 'deploy/install/install.sh')
        self.assertNotEqual(self.build().returncode, 0)
        self.assertFalse((self.bundle / 'manifest.json').exists())

    def test_rejects_operator_tool_link(self):
        tool = self.root / 'tools/backup/scheduled.py'
        tool.unlink()
        tool.symlink_to(self.root / 'deploy/install/install.sh')
        self.assertNotEqual(self.build().returncode, 0)
        self.assertFalse((self.bundle / 'manifest.json').exists())
