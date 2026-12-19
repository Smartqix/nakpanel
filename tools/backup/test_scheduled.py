"""No system services or real site files are required for these tests."""
import json
import os
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest import mock

import scheduled
import site_snapshots as snapshots


def fixture():
    return {
        "site_id": 42, "site": "/home/nps34/domains/example.test/public_html/uploads",
        "state": "/var/backups/example-uploads", "password_file": "/etc/example.password",
        "repository_id": "b" * 32, "max_source_mb": 4, "max_snapshots": 2,
    }


class ScheduleTest(unittest.TestCase):
    def test_service_can_drop_to_panel_account(self):
        unit = Path(__file__).with_name("nakpanel-incremental@.service").read_text()
        self.assertNotRegex(unit, r"(?m)^\s*User\s*=")
        for option in ("NoNewPrivileges=true", "RestrictSUIDSGID=true",
                       "ProtectSystem=strict", "ProtectHome=read-only"):
            self.assertIn(option, unit.splitlines())

    def test_reject_unsafe_profile(self):
        self.assertEqual(scheduled.binding(fixture())["document_root"],
                         "/home/nps34/domains/example.test/public_html")
        for field, invalid in (("site_id", 0), ("site_id", True), ("site", "/etc"),
                               ("repository_id", "abcd"), ("max_snapshots", 0),
                               ("max_source_mb", 102401), ("sftp", {}), ("command", "bad")):
            with self.subTest(field=field), self.assertRaises(ValueError):
                scheduled.binding(dict(fixture(), **{field: invalid}))

    def test_pinned_ssh_only(self):
        settings = {"username": "example", "host": "remote.example.test", "port": 22,
                    "directory": "/private/snapshots", "identity_file": "/id", "known_hosts": "/pin"}
        for field, invalid in (("host", "-oProxyCommand=test"), ("host", "demo@host"),
                               ("username", "bad@user"), ("port", 0), ("directory", "/a/../private"),
                               ("directory", "/data;test"), ("directory", "/x with spaces"),
                               ("sftp.command", "alternate")):
            with self.subTest(field=field), self.assertRaises(ValueError):
                snapshots.repository_args(Path("/var/backups/site"), dict(settings, **{field: invalid}))

    @mock.patch("scheduled.panel", return_value=0)
    @mock.patch("site_snapshots.run")
    def test_idle_timer_never_opens_source(self, run, panel):
        self.assertIsNone(scheduled.execute("poll", fixture()))
        run.assert_not_called()
        self.assertEqual(panel.call_args.args[0], "claim")

    @mock.patch("scheduled.panel", return_value=10)
    @mock.patch("site_snapshots.run", side_effect=ValueError("read error"))
    def test_failed_drill_reports_failure(self, run, panel):
        with self.assertRaises(ValueError):
            scheduled.execute("poll", fixture())
        self.assertEqual(panel.call_args.args[0], "finish")
        self.assertEqual(panel.call_args.args[1]["result"], "failed")

    def test_content_mismatch_fails_drill(self):
        with tempfile.TemporaryDirectory() as d:
            stage = Path(d) / "source"
            stage.mkdir()
            (stage / "example").write_bytes(b"expected")
            with self.assertRaises(ValueError):
                snapshots.drill(lambda *args: None, "a" * 64, d, stage)
            self.assertEqual(list(Path(d).iterdir()), [stage])

    @mock.patch("scheduled.panel")
    @mock.patch("site_snapshots.run")
    def test_rotation_requires_previous_id(self, run, panel):
        with self.assertRaises(ValueError):
            scheduled.execute("rotate", fixture(), previous_id=fixture()["repository_id"])
        run.assert_not_called()
        panel.assert_not_called()
        scheduled.execute("rotate", fixture(), previous_id="e" * 32)
        self.assertEqual(panel.call_args.args[0], "rotate")
        self.assertEqual(panel.call_args.args[1]["previous_id"], "e" * 32)

    def test_source_budget(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            src = root / "source"
            src.mkdir()
            (src / "sample").write_bytes(b"abc")
            fd = os.open(src, os.O_DIRECTORY)
            try:
                for limit in ([2, 4], [8, 0]):
                    with self.assertRaises(snapshots.CapacityError):
                        snapshots.collect(fd, root, os.geteuid(), src.stat().st_dev, budget=limit)
                self.assertFalse((root / "sample").exists())
            finally:
                os.close(fd)


@unittest.skipUnless(os.environ.get("NAKPANEL_RESTIC_TEST_BIN"), "requires a real Restic binary")
class RealResticTest(unittest.TestCase):
    def test_snapshots_restore_and_limit(self):
        # Run unprivileged without weakening the production checks. The only
        # replacements are host identity, OS paths and database transport.
        binary = Path(os.environ["NAKPANEL_RESTIC_TEST_BIN"]).resolve(strict=True)
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            src, state, secret = root / "files", root / "state", root / "pass"
            src.mkdir()
            state.mkdir()
            secret.write_text(os.urandom(32).hex())
            profile = dict(fixture(), state=str(state), password_file=str(secret))
            if "NAKPANEL_SFTP_TEST" in os.environ:
                profile["sftp"] = json.loads(os.environ["NAKPANEL_SFTP_TEST"])
                self.assertEqual(profile["sftp"]["host"], "127.0.0.1")
                self.assertGreater(profile["sftp"]["port"], 1024)
                self.assertEqual(profile["sftp"]["directory"], "/snapshots")
            (src / "images").mkdir()
            (src / "images/banner.png").write_bytes(os.urandom(512 << 10))
            (src / "index.html").write_text("first")
            finish = []

            def panel(op, payload):
                self.assertNotIn("password_file", payload)
                self.assertNotIn("sftp", payload)
                if op == "finish":
                    finish.append(payload)
                return 3 if op == "claim" else 0

            def local_path(name, **kwargs):
                return binary if name == "/usr/bin/restic" else Path(name)

            def source(_):
                return os.open(src, os.O_DIRECTORY), os.geteuid()

            # Only the test runner may replace the hard-coded production base.
            real_run = snapshots.run

            def local_run(args, **kwargs):
                args.state = str(state)
                with mock.patch.object(Path, "is_relative_to", autospec=True,
                                       side_effect=lambda path, base: path == state or str(path).startswith(str(base)+"/")):
                    return real_run(args, **kwargs)

            with mock.patch("scheduled.panel", side_effect=panel), \
                    mock.patch("site_snapshots.validate_platform"), \
                    mock.patch("site_snapshots.secure_path", side_effect=local_path), \
                    mock.patch("site_snapshots.source_fd", side_effect=source), \
                    mock.patch("site_snapshots.run", side_effect=local_run):
                scheduled.execute("register", profile)
                first = scheduled.execute("poll", profile)
                (src / "index.html").write_text("second")
                second = scheduled.execute("poll", profile)
                items = scheduled.execute("list", profile)
                self.assertEqual(len(items), 2)
                self.assertEqual(next(item for item in items if item["id"] == second["snapshot"])["parent"],
                                 first["snapshot"])
                self.assertTrue(scheduled.execute("check", profile)["verified"])
                result = scheduled.execute("restore", profile, first["snapshot"])
                restored = Path(result["recovered_to"])
                self.assertEqual((restored / "index.html").read_text(), "first")
                self.assertEqual((src / "index.html").read_text(), "second")
                self.assertEqual((restored / "images/banner.png").read_bytes(),
                                 (src / "images/banner.png").read_bytes())
                shutil.rmtree(restored)
                with self.assertRaises(snapshots.CapacityError):
                    scheduled.execute("poll", profile)
                self.assertEqual([i["result"] for i in finish], ["verified", "verified", "capacity"])
                self.assertFalse(any(state.glob("verify-*")))
                if "sftp" in profile:
                    self.assertFalse((state / "repository").exists())
                    invalid = root / "bad-known-hosts"
                    invalid.write_text("# missing pin\n")
                    profile["sftp"]["known_hosts"] = str(invalid)
                    with self.assertRaises(ValueError):
                        scheduled.execute("list", profile)
