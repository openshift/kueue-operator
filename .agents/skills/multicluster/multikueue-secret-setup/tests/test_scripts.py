"""Offline tests: no cluster access, credentials, git fetch or gh calls."""

import importlib.util
import io
import os
from pathlib import Path
import stat
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[1]


def load(name):
    spec = importlib.util.spec_from_file_location(name, ROOT / "scripts" / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


render = load("render_manifests")
kubeconfig = load("build_kubeconfig")

FRAMEWORKS = ["BatchJob", "JobSet", "LeaderWorkerSet"]


def by_kind(docs, kind):
    return [d for d in docs if d["kind"] == kind]


class RenderTest(unittest.TestCase):
    def files(self, **kw):
        args = {"clusters": ["spoke-1"], "channel": "stable-v1.5", "approval": "Manual",
                "frameworks": FRAMEWORKS}
        args.update(kw)
        return render.render(**args)

    def test_file_set_and_order(self):
        files = self.files(clusters=["spoke-1", "spoke-2"])
        self.assertEqual(sorted(files), [
            "10-hub-kueue-operator.yaml", "20-hub-kueue-cr.yaml",
            "30-spoke-1-operator-work.yaml", "30-spoke-2-operator-work.yaml",
            "40-spoke-1-kueue-cr-work.yaml", "40-spoke-2-kueue-cr-work.yaml",
            "50-spoke-1-worker.yaml", "50-spoke-2-worker.yaml", "60-hub-multikueue.yaml"])

    def test_subscription_uses_explicit_channel_and_approval(self):
        sub = by_kind(self.files()["10-hub-kueue-operator.yaml"], "Subscription")[0]
        self.assertEqual(sub["spec"]["channel"], "stable-v1.5")
        self.assertEqual(sub["spec"]["installPlanApproval"], "Manual")
        og = by_kind(self.files()["10-hub-kueue-operator.yaml"], "OperatorGroup")[0]
        self.assertEqual(og["spec"], {}, "kueue-operator supports AllNamespaces only")

    def test_kueue_cr_frameworks(self):
        cr = self.files()["20-hub-kueue-cr.yaml"][0]
        self.assertEqual(cr["metadata"]["name"], "cluster")
        self.assertEqual(cr["spec"]["config"]["integrations"]["frameworks"], FRAMEWORKS)

    def test_operator_work_grants_work_agent_kueue_rbac(self):
        work = self.files()["30-spoke-1-operator-work.yaml"][0]
        self.assertEqual(work["metadata"]["namespace"], "spoke-1")
        manifests = work["spec"]["workload"]["manifests"]
        role = by_kind(manifests, "ClusterRole")[0]
        self.assertEqual(role["metadata"]["labels"],
                         {"open-cluster-management.io/aggregate-to-work": "true"})
        self.assertEqual(role["rules"][0]["apiGroups"], ["kueue.openshift.io"])
        self.assertIn("manifestConfigs", work["spec"], "feedback must sit beside workload")
        self.assertNotIn("manifestConfigs", work["spec"]["workload"])

    def test_worker_rbac_scoped_to_frameworks(self):
        docs = self.files(frameworks=["BatchJob"])["50-spoke-1-worker.yaml"]
        role = by_kind(docs, "ClusterRole")[0]
        groups = {g for r in role["rules"] for g in r["apiGroups"]}
        self.assertEqual(groups, {"batch", "kueue.x-k8s.io"})
        resources = {res for r in role["rules"] for res in r["resources"]}
        self.assertNotIn("secrets", resources)
        self.assertNotIn("pods", resources, "pods only for pod-backed frameworks")
        docs = self.files()["50-spoke-1-worker.yaml"]
        resources = {res for r in by_kind(docs, "ClusterRole")[0]["rules"] for res in r["resources"]}
        self.assertTrue({"jobsets", "leaderworkersets", "pods", "workloads"} <= resources)

    def test_worker_token_secret_bound_to_sa(self):
        docs = self.files()["50-spoke-1-worker.yaml"]
        secret = by_kind(docs, "Secret")[0]
        self.assertEqual(secret["type"], "kubernetes.io/service-account-token")
        self.assertEqual(secret["metadata"]["annotations"]["kubernetes.io/service-account.name"],
                         render.WORKER_SA)
        self.assertNotIn("data", secret)

    def test_worker_queue_has_no_admission_check(self):
        cq = by_kind(self.files()["50-spoke-1-worker.yaml"], "ClusterQueue")[0]
        self.assertNotIn("admissionChecksStrategy", cq["spec"])

    def test_hub_multikueue_uses_secrets(self):
        docs = self.files(clusters=["spoke-1", "spoke-2"])["60-hub-multikueue.yaml"]
        mkcs = by_kind(docs, "MultiKueueCluster")
        self.assertEqual([m["spec"]["clusterSource"]["kubeConfig"] for m in mkcs], [
            {"locationType": "Secret", "location": "spoke-1-kubeconfig"},
            {"locationType": "Secret", "location": "spoke-2-kubeconfig"}])
        cfg = by_kind(docs, "MultiKueueConfig")[0]
        self.assertEqual(cfg["spec"]["clusters"], ["spoke-1", "spoke-2"])
        ac = by_kind(docs, "AdmissionCheck")[0]
        self.assertEqual(ac["spec"]["controllerName"], "kueue.x-k8s.io/multikueue")
        self.assertEqual(ac["spec"]["parameters"]["name"], cfg["metadata"]["name"])
        cq = by_kind(docs, "ClusterQueue")[0]
        self.assertEqual(cq["spec"]["admissionChecksStrategy"]["admissionChecks"],
                         [{"name": ac["metadata"]["name"]}])

    def test_namespace_and_local_queue_match_on_hub_and_worker(self):
        files = self.files(namespace="team-a", local_queue="lq")
        for name in ("50-spoke-1-worker.yaml", "60-hub-multikueue.yaml"):
            ns = by_kind(files[name], "Namespace")[0]
            self.assertEqual(ns["metadata"], {"name": "team-a",
                                              "labels": {"kueue.openshift.io/managed": "true"}})
            lq = by_kind(files[name], "LocalQueue")[0]
            self.assertEqual((lq["metadata"]["name"], lq["metadata"]["namespace"]), ("lq", "team-a"))

    def test_rejects_bad_input(self):
        bad = [
            {"clusters": []},
            {"clusters": ["spoke-1", "spoke-1"]},
            {"clusters": ["Spoke_1"]},
            {"clusters": ["local-cluster"]},
            {"approval": "Always"},
            {"channel": "stable v1.5"},
            {"frameworks": ["RayJob"]},
            {"frameworks": []},
            {"cpu": "6; rm"},
            {"namespace": "Bad.NS"},
        ]
        for kw in bad:
            with self.subTest(kw=kw), self.assertRaises(ValueError):
                self.files(**kw)

    def test_cli_refuses_existing_output_dir(self):
        with tempfile.TemporaryDirectory() as tmp:
            rc = render.main(["--cluster", "spoke-1", "--channel", "stable-v1.5",
                              "--approval", "Automatic", "--output-dir", tmp])
            self.assertEqual(rc, 2)

    def test_cli_writes_parseable_yaml(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "out"
            rc = render.main(["--cluster", "spoke-1", "--channel", "stable-v1.5",
                              "--approval", "Automatic", "--output-dir", str(out)])
            self.assertEqual(rc, 0)
            for f in out.iterdir():
                self.assertTrue(list(yaml.safe_load_all(f.read_text())))


SOURCE = {
    "apiVersion": "v1", "kind": "Config", "current-context": "admin",
    "clusters": [{"name": "c", "cluster": {"server": "https://api.example:6443",
                                           "certificate-authority-data": "Q0E="}}],
    "users": [{"name": "admin", "user": {"client-key-data": "U0VDUkVU"}}],
    "contexts": [{"name": "admin", "context": {"cluster": "c", "user": "admin"}}],
}


class KubeconfigTest(unittest.TestCase):
    def run_cli(self, source, token, extra=()):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        src = Path(tmp.name) / "src"
        src.write_text(yaml.safe_dump(source))
        out = Path(tmp.name) / "out"
        rc = kubeconfig.main(["--cluster", "spoke-1", "--source-kubeconfig", str(src),
                              "--output", str(out), *extra], stdin=io.StringIO(token))
        return rc, out

    def test_builds_token_kubeconfig_without_source_credentials(self):
        rc, out = self.run_cli(SOURCE, "tok123\n")
        self.assertEqual(rc, 0)
        self.assertEqual(stat.S_IMODE(os.stat(out).st_mode), 0o600)
        text = out.read_text()
        self.assertNotIn("U0VDUkVU", text, "admin credentials must not be copied")
        cfg = yaml.safe_load(text)
        self.assertEqual(cfg["users"], [{"name": "multikueue-sa", "user": {"token": "tok123"}}])
        self.assertEqual(cfg["clusters"][0]["cluster"],
                         {"server": "https://api.example:6443", "certificate-authority-data": "Q0E="})
        self.assertEqual(cfg["current-context"], "spoke-1")

    def test_refuses_overwrite(self):
        rc, out = self.run_cli(SOURCE, "tok")
        self.assertEqual(rc, 0)
        rc2 = kubeconfig.main(["--cluster", "spoke-1", "--source-kubeconfig", str(out),
                               "--output", str(out)], stdin=io.StringIO("tok"))
        self.assertEqual(rc2, 2)

    def test_rejects_empty_or_multiline_token(self):
        for token in ("", "\n", "a b", "a\nb"):
            with self.subTest(token=token):
                self.assertEqual(self.run_cli(SOURCE, token)[0], 2)

    def test_rejects_insecure_or_caless_source(self):
        insecure = yaml.safe_load(yaml.safe_dump(SOURCE))
        insecure["clusters"][0]["cluster"]["insecure-skip-tls-verify"] = True
        self.assertEqual(self.run_cli(insecure, "tok")[0], 2)
        no_ca = yaml.safe_load(yaml.safe_dump(SOURCE))
        del no_ca["clusters"][0]["cluster"]["certificate-authority-data"]
        self.assertEqual(self.run_cli(no_ca, "tok")[0], 2)
        http = yaml.safe_load(yaml.safe_dump(SOURCE))
        http["clusters"][0]["cluster"]["server"] = "http://api.example:6443"
        self.assertEqual(self.run_cli(http, "tok")[0], 2)

    def test_unknown_context(self):
        self.assertEqual(self.run_cli(SOURCE, "tok", ["--source-context", "nope"])[0], 2)


if __name__ == "__main__":
    unittest.main()
