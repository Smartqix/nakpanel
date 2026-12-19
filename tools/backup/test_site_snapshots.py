"""Path confinement and failure tests. No privileges, real sites or live credentials required."""

import os
from pathlib import Path
import platform
import tempfile
import unittest
from unittest import mock

import site_snapshots as subject


class ScopeTest(unittest.TestCase):
    site = "/home/nps34/domains/current-bootstrap.test/public_html"

    def test_only_explicit_tenant_roots(self):
        self.assertEqual(subject.validate_site(self.site), "nps34")
        self.assertEqual(subject.validate_site(self.site + "/assets/uploads"), "nps34")
        for path in (
            "/home", self.site + "/", self.site + "//sub", self.site + "/../private",
            self.site + "/.env", self.site + "/--flag", self.site.replace("nps34", "root"),
            self.site.replace("current-bootstrap.test", "unrelated"),
            self.site.replace("public_html", "mail"), self.site.replace("/home", "/tmp"),
        ):
            with self.subTest(path=path), self.assertRaises(ValueError):
                subject.validate_site(path)

    def test_unsupported_os_refused_before_mutations(self):
        with mock.patch.object(platform, "freedesktop_os_release", return_value={
            "ID": "other", "VERSION_ID": "26.04", "VERSION_CODENAME": "resolute",
        }), mock.patch.object(os, "umask") as umask:
            with self.assertRaises(ValueError):
                subject.run(None)
            umask.assert_not_called()

    def test_snapshot_ids_are_exact(self):
        self.assertTrue(subject.SNAP.fullmatch("abcd" * 16))
        for value in ("latest", "../config", "12345678", "a" * 65, "?" * 64):
            self.assertFalse(subject.SNAP.fullmatch(value))


class CollectionTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.src = Path(tmp.name) / "source"
        self.out = Path(tmp.name) / "stage"
        self.src.mkdir()
        self.out.mkdir()
        self.fd = os.open(self.src, os.O_DIRECTORY)
        self.addCleanup(os.close, self.fd)
        self.uid = os.geteuid()
        self.dev = os.fstat(self.fd).st_dev

    def test_regular_nested_files(self):
        (self.src / "images").mkdir()
        (self.src / "images" / "binary").write_bytes(b"\x00\xff")
        (self.src / ".empty").touch()
        subject.collect(self.fd, self.out, self.uid, self.dev)
        self.assertEqual((self.out / "images" / "binary").read_bytes(), b"\x00\xff")
        self.assertEqual((self.out / ".empty").read_bytes(), b"")

    def test_does_not_follow_links(self):
        (self.src / "alias").symlink_to("../stage")
        with self.assertRaises(ValueError):
            subject.collect(self.fd, self.out, self.uid, self.dev)
        self.assertFalse((self.out / "alias").is_symlink())

    def test_rejects_hardlinks(self):
        (self.src / "a").touch()
        os.link(self.src / "a", self.src / "b")
        with self.assertRaises(ValueError):
            subject.collect(self.fd, self.out, self.uid, self.dev)

    def test_rejects_special_files(self):
        os.mkfifo(self.src / "fifo")
        with self.assertRaises(ValueError):
            subject.collect(self.fd, self.out, self.uid, self.dev)

    def test_rejects_wrong_owner_and_cross_device(self):
        (self.src / "file").touch()
        for uid, device in ((self.uid + 1, self.dev), (self.uid, self.dev + 1)):
            with self.subTest(uid=uid, device=device), self.assertRaises(ValueError):
                subject.collect(self.fd, self.out, uid, device)

    def test_rejects_concurrent_change(self):
        path = self.src / "file"
        path.write_bytes(b"test")
        original = os.open

        def mutate(name, *args, **kwargs):
            if name == "file":
                path.write_bytes(b"longer")
            return original(name, *args, **kwargs)

        with mock.patch.object(os, "open", side_effect=mutate), self.assertRaises(ValueError):
            subject.collect(self.fd, self.out, self.uid, self.dev)


if __name__ == "__main__":
    unittest.main()
