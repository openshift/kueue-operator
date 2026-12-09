"""Offline tests; never invoke oc, access credentials, or contact a cluster."""

import copy
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts" / "prepare_manifests.py"
spec = importlib.util.spec_from_file_location("prepare_cert_manager", SCRIPT)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


def fixture():
    documents = {
        name: {"apiVersion": "test/v1", "kind": kind, "metadata": {"name": "test"}}
        for name, kind in module.FILES.items()
    }
    documents["03-placement.yaml"]["spec"] = {"predicates": [
        {"requiredClusterSelector": {"labelSelector": {"matchLabels": {"cert-manager": "enabled"}}}},
        {"requiredClusterSelector": {"labelSelector": {"matchLabels": {"env": "test"}}}},
    ]}
    documents["04-addontemplate.yaml"]["spec"] = {"agentSpec": {"workload": {
        "manifests": [{"kind": "Subscription", "spec": {
            "name": "openshift-cert-manager-operator", "channel": "future-channel",
            "source": "custom-catalog", "installPlanApproval": "Automatic",
        }}],
        "manifestConfigs": [{"resourceIdentifier": {"name": "operator"},
                             "feedbackRules": [{"type": "JSONPaths"}]}],
    }}}
    return documents


class PreparationTests(unittest.TestCase):
    def test_relocates_feedback_without_mutating_input(self):
        original = fixture()
        before = copy.deepcopy(original)
        prepared = module.prepare(original, "spoke-example", "Manual")
        agent = prepared["04-addontemplate.yaml"]["spec"]["agentSpec"]
        self.assertNotIn("manifestConfigs", agent["workload"])
        self.assertEqual(agent["manifestConfigs"],
                         original["04-addontemplate.yaml"]["spec"]["agentSpec"]["workload"]["manifestConfigs"])
        self.assertEqual(original, before)

    def test_already_fixed_upstream_is_accepted(self):
        original = fixture()
        agent = original["04-addontemplate.yaml"]["spec"]["agentSpec"]
        agent["manifestConfigs"] = agent["workload"].pop("manifestConfigs")
        prepared = module.prepare(original, "spoke-example", "Automatic")
        self.assertEqual(agent, prepared["04-addontemplate.yaml"]["spec"]["agentSpec"])

    def test_both_feedback_locations_are_rejected(self):
        original = fixture()
        original["04-addontemplate.yaml"]["spec"]["agentSpec"]["manifestConfigs"] = []
        with self.assertRaisesRegex(ValueError, "both locations"):
            module.prepare(original, "spoke-example", "Manual")

    def test_every_or_predicate_is_scoped_and_existing_selectors_preserved(self):
        prepared = module.prepare(fixture(), "exact-target", "Manual")
        predicates = prepared["03-placement.yaml"]["spec"]["predicates"]
        self.assertEqual(len(predicates), 2)
        for predicate in predicates:
            selector = predicate["requiredClusterSelector"]["labelSelector"]
            self.assertEqual(selector["matchExpressions"][-1],
                             {"key": "name", "operator": "In", "values": ["exact-target"]})
        self.assertEqual(predicates[0]["requiredClusterSelector"]["labelSelector"]["matchLabels"],
                         {"cert-manager": "enabled"})

    def test_explicit_approval_does_not_pin_channel_or_catalog(self):
        for approval in ("Manual", "Automatic"):
            prepared = module.prepare(fixture(), "target", approval)
            subscription = prepared["04-addontemplate.yaml"]["spec"]["agentSpec"]["workload"]["manifests"][0]
            self.assertEqual(subscription["spec"]["installPlanApproval"], approval)
            self.assertEqual(subscription["spec"]["channel"], "future-channel")
            self.assertEqual(subscription["spec"]["source"], "custom-catalog")

    def test_invalid_target_policy_and_package_are_rejected(self):
        for target in ("", "UPPERCASE", "../escape", "x" * 254):
            with self.assertRaises(ValueError):
                module.prepare(fixture(), target, "Manual")
        with self.assertRaises(ValueError):
            module.prepare(fixture(), "target", "anything")
        original = fixture()
        original["04-addontemplate.yaml"]["spec"]["agentSpec"]["workload"]["manifests"][0]["spec"]["name"] = "other"
        with self.assertRaisesRegex(ValueError, "unexpected operator"):
            module.prepare(original, "target", "Manual")

    def test_missing_predicates_or_duplicate_subscriptions_are_rejected(self):
        original = fixture()
        original["03-placement.yaml"]["spec"]["predicates"] = []
        with self.assertRaisesRegex(ValueError, "explicit predicates"):
            module.prepare(original, "target", "Manual")
        original = fixture()
        manifests = original["04-addontemplate.yaml"]["spec"]["agentSpec"]["workload"]["manifests"]
        manifests.append(copy.deepcopy(manifests[0]))
        with self.assertRaisesRegex(ValueError, "exactly one"):
            module.prepare(original, "target", "Manual")

    def test_cli_writes_only_four_files_and_refuses_overwrite(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "source"
            source.mkdir()
            for filename, document in fixture().items():
                (source / filename).write_text(yaml.safe_dump(document))
            output = Path(tmp) / "prepared"
            command = [sys.executable, str(SCRIPT), "--source", str(source),
                       "--output", str(output), "--cluster", "target", "--approval", "Manual"]
            result = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout)["cluster"], "target")
            self.assertEqual({p.name for p in output.iterdir()}, set(module.FILES))
            before = {p.name: p.read_bytes() for p in output.iterdir()}
            repeat = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(repeat.returncode, 0)
            self.assertEqual(before, {p.name: p.read_bytes() for p in output.iterdir()})

    def test_cli_rejects_extra_documents_before_creating_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "source"
            source.mkdir()
            (source / "01-namespace.yaml").write_text("kind: Namespace\n---\nkind: Secret\n")
            output = Path(tmp) / "prepared"
            result = subprocess.run([sys.executable, str(SCRIPT), "--source", str(source),
                                     "--output", str(output), "--cluster", "target", "--approval", "Manual"],
                                    text=True, capture_output=True, timeout=10)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(output.exists())

    def test_smoke_asset_has_no_fixed_namespace_or_external_issuer(self):
        with (ROOT / "assets" / "smoke-test.yaml").open() as stream:
            issuer, certificate = list(yaml.safe_load_all(stream))
        self.assertEqual(issuer["spec"], {"selfSigned": {}})
        self.assertEqual(certificate["spec"]["dnsNames"], ["smoke-test.example.invalid"])
        self.assertEqual(certificate["spec"]["issuerRef"]["kind"], "Issuer")
        for document in (issuer, certificate):
            self.assertNotIn("namespace", document["metadata"])
            self.assertNotEqual(document["kind"], "Namespace")

    def test_portable_skill_frontmatter_and_project_registration(self):
        frontmatter = (ROOT / "SKILL.md").read_text().split("---", 2)[1]
        metadata = yaml.safe_load(frontmatter)
        self.assertEqual(metadata["name"], ROOT.name)
        self.assertLessEqual(len(metadata["description"]), 1024)
        settings_dir = ROOT.parent / ".pi"
        settings = json.loads((settings_dir / "settings.json").read_text())
        self.assertIn(ROOT, [(settings_dir / path).resolve() for path in settings["skills"]])


if __name__ == "__main__":
    unittest.main()
