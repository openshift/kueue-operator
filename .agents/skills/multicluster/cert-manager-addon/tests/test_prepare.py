"""Offline tests; never invoke oc or helm, access credentials, or contact a cluster."""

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


def override(key, default):
    return ("'{{ `{{ index .Values.global.templateOverrides \"%s\" | default \"%s\" }}` }}'"
            % (key, default))


# Shaped like stolostron/cert-manager-addon charts/cert-manager-addon/templates.
CHART = {
    "addondeploymentconfig.yaml": f"""\
apiVersion: addon.open-cluster-management.io/v1beta1
kind: AddOnDeploymentConfig
metadata:
  name: cert-manager-addon-config
  namespace: '{{{{ .Values.global.namespace }}}}'
spec:
  agentInstallNamespace: {override("cert_manager_addon_operator_namespace", "cert-manager-operator")}
  customizedVariables:
    - name: OPERATOR_GROUP_NAME
      value: {override("cert_manager_addon_operator_group_name", "cert-manager-operator")}
    - name: SUBSCRIPTION_NAME
      value: {override("cert_manager_addon_subscription_name", "openshift-cert-manager-operator")}
    - name: CHANNEL
      value: {override("cert_manager_addon_channel", "stable-v1")}
    - name: CATALOG_SOURCE
      value: {override("cert_manager_addon_catalog_source", "redhat-operators")}
    - name: CATALOG_SOURCE_NAMESPACE
      value: {override("cert_manager_addon_catalog_source_namespace", "openshift-marketplace")}
    - name: UPGRADE_APPROVAL
      value: {override("cert_manager_addon_upgrade_approval", "Automatic")}
""",
    "addontemplate.yaml": """\
# comment
apiVersion: addon.open-cluster-management.io/v1beta1
kind: AddOnTemplate
metadata:
  name: cert-manager-addon-template
spec:
  addonName: cert-manager-addon
  agentSpec:
    workload:
      manifests:
        - apiVersion: rbac.authorization.k8s.io/v1
          kind: ClusterRole
          metadata:
            name: open-cluster-management:cert-manager-addon:agent
          rules:
            - apiGroups: ["operators.coreos.com"]
              resources: ["operatorgroups"]
              resourceNames: ['{{ `{{OPERATOR_GROUP_NAME}}` }}']
              verbs: ["get"]
        - apiVersion: v1
          kind: Namespace
          metadata:
            name: cert-manager-operator
        - apiVersion: operators.coreos.com/v1
          kind: OperatorGroup
          metadata:
            name: '{{ `{{OPERATOR_GROUP_NAME}}` }}'
            namespace: cert-manager-operator
          spec: {}
        - apiVersion: operators.coreos.com/v1alpha1
          kind: Subscription
          metadata:
            name: '{{ `{{SUBSCRIPTION_NAME}}` }}'
            namespace: cert-manager-operator
          spec:
            name: openshift-cert-manager-operator
            channel: '{{ `{{CHANNEL}}` }}'
            installPlanApproval: '{{ `{{UPGRADE_APPROVAL}}` }}'
    manifestConfigs:
      - resourceIdentifier:
          group: operators.coreos.com
          resource: subscriptions
          name: '*'
          namespace: '*'
        feedbackRules:
          - type: JSONPaths
""",
    "clustermanagementaddon.yaml": """\
apiVersion: addon.open-cluster-management.io/v1beta1
kind: ClusterManagementAddOn
metadata:
  name: cert-manager-addon
spec:
  defaultConfigs:
    - group: addon.open-cluster-management.io
      resource: addondeploymentconfigs
      name: cert-manager-addon-config
      namespace: '{{ .Values.global.namespace }}'
  installStrategy:
    type: Placements
    placements:
      - name: global
        namespace: open-cluster-management-global-set
""",
}


def rendered():
    return {name: module.render(text, "hub-ns") for name, text in CHART.items()}


def variables(prepared):
    items = prepared["02-addondeploymentconfig.yaml"]["spec"]["customizedVariables"]
    return {item["name"]: item["value"] for item in items}


def agent(docs, key="addontemplate.yaml"):
    return docs[key]["spec"]["agentSpec"]


class RenderTests(unittest.TestCase):
    def test_render_uses_defaults_and_keeps_ocm_variables(self):
        docs = rendered()
        adc = docs["addondeploymentconfig.yaml"]
        self.assertEqual(adc["metadata"]["namespace"], "hub-ns")
        self.assertEqual(adc["spec"]["agentInstallNamespace"], "cert-manager-operator")
        subscription = agent(docs)["workload"]["manifests"][3]
        self.assertEqual(subscription["metadata"]["name"], "{{SUBSCRIPTION_NAME}}")
        self.assertEqual(subscription["spec"]["channel"], "{{CHANNEL}}")
        cma = docs["clustermanagementaddon.yaml"]
        self.assertEqual(cma["spec"]["defaultConfigs"][0]["namespace"], "hub-ns")

    def test_unknown_helm_expressions_fail_closed(self):
        for text in ("a: '{{ .Values.other }}'\n", "a: '{{ include \"x\" . }}'\n",
                     "{{- if .Values.x }}\na: b\n{{- end }}\n", "a: '{{ `{{ lower .x }}` }}'\n"):
            with self.subTest(text=text), self.assertRaisesRegex(ValueError, "unrendered"):
                module.render(text, "hub-ns")
        with self.assertRaisesRegex(ValueError, "one document"):
            module.render("a: b\n---\nc: d\n", "hub-ns")


class PreparationTests(unittest.TestCase):
    def test_placement_scoped_to_exact_target_and_global_replaced(self):
        original = rendered()
        before = copy.deepcopy(original)
        prepared = module.prepare(original, "spoke-example", "Manual", "placement-ns")
        self.assertEqual(original, before)
        placement = prepared["01-placement.yaml"]
        self.assertEqual(placement["metadata"], {"name": module.PLACEMENT, "namespace": "placement-ns"})
        predicates = placement["spec"]["predicates"]
        self.assertEqual(len(predicates), 1)
        selector = predicates[0]["requiredClusterSelector"]["labelSelector"]
        self.assertEqual(selector["matchLabels"], {"cert-manager": "enabled"})
        self.assertEqual(selector["matchExpressions"],
                         [{"key": "name", "operator": "In", "values": ["spoke-example"]}])
        strategy = prepared["04-clustermanagementaddon.yaml"]["spec"]["installStrategy"]
        self.assertEqual(strategy["placements"], [{"name": module.PLACEMENT, "namespace": "placement-ns"}])

    def test_approval_and_channel_set_only_in_variables(self):
        for approval in ("Manual", "Automatic"):
            prepared = module.prepare(rendered(), "target", approval, "ns")
            self.assertEqual(variables(prepared)["UPGRADE_APPROVAL"], approval)
            self.assertEqual(variables(prepared)["CHANNEL"], "stable-v1")
            self.assertEqual(variables(prepared)["CATALOG_SOURCE"], "redhat-operators")
        prepared = module.prepare(rendered(), "target", "Manual", "ns", "stable-v1.21")
        self.assertEqual(variables(prepared)["CHANNEL"], "stable-v1.21")
        for bad in ("", "bad channel", "{{x}}"):
            with self.subTest(channel=bad), self.assertRaises(ValueError):
                module.prepare(rendered(), "target", "Manual", "ns", bad)

    def test_feedback_relocated_and_ambiguity_rejected(self):
        docs = rendered()
        a = agent(docs)
        a["workload"]["manifestConfigs"] = a.pop("manifestConfigs")
        prepared = module.prepare(docs, "target", "Manual", "ns")
        self.assertIn("manifestConfigs", agent(prepared, "03-addontemplate.yaml"))
        self.assertNotIn("manifestConfigs", agent(prepared, "03-addontemplate.yaml")["workload"])
        docs = rendered()
        agent(docs)["workload"]["manifestConfigs"] = []
        with self.assertRaisesRegex(ValueError, "both locations"):
            module.prepare(docs, "target", "Manual", "ns")
        docs = rendered()
        agent(docs).pop("manifestConfigs")
        with self.assertRaisesRegex(ValueError, "feedback missing"):
            module.prepare(docs, "target", "Manual", "ns")

    def test_unexpected_input_rejected(self):
        cases = []
        docs = rendered(); agent(docs)["workload"]["manifests"].append(
            {"apiVersion": "apps/v1", "kind": "Deployment"}); cases.append(docs)
        docs = rendered(); agent(docs)["workload"]["manifests"][3]["spec"]["name"] = "other"; cases.append(docs)
        docs = rendered(); m = agent(docs)["workload"]["manifests"]; m.append(copy.deepcopy(m[3])); cases.append(docs)
        docs = rendered(); docs["addondeploymentconfig.yaml"]["spec"]["customizedVariables"].pop(); cases.append(docs)
        docs = rendered(); docs["addondeploymentconfig.yaml"]["spec"]["customizedVariables"].append(
            {"name": "EXTRA", "value": "x"}); cases.append(docs)
        docs = rendered(); docs["addondeploymentconfig.yaml"]["spec"]["agentInstallNamespace"] = ""; cases.append(docs)
        docs = rendered(); docs["clustermanagementaddon.yaml"]["spec"]["installStrategy"]["type"] = "Manual"; cases.append(docs)
        docs = rendered(); docs["addontemplate.yaml"]["kind"] = "Other"; cases.append(docs)
        for docs in cases:
            with self.subTest(docs=docs), self.assertRaises(ValueError):
                module.prepare(docs, "target", "Manual", "ns")
        for target in ("", "UPPER", "../escape", "x" * 64, "dot.name"):
            with self.subTest(target=target), self.assertRaises(ValueError):
                module.prepare(rendered(), target, "Manual", "ns")
        with self.assertRaises(ValueError):
            module.prepare(rendered(), "target", "anything", "ns")
        with self.assertRaises(ValueError):
            module.prepare(rendered(), "target", "Manual", "Bad_NS")

    def test_cli_renders_chart_refuses_overwrite_and_unknown_templates(self):
        with tempfile.TemporaryDirectory() as tmp:
            chart = Path(tmp) / "chart"
            (chart / "templates").mkdir(parents=True)
            for name, text in CHART.items():
                (chart / "templates" / name).write_text(text)
            output = Path(tmp) / "prepared"
            command = [sys.executable, str(SCRIPT), "--chart", str(chart), "--output", str(output),
                       "--cluster", "target", "--approval", "Manual"]
            result = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            summary = json.loads(result.stdout)
            self.assertEqual(summary["placement"],
                             f"open-cluster-management-global-set/{module.PLACEMENT}")
            self.assertEqual({p.name for p in output.iterdir()}, set(module.OUTPUT_FILES))
            for name, kind in module.OUTPUT_FILES.items():
                self.assertEqual(yaml.safe_load((output / name).read_text())["kind"], kind)
            adc = yaml.safe_load((output / "02-addondeploymentconfig.yaml").read_text())
            self.assertEqual(adc["metadata"]["namespace"], "open-cluster-management")
            before = {p.name: p.read_bytes() for p in output.iterdir()}
            repeat = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(repeat.returncode, 0)
            self.assertEqual(before, {p.name: p.read_bytes() for p in output.iterdir()})

            (chart / "templates" / "job.yaml").write_text("kind: Job\n")
            fresh = Path(tmp) / "fresh"
            command[command.index(str(output))] = str(fresh)
            extra = subprocess.run(command, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(extra.returncode, 0)
            self.assertIn("unexpected chart templates", extra.stderr)
            self.assertFalse(fresh.exists())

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
