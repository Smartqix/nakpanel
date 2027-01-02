import runpy
from pathlib import Path
import unittest

gate = runpy.run_path(str(Path(__file__).with_name("check-promotion.py")))


class Promotion(unittest.TestCase):
    def test_gate(self):
        sha = "f" * 40
        manifest = dict(commit=sha, development=False)
        run = dict(head_sha=sha, head_branch="main", event="push", path=".github/workflows/ci.yml",
                   conclusion="success", status="completed")
        jobs = [dict(name=name, conclusion="success") for name in gate["REQUIRED"]]
        verify = gate["eligible"]
        self.assertTrue(verify(sha, manifest, run, jobs))
        self.assertFalse(verify(sha, manifest, run, jobs[:-1]))
        for changed in [dict(development=True), dict(commit="a" * 40)]:
            self.assertFalse(verify(sha, manifest | changed, run, jobs))
        for changed in [dict(head_branch="dev"), dict(event="pull_request"), dict(path="other"),
                        dict(conclusion="failure"), dict(status="in_progress")]:
            self.assertFalse(verify(sha, manifest, run | changed, jobs))
