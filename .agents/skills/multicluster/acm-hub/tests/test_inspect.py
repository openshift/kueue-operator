"""Offline tests: these never invoke oc or change a cluster."""

import importlib.util
import subprocess
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "discover_hub.py"
spec = importlib.util.spec_from_file_location("acm_hub_inspect", SCRIPT)
discovery = importlib.util.module_from_spec(spec)
spec.loader.exec_module(discovery)


class DiscoveryTests(unittest.TestCase):
    def test_cli_help_does_not_require_cluster_access(self):
        result = subprocess.run([sys.executable, str(SCRIPT), "--help"],
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--context", result.stdout)

    def test_package_channels_are_discovered_not_hardcoded(self):
        result = discovery.package_summary({
            "metadata": {"name": "advanced-cluster-management"},
            "status": {"catalogSource": "custom-catalog", "catalogSourceNamespace": "catalogs",
                       "defaultChannel": "release-example", "channels": [
                           {"name": "release-example", "currentCSV": "acm.v99.0.0",
                            "currentCSVDesc": {"version": "99.0.0"}}]},
        })
        self.assertEqual(result["catalogSource"], "custom-catalog")
        self.assertEqual(result["catalogSourceNamespace"], "catalogs")
        self.assertEqual(result["channels"][0]["currentCSV"], "acm.v99.0.0")

    def test_registration_fingerprint_is_stable_and_detects_changes(self):
        first = {"metadata": {"name": "klusterlet", "uid": "original"},
                 "spec": {"clusterName": "example", "namespace": "agent"}}
        reordered = {**first, "spec": {"namespace": "agent", "clusterName": "example"}}
        changed = {**first, "spec": {**first["spec"], "clusterName": "different"}}
        self.assertEqual(discovery.registration(first)["specSHA256"],
                         discovery.registration(reordered)["specSHA256"])
        self.assertNotEqual(discovery.registration(first)["specSHA256"],
                            discovery.registration(changed)["specSHA256"])
        self.assertEqual(discovery.registration(first)["uid"], "original")

    def test_registration_does_not_emit_arbitrary_spec_values(self):
        result = discovery.registration({"metadata": {"name": "klusterlet"},
                                         "spec": {"unexpectedSensitiveValue": "do-not-print"}})
        self.assertNotIn("do-not-print", str(result))

    @patch.object(discovery.subprocess, "run")
    def test_context_is_pinned_and_command_has_timeouts(self, run):
        run.return_value = subprocess.CompletedProcess([], 0, "{}\n", "")
        self.assertEqual(discovery.run_oc(["get", "nodes"], "approved-context"), "{}")
        self.assertEqual(run.call_args.args[0], ["oc", "--request-timeout=30s", "--context",
                                               "approved-context", "get", "nodes"])
        self.assertEqual(run.call_args.kwargs["timeout"], 45)

    @patch.object(discovery.subprocess, "run")
    def test_permission_errors_are_not_treated_as_absence(self, run):
        run.return_value = subprocess.CompletedProcess([], 1, "", "Forbidden")
        with self.assertRaisesRegex(RuntimeError, "Forbidden"):
            discovery.run_oc(["get", "nodes"], "approved-context")


if __name__ == "__main__":
    unittest.main()
