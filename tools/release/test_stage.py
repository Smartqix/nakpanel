import hashlib
import io
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import stage

NAME = "nakpanel-29.0.0-linux-arm64"
COMMIT = "b" * 40


class TestReleaseStage(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.root = Path(d.name)
        self.archive = self.root / "candidate.tar.gz"
        self.dest = self.root / "stage"
        self.dest.mkdir(mode=0o700)
        self.write()

    def write(self, entries=(("VERSION", tarfile.REGTYPE),)):
        with tarfile.open(self.archive, "w:gz") as tar:
            for name, kind in entries:
                item = tarfile.TarInfo(NAME + "/" + name)
                item.mode = 0o6755
                item.type = kind
                item.size = 1 if kind == tarfile.REGTYPE else 0
                tar.addfile(item, io.BytesIO(b"1"))

    def run_stage(self, digest=None):
        return stage.stage(str(self.archive), self.dest, Path("test.pub"), "29.0.0", "arm64", COMMIT,
                           digest or hashlib.sha256(self.archive.read_bytes()).hexdigest())

    def test_stage_and_preserve_previous(self):
        with patch.object(stage, "verify_bundle", return_value={"commit": COMMIT}):
            installed = self.run_stage()
            self.assertEqual((installed / "VERSION").stat().st_mode & 0o7777, 0o755)
            with self.assertRaises(ValueError):
                self.run_stage()
            self.assertEqual((installed / "VERSION").read_bytes(), b"1")

    def test_unapproved_archive_and_manifest(self):
        with self.assertRaises(ValueError):
            self.run_stage("1" * 64)
        with self.assertRaises(FileNotFoundError):
            self.run_stage()
        with patch.object(stage, "verify_bundle", return_value={"commit": "c" * 40}):
            with self.assertRaises(ValueError):
                self.run_stage()
        self.assertEqual(list(self.dest.iterdir()), [])

    def test_unsafe_members_rejected_before_verification(self):
        for members in [[("../other", tarfile.REGTYPE)], [("bin", tarfile.SYMTYPE)],
                        [("file", tarfile.REGTYPE)] * 2, [("file", tarfile.LNKTYPE)]]:
            self.write(members)
            with patch.object(stage, "verify_bundle") as verify, self.assertRaises(ValueError):
                self.run_stage()
            verify.assert_not_called()
        self.assertEqual(list(self.dest.iterdir()), [])

    def test_private_path_and_trusted_transport(self):
        self.dest.chmod(0o755)
        with self.assertRaises(ValueError):
            self.run_stage()
        for source in ("http://mirror.test/", "https://user@mirror.test/", "file:///tmp/mirror"):
            with self.assertRaises(ValueError):
                stage.download(source, self.root / "output", "a"*64)
