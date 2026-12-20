import hashlib
import os
import tempfile
import unittest
import quarantine


class QuarantineTests(unittest.TestCase):
    def test_relative_path_only(self):
        for name in ('../secret', 'a//b', '/outside', 'a/./b', 'x\ny', 'a/..', 'a/'*33+'b'):
            with self.assertRaises(ValueError):
                quarantine.validate_path(name)
        self.assertEqual(quarantine.validate_path('uploads/index.php'), ['uploads', 'index.php'])

    def test_reviewed_bytes_and_single_link(self):
        with tempfile.TemporaryDirectory() as tmp:
            with tempfile.NamedTemporaryFile(dir=tmp) as source:
                source.write(b'reviewed')
                source.flush()
                check = lambda value: quarantine.check_file(source.fileno(), os.getuid(), hashlib.sha256(value).hexdigest())
                check(b'reviewed')
                with self.assertRaises(ValueError):
                    check(b'different')
                os.link(source.name, tmp+'/alias')
                with self.assertRaises(ValueError):
                    check(b'reviewed')
