import datetime
import json
from pathlib import Path
import subprocess
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import channel


class TestChannel(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.path = self.root / "stable.json"
        self.key, self.public = self.root / "test.key", self.root / "test.pub"
        self.openssl("genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048", "-out", self.key)
        self.openssl("pkey", "-in", self.key, "-pubout", "-out", self.public)
        expiry = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=2)
        self.feed = dict(schema="nakpanel.channel.v1", channel="stable", sequence=7, rollout=100,
                         expires=expiry.strftime("%Y-%m-%dT%H:%M:%SZ"), version="2.10.0",
                         commit="a"*40, archives={"amd64": "f"*64})
        self.args = SimpleNamespace(channel_file=str(self.path), channel_key=self.public, name="stable",
                                    min_sequence=7, host_id="site-1", architecture="amd64", installed="2.9.0",
                                    stage=self.root, release_key=self.root / "release.pem")

    def openssl(self, *args):
        subprocess.run(["openssl", *args], check=True, capture_output=True)

    def publish(self, **kwargs):
        self.path.write_text(json.dumps(dict(self.feed, **kwargs)))
        self.openssl("dgst", "-sha256", "-sign", self.key, "-out", str(self.path)+".sig", self.path)

    def test_signature_expiry_and_target(self):
        self.publish()
        self.path.write_bytes(self.path.read_bytes()+b" ")
        with self.assertRaises(subprocess.CalledProcessError):
            channel.run(self.args)
        for invalid in [dict(rollout=True), dict(rollout=101), dict(sequence=6), dict(channel="candidate"),
                        dict(expires="2001-01-01T00:00:00Z"), dict(archives={"arm64":"a"*64}),
                        dict(version="1.0.0"), dict(url="https://other.test/")]:
            self.publish(**invalid)
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                channel.run(self.args)

    def test_progressive_staging(self):
        with patch.object(channel, "stage", return_value="staged") as stage:
            self.publish(rollout=0)
            self.assertEqual(channel.run(self.args)["state"], "held")
            self.publish(version="2.9.0")
            self.assertEqual(channel.run(self.args)["state"], "current")
            self.publish(rollout=50)
            self.args.stage = None
            states = []
            for i in range(12):
                self.args.host_id = f"host-{i}"
                state = channel.run(self.args)["state"]
                self.assertEqual(channel.run(self.args)["state"], state)
                states.append(state)
            self.assertEqual(set(states), {"eligible", "held"})
            stage.assert_not_called()
            self.args.stage = self.root
            self.publish()
            result = channel.run(self.args)
            self.assertEqual(result["state"], "staged")
            self.assertFalse(result["installed"])
            stage.assert_called_once_with(str(self.root / "nakpanel-2.10.0-linux-amd64.tar.gz"),
                                          self.root, self.args.release_key, "2.10.0", "amd64", "a"*40, "f"*64)
