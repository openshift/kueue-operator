"""Keep the standalone JobSet and LWS preparation workflows aligned."""

import ast
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[1]
ADDONS = ("jobset-addon", "lws-addon")
CONFIG = {"ADDON", "PACKAGE", "NAMESPACE", "OPERATOR_KIND", "CHANNEL_VARIABLE"}


class TestAddonParity(unittest.TestCase):
    def test_only_operator_constants_differ(self):
        def normalized(addon):
            tree = ast.parse((ROOT / addon / "scripts" / "prepare_manifests.py").read_text())
            for node in tree.body:
                if isinstance(node, ast.Assign) and any(
                    isinstance(target, ast.Name) and target.id in CONFIG for target in node.targets
                ):
                    node.value = ast.Constant(None)
            return ast.dump(tree)

        self.assertEqual(*(normalized(addon) for addon in ADDONS))

    def test_activation_file_is_separate_for_both_addons(self):
        for addon in ADDONS:
            with self.subTest(addon=addon), tempfile.TemporaryDirectory() as tmp:
                checkout = ROOT / addon
                fixture = runpy.run_path(str(checkout / "tests" / "test_prepare.py"))["fixture"]
                source, stage, activation = (Path(tmp) / name for name in ("source", "stage", "activation"))
                source.write_text(yaml.safe_dump_all(fixture()))
                result = subprocess.run(
                    [sys.executable, str(checkout / "scripts" / "prepare_manifests.py"),
                     "--source", str(source), "--output", str(stage),
                     "--activation-output", str(activation), "--cluster", "target", "--approval", "Manual"],
                    capture_output=True, text=True, timeout=10,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertCountEqual(
                    [doc["kind"] for doc in yaml.safe_load_all(stage.read_text())],
                    ["Placement", "AddOnTemplate", "AddOnDeploymentConfig"],
                )
                self.assertEqual(
                    [doc["kind"] for doc in yaml.safe_load_all(activation.read_text())],
                    ["ClusterManagementAddOn"],
                )
