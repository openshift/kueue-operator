import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import yaml


SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "render_smoke.py"


class TestSmoke(unittest.TestCase):
    def render(self, path, frameworks):
        return subprocess.run(
            [sys.executable, str(SCRIPT), "--namespace", "custom-ns", "--local-queue", "custom-queue",
             "--frameworks", frameworks, "--output-dir", str(path)],
            capture_output=True, text=True, timeout=10,
        )

    def test_only_enabled_frameworks_with_explicit_scope_and_unique_names(self):
        with tempfile.TemporaryDirectory() as tmp:
            names = set()
            for run in ("one", "two"):
                output = Path(tmp) / run
                result = self.render(output, "BatchJob,LeaderWorkerSet")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual({p.name for p in output.iterdir()}, {"BatchJob.yaml", "LeaderWorkerSet.yaml"})
                for file in output.iterdir():
                    doc = yaml.safe_load(file.read_text())
                    metadata = doc["metadata"]
                    self.assertEqual(metadata["namespace"], "custom-ns")
                    self.assertEqual(metadata["labels"]["kueue.x-k8s.io/queue-name"], "custom-queue")
                    self.assertNotIn(metadata["name"], names)
                    names.add(metadata["name"])

    def test_rejects_unknown_framework_and_existing_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "smoke"
            self.assertNotEqual(self.render(output, "BatchJob,Other").returncode, 0)
            self.assertFalse(output.exists())
            result = self.render(output, "BatchJob")
            self.assertEqual(result.returncode, 0, result.stderr)
            before = (output / "BatchJob.yaml").read_bytes()
            self.assertNotEqual(self.render(output, "BatchJob").returncode, 0)
            self.assertEqual((output / "BatchJob.yaml").read_bytes(), before)
