#!/usr/bin/env python3
"""Render the reviewed cert-manager-addon Helm chart into scoped manifests; never contacts a cluster.

Upstream (stolostron/cert-manager-addon) ships a Helm chart whose templates are
plain YAML with two kinds of expressions:

* ``{{ .Values.global.namespace }}``: the hub namespace of the AddOnDeploymentConfig.
* ``{{ `{{ index .Values.global.templateOverrides "key" | default "value" }}` }}``:
  rendered at runtime by the MCE installer; outside MCE the default applies.
* ``{{ `{{VAR}}` }}``: escaped OCM template variables, left as ``{{VAR}}``.

The chart rolls out to every managed cluster through the ``global`` Placement.
This helper replaces that with a new Placement that selects only the target
(opt-in label AND exact ``name``) and sets an explicit OLM approval policy.
No ``helm`` binary is needed. Unknown templates or expressions fail closed.
"""

import argparse
import copy
import json
from pathlib import Path
import re
import sys

import yaml

ADDON = "cert-manager-addon"
PACKAGE = "openshift-cert-manager-operator"
OPT_IN_LABEL = "cert-manager"
PLACEMENT = f"{ADDON}-placement"
TEMPLATES = {
    "addondeploymentconfig.yaml": "AddOnDeploymentConfig",
    "addontemplate.yaml": "AddOnTemplate",
    "clustermanagementaddon.yaml": "ClusterManagementAddOn",
}
OUTPUT_FILES = {
    "01-placement.yaml": "Placement",
    "02-addondeploymentconfig.yaml": "AddOnDeploymentConfig",
    "03-addontemplate.yaml": "AddOnTemplate",
    "04-clustermanagementaddon.yaml": "ClusterManagementAddOn",
}
# Embedded resources reviewed for the OLM-only add-on (API group, kind); "" is core.
ALLOWED_MANIFESTS = {
    ("", "Namespace"),
    ("operators.coreos.com", "OperatorGroup"),
    ("operators.coreos.com", "Subscription"),
    ("rbac.authorization.k8s.io", "ClusterRole"),
}
REQUIRED_VARIABLES = {"OPERATOR_GROUP_NAME", "SUBSCRIPTION_NAME", "CHANNEL", "CATALOG_SOURCE",
                      "CATALOG_SOURCE_NAMESPACE", "UPGRADE_APPROVAL"}
NAME = r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?"
OVERRIDE = re.compile(r'\{\{ `\{\{ index \.Values\.global\.templateOverrides "[a-z_]+" '
                      r'\| default "([^"`{}]*)" \}\}` \}\}')
ESCAPED_VARIABLE = re.compile(r"\{\{ `(\{\{[A-Z_][A-Z0-9_]*\}\})` \}\}")


def api_group(doc):
    group, slash, _ = str(doc.get("apiVersion", "")).partition("/")
    return group if slash else ""


def render(text, hub_namespace):
    """Render one chart template the way helm template + MCE defaults would."""
    text = text.replace("{{ .Values.global.namespace }}", hub_namespace)
    text = OVERRIDE.sub(r"\1", text)
    text = ESCAPED_VARIABLE.sub(r"\1", text)
    if ".Values" in text or "`" in text or "{{ " in text or "{{-" in text:
        raise ValueError("unrendered Helm expression; review upstream chart changes")
    docs = [doc for doc in yaml.safe_load_all(text) if doc is not None]
    if len(docs) != 1:
        raise ValueError("expected exactly one document per template")
    return docs[0]


def prepare(documents, cluster, approval, placement_namespace, channel=None):
    """Scope rendered chart documents to one cluster; input is not mutated."""
    if not re.fullmatch(NAME, cluster) or len(cluster) > 63:
        raise ValueError("cluster must be a DNS label")
    if not re.fullmatch(NAME, placement_namespace) or len(placement_namespace) > 63:
        raise ValueError("placement namespace must be a DNS label")
    if approval not in ("Automatic", "Manual"):
        raise ValueError("approval must be Automatic or Manual")
    if channel is not None and not re.fullmatch(r"[A-Za-z0-9][-A-Za-z0-9._]*", channel):
        raise ValueError("channel must be an OLM channel name")
    docs = copy.deepcopy(documents)
    for filename, kind in TEMPLATES.items():
        if not isinstance(docs.get(filename), dict) or docs[filename].get("kind") != kind:
            raise ValueError(f"{filename}: expected one {kind}")
    adc = docs["addondeploymentconfig.yaml"]
    template = docs["addontemplate.yaml"]
    cma = docs["clustermanagementaddon.yaml"]

    variables = adc["spec"].get("customizedVariables", [])
    names = [item.get("name") for item in variables]
    if set(names) != REQUIRED_VARIABLES or len(names) != len(set(names)):
        raise ValueError("unexpected AddOnDeploymentConfig variables; review upstream changes")
    for item in variables:
        if item["name"] == "UPGRADE_APPROVAL":
            item["value"] = approval
        elif item["name"] == "CHANNEL" and channel is not None:
            item["value"] = channel
    if not adc["spec"].get("agentInstallNamespace"):
        raise ValueError("agentInstallNamespace must be set; review upstream changes")

    agent = template["spec"]["agentSpec"]
    workload = agent["workload"]
    nested = workload.pop("manifestConfigs", None)
    if nested is not None:
        if "manifestConfigs" in agent:
            raise ValueError("manifestConfigs exists in both locations; review manually")
        agent["manifestConfigs"] = nested
    manifests = workload["manifests"]
    for doc in manifests:
        if not isinstance(doc, dict) or (api_group(doc), doc.get("kind")) not in ALLOWED_MANIFESTS:
            raise ValueError("embedded manifest outside reviewed allow-list")
    subscriptions = [doc for doc in manifests if doc["kind"] == "Subscription"]
    if len(subscriptions) != 1 or subscriptions[0]["spec"].get("name") != PACKAGE:
        raise ValueError("expected exactly one openshift-cert-manager-operator Subscription")
    if not any(rule.get("resourceIdentifier", {}).get("resource") == "subscriptions"
               for rule in agent.get("manifestConfigs", [])):
        raise ValueError("Subscription feedback missing; review upstream changes")

    strategy = cma["spec"].get("installStrategy", {})
    if strategy.get("type") != "Placements":
        raise ValueError("expected a Placements install strategy")
    strategy["placements"] = [{"name": PLACEMENT, "namespace": placement_namespace}]

    placement = {
        "apiVersion": "cluster.open-cluster-management.io/v1beta1",
        "kind": "Placement",
        "metadata": {"name": PLACEMENT, "namespace": placement_namespace},
        "spec": {"predicates": [{"requiredClusterSelector": {"labelSelector": {
            "matchLabels": {OPT_IN_LABEL: "enabled"},
            "matchExpressions": [{"key": "name", "operator": "In", "values": [cluster]}],
        }}}]},
    }
    return {
        "01-placement.yaml": placement,
        "02-addondeploymentconfig.yaml": adc,
        "03-addontemplate.yaml": template,
        "04-clustermanagementaddon.yaml": cma,
    }


def load_chart(chart, hub_namespace):
    templates = chart / "templates"
    found = {path.name for path in templates.iterdir()}
    if found != set(TEMPLATES):
        raise ValueError(f"unexpected chart templates {sorted(found)}; review upstream changes")
    return {name: render((templates / name).read_text(), hub_namespace) for name in TEMPLATES}


def main():
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--chart", type=Path, required=True,
                        help="reviewed charts/cert-manager-addon directory")
    parser.add_argument("--output", type=Path, required=True, help="new output directory (must not exist)")
    parser.add_argument("--cluster", required=True, help="exact ManagedCluster name")
    parser.add_argument("--approval", required=True, choices=("Automatic", "Manual"))
    parser.add_argument("--hub-namespace", default="open-cluster-management",
                        help="namespace for the AddOnDeploymentConfig (chart global.namespace)")
    parser.add_argument("--placement-namespace", default="open-cluster-management-global-set",
                        help="namespace for the scoped Placement; needs a ManagedClusterSetBinding")
    parser.add_argument("--channel", help="override the reviewed upstream OLM channel")
    args = parser.parse_args()
    if not re.fullmatch(NAME, args.hub_namespace):
        raise ValueError("hub namespace must be a DNS label")
    prepared = prepare(load_chart(args.chart, args.hub_namespace), args.cluster,
                       args.approval, args.placement_namespace, args.channel)
    # Validate everything before writing; refuse to overwrite.
    args.output.mkdir(parents=True, exist_ok=False)
    for filename, doc in prepared.items():
        (args.output / filename).write_text(yaml.safe_dump(doc, sort_keys=False))
    print(json.dumps({"output": str(args.output.resolve()), "cluster": args.cluster,
                      "approval": args.approval, "channel": args.channel,
                      "placement": f"{args.placement_namespace}/{PLACEMENT}",
                      "files": list(OUTPUT_FILES)}, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError, AttributeError, yaml.YAMLError) as exc:
        print(f"Preparation failed: {exc}", file=sys.stderr)
        sys.exit(1)
