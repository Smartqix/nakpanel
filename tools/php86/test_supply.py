from datetime import datetime, timedelta, timezone
from email.utils import format_datetime
from hashlib import sha256
import lzma
import unittest

import supply


class SupplyTests(unittest.TestCase):
    def setUp(self):
        self.now = datetime.now(timezone.utc)
        self.release = ("Origin: deb.sury.org\nSuite: resolute\nCodename: resolute\n"
                        f"Date: {format_datetime(self.now)}\nArchitectures: amd64 arm64\n"
                        "SHA256:\n " + "b"*64 + " 512 main/binary-arm64/Packages.xz\n")
        self.packages = {n: "8.6.1-1+debsuryorg26.04.1+1" for n in supply.REQUIRED}

    def inspect(self, arch="arm64", corrupt=False):
        raw = lzma.compress("".join(f"Package: php8.6-{n}\nVersion: {v}\nArchitecture: {arch}\nSHA256: {'0'*64}\n\n"
                                    for n, v in self.packages.items()).encode())
        return supply.inventory(raw, "arm64", "0"*64 if corrupt else sha256(raw).hexdigest(), len(raw))

    def test_release(self):
        self.assertEqual(supply.index_metadata(self.release, "arm64", self.now)[2], 512)
        for bad in [self.release.replace('resolute', 'noble'), self.release.replace("arm64/", "amd64/"),
                    self.release + self.release.split("SHA256:\n")[1]]:
            with self.assertRaises(ValueError):
                supply.index_metadata(bad, "arm64", self.now)
        with self.assertRaises(ValueError):
            supply.index_metadata(self.release, "arm64", self.now + timedelta(days=15))

    def test_integrity_and_arch(self):
        self.assertEqual(self.inspect(), self.packages)
        with self.assertRaises(ValueError):
            self.inspect(corrupt=True)
        with self.assertRaises(ValueError):
            self.inspect(arch="amd64")

    def test_incomplete(self):
        self.packages.pop("redis")
        with self.assertRaisesRegex(ValueError, "redis"):
            self.inspect()

    def test_version(self):
        self.packages["fpm"] = self.packages["fpm"].replace("8.6.1", "8.6.2")
        with self.assertRaisesRegex(ValueError, "differ"):
            self.inspect()
        self.packages["cli"] = "8.6.2~rc1-1+debsuryorg26.04.1+1"
        with self.assertRaisesRegex(ValueError, "stable"):
            self.inspect()
