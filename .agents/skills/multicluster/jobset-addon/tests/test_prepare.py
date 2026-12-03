"""Offline tests: no cluster access, credentials, git fetch or gh calls."""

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
spec = importlib.util.spec_from_file_location("prepare_addon", SCRIPT)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


def fixture():
    docs = [{"apiVersion": "test/v1", "kind": kind, "metadata": {"name": name}}
            for kind, name in module.KINDS.items()]
    by_kind = {doc["kind"]: doc for doc in docs}
    for kind in ("Placement", "AddOnDeploymentConfig"):
        by_kind[kind]["metadata"]["namespace"] = "open-cluster-management"
    by_kind["Placement"]["spec"] = {"predicates": [
        {"requiredClusterSelector": {"labelSelector": {"matchLabels": {"opt-in": "enabled"}}}},
        {"requiredClusterSelector": {"labelSelector": {"matchLabels": {"env": "test"}}}},
    ]}
    by_kind["AddOnTemplate"]["spec"] = {"agentSpec": {
        "workload": {"manifests": [
            {"apiVersion": "operators.coreos.com/v1alpha1", "kind": "Subscription",
             "metadata": {"name": module.PACKAGE,
             "namespace": module.NAMESPACE}, "spec": {"name": module.PACKAGE,
             "channel": "reviewed-channel", "source": "reviewed-catalog",
             "installPlanApproval": "Automatic"}},
            {"apiVersion": "operator.openshift.io/v1", "kind": module.OPERATOR_KIND,
             "metadata": {"name": "cluster"}},
        ]},
        "manifestConfigs": [{"resourceIdentifier": {"resource": "subscriptions",
                             "name": module.PACKAGE, "namespace": module.NAMESPACE}}],
    }}
    return docs


def resource(docs, kind):
    return next(doc for doc in docs if doc["kind"] == kind)


def agent(docs):
    return resource(docs, "AddOnTemplate")["spec"]["agentSpec"]


class PreparationTests(unittest.TestCase):
    def test_all_or_predicates_scoped_without_mutating_input(self):
        original = fixture()
        before = copy.deepcopy(original)
        prepared = module.prepare(original, "spoke-example", "Manual")
        for predicate in resource(prepared, "Placement")["spec"]["predicates"]:
            selector = predicate["requiredClusterSelector"]["labelSelector"]
            self.assertTrue(selector["matchLabels"])
            self.assertEqual(selector["matchExpressions"][-1],
                             {"key": "name", "operator": "In", "values": ["spoke-example"]})
        self.assertEqual(original, before)

    def test_feedback_fixed_and_already_correct(self):
        for nested in (False, True):
            original = fixture()
            if nested:
                a = agent(original)
                a["workload"]["manifestConfigs"] = a.pop("manifestConfigs")
            prepared = module.prepare(original, "target", "Automatic")
            self.assertIn("manifestConfigs", agent(prepared))
            self.assertNotIn("manifestConfigs", agent(prepared)["workload"])

    def test_ambiguous_or_missing_feedback_rejected(self):
        for ambiguous in (True, False):
            docs = fixture()
            if ambiguous:
                agent(docs)["workload"]["manifestConfigs"] = []
            else:
                agent(docs).pop("manifestConfigs")
            with self.assertRaisesRegex(ValueError, "both locations|feedback missing"):
                module.prepare(docs, "target", "Manual")

    def test_policy_explicit_channel_and_catalog_preserved(self):
        for policy in ("Manual", "Automatic"):
            prepared = module.prepare(fixture(), "target", policy)
            subscription = agent(prepared)["workload"]["manifests"][0]["spec"]
            self.assertEqual(subscription["installPlanApproval"], policy)
            self.assertEqual(subscription["channel"], "reviewed-channel")
            self.assertEqual(subscription["source"], "reviewed-catalog")

    def test_invalid_target_and_policy_rejected(self):
        for target in ("", "UPPER", "../escape", "x" * 64, "dot.name"):
            with self.assertRaises(ValueError):
                module.prepare(fixture(), target, "Manual")
        with self.assertRaises(ValueError):
            module.prepare(fixture(), "target", "unknown")

    def test_unexpected_input_rejected(self):
        cases = []
        docs = fixture(); docs.append({"kind": "Secret"}); cases.append(docs)
        docs = fixture(); docs[0] = copy.deepcopy(docs[1]); cases.append(docs)
        docs = fixture(); docs[0]["metadata"]["name"] = "other"; cases.append(docs)
        docs = fixture(); resource(docs, "Placement")["spec"]["predicates"] = []; cases.append(docs)
        docs = fixture(); resource(docs, "Placement")["metadata"]["namespace"] = "other"; cases.append(docs)
        docs = fixture(); agent(docs)["workload"]["manifests"][0]["spec"]["name"] = "other"; cases.append(docs)
        docs = fixture(); agent(docs)["workload"]["manifests"].append({"kind": "Job"}); cases.append(docs)
        docs = fixture(); agent(docs)["workload"]["manifests"].append(
            {"apiVersion": "apps/v1", "kind": "Deployment"}); cases.append(docs)
        docs = fixture(); manifests = agent(docs)["workload"]["manifests"]
        manifests[0]["apiVersion"] = "cluster.open-cluster-management.io/v1beta2"; cases.append(docs)
        docs = fixture(); agent(docs)["workload"]["manifests"].pop(); cases.append(docs)
        docs = fixture(); manifests = agent(docs)["workload"]["manifests"]; manifests.append(copy.deepcopy(manifests[0])); cases.append(docs)
        for docs in cases:
            with self.subTest(docs=docs), self.assertRaises(ValueError):
                module.prepare(docs, "target", "Manual")

    def test_rbac_and_namespace_resources_pass_allow_list(self):
        docs = fixture()
        agent(docs)["workload"]["manifests"].append(
            {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
             "metadata": {"name": "work-agent-role"}})
        prepared = module.prepare(docs, "target", "Manual")
        self.assertEqual(len(agent(prepared)["workload"]["manifests"]), 3)

    def test_cli_no_overwrite_and_invalid_input_no_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            source, output = Path(tmp) / "rendered.yaml", Path(tmp) / "prepared.yaml"
            source.write_text(yaml.safe_dump_all(fixture()))
            command = [sys.executable, str(SCRIPT), "--source", str(source),
                       "--output", str(output), "--cluster", "target", "--approval", "Manual"]
            result = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout)["addon"], ROOT.name)
            self.assertEqual(len(list(yaml.safe_load_all(output.read_text()))), 4)
            before = output.read_bytes()
            repeat = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(repeat.returncode, 0)
            self.assertEqual(output.read_bytes(), before)
            output.unlink()
            source.write_text("kind: Secret\n")
            invalid = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(invalid.returncode, 0)
            self.assertFalse(output.exists())

    def test_smoke_asset_and_portable_skill_registration(self):
        smoke = yaml.safe_load((ROOT / "assets" / "smoke-test.yaml").read_text())
        self.assertNotIn("namespace", smoke["metadata"])
        if ROOT.name == "lws-addon":
            self.assertEqual(smoke["kind"], "LeaderWorkerSet")
            self.assertEqual(smoke["spec"]["replicas"], 1)
            self.assertEqual(smoke["spec"]["leaderWorkerTemplate"]["size"], 2)
            worker = smoke["spec"]["leaderWorkerTemplate"]["workerTemplate"]["spec"]
            self.assertTrue((ROOT / "assets" / "smoke-network-policy.yaml").is_file())
        else:
            self.assertEqual(smoke["kind"], "JobSet")
            self.assertEqual(smoke["spec"]["replicatedJobs"][0]["replicas"], 2)
            worker = smoke["spec"]["replicatedJobs"][0]["template"]["spec"]["template"]["spec"]
        self.assertFalse(worker["automountServiceAccountToken"])
        self.assertTrue(worker["securityContext"]["runAsNonRoot"])
        container = worker["containers"][0]
        self.assertEqual(container["securityContext"]["capabilities"]["drop"], ["ALL"])
        self.assertTrue(container["securityContext"]["readOnlyRootFilesystem"])
        self.assertFalse(container["securityContext"]["allowPrivilegeEscalation"])
        self.assertIn("cpu", container["resources"]["limits"])
        self.assertIn("memory", container["resources"]["limits"])
        metadata = yaml.safe_load((ROOT / "SKILL.md").read_text().split("---", 2)[1])
        self.assertEqual(metadata["name"], ROOT.name)
        self.assertLessEqual(len(metadata["description"]), 1024)
        settings_dir = ROOT.parent / ".pi"
        settings = json.loads((settings_dir / "settings.json").read_text())
        self.assertIn(ROOT, [(settings_dir / path).resolve() for path in settings["skills"]])
        self.assertTrue((ROOT / "references" / "troubleshooting.md").is_file())


if __name__ == "__main__":
    unittest.main()
