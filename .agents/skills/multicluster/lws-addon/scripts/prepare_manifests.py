#!/usr/bin/env python3
"""Scope reviewed deploy-ocp output locally; never invokes oc or contacts a cluster."""

import argparse
import copy
import json
from pathlib import Path
import re
import sys

import yaml

ADDON = "lws-addon"
PACKAGE = "leader-worker-set"
NAMESPACE = "openshift-lws-operator"
OPERATOR_KIND = "LeaderWorkerSetOperator"
CHANNEL_VARIABLE = "lwsOperatorChannel"
KINDS = {
    "AddOnTemplate": ADDON,
    "AddOnDeploymentConfig": f"{ADDON}-config",
    "ClusterManagementAddOn": ADDON,
    "Placement": f"{ADDON}-placement",
}
# Reviewed allow-list of embedded manifest resources (API group, kind). The
# add-on is OLM-driven; anything outside this set (for example an installer
# Deployment or Job from `deploy` instead of `deploy-ocp`) is rejected.
# The core API group is "" (apiVersion "v1").
ALLOWED_MANIFESTS = {
    ("", "Namespace"),
    ("", "ServiceAccount"),
    ("operators.coreos.com", "OperatorGroup"),
    ("operators.coreos.com", "Subscription"),
    ("operator.openshift.io", OPERATOR_KIND),
    ("rbac.authorization.k8s.io", "ClusterRole"),
    ("rbac.authorization.k8s.io", "ClusterRoleBinding"),
    ("rbac.authorization.k8s.io", "Role"),
    ("rbac.authorization.k8s.io", "RoleBinding"),
}


def api_group(doc):
    """Return the API group of a manifest document, or None when invalid."""
    version = doc.get("apiVersion")
    if not isinstance(version, str) or not version:
        return None
    group, slash, _ = version.partition("/")
    # Core resources use "v1" with no group prefix.
    return group if slash else ""


def prepare(documents, cluster, approval, channel=None):
    """Fail closed on unexpected resources; preserve input and operator variables."""
    if len(cluster) > 63 or not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", cluster):
        raise ValueError("cluster must be a DNS label (also used as a namespace/label value)")
    if approval not in ("Automatic", "Manual"):
        raise ValueError("approval must be Automatic or Manual")
    result = copy.deepcopy(documents)
    if len(result) != len(KINDS):
        raise ValueError("expected exactly four deploy-ocp resources")
    by_kind = {}
    for doc in result:
        if not isinstance(doc, dict) or doc.get("kind") not in KINDS:
            raise ValueError("unexpected deploy-ocp resource")
        kind = doc["kind"]
        if kind in by_kind or doc["metadata"]["name"] != KINDS[kind]:
            raise ValueError("duplicate kind or unexpected resource name")
        if kind in ("Placement", "AddOnDeploymentConfig"):
            if doc["metadata"].get("namespace") != "open-cluster-management":
                raise ValueError("unexpected hub namespace")
        by_kind[kind] = doc

    predicates = by_kind["Placement"]["spec"]["predicates"]
    if not predicates:
        raise ValueError("Placement must have explicit predicates")
    for predicate in predicates:
        selector = predicate["requiredClusterSelector"].setdefault("labelSelector", {})
        # Predicates are ORed: constrain EVERY branch without discarding opt-in selectors.
        selector.setdefault("matchExpressions", []).append(
            {"key": "name", "operator": "In", "values": [cluster]})

    agent = by_kind["AddOnTemplate"]["spec"]["agentSpec"]
    workload = agent["workload"]
    if "manifestConfigs" in workload:
        if "manifestConfigs" in agent:
            raise ValueError("manifestConfigs in both locations; review manually")
        agent["manifestConfigs"] = workload.pop("manifestConfigs")
    manifests = workload["manifests"]
    subscriptions = [doc for doc in manifests if doc.get("kind") == "Subscription"]
    if len(subscriptions) != 1:
        raise ValueError("expected exactly one Subscription")
    subscription = subscriptions[0]
    if (subscription["spec"]["name"] != PACKAGE
            or subscription["metadata"]["name"] != PACKAGE
            or subscription["metadata"]["namespace"] != NAMESPACE):
        raise ValueError("unexpected operator package or namespace")
    operators = [doc for doc in manifests if doc.get("kind") == OPERATOR_KIND]
    if len(operators) != 1 or operators[0]["metadata"]["name"] != "cluster":
        raise ValueError("expected deploy-ocp operator CR named cluster")
    for doc in manifests:
        if not isinstance(doc, dict) or (api_group(doc), doc.get("kind")) not in ALLOWED_MANIFESTS:
            raise ValueError("manifest outside reviewed allow-list; use deploy-ocp, not deploy")
    # Upstream now ships the OperatorGroup. Accept at most one, and only the
    # OwnNamespace group for the operator namespace, so the work agent's
    # OperatorGroup permission cannot target another namespace.
    groups = [doc for doc in manifests if doc.get("kind") == "OperatorGroup"]
    if len(groups) > 1:
        raise ValueError("expected at most one OperatorGroup")
    for group in groups:
        if (group["metadata"].get("namespace") != NAMESPACE
                or group.get("spec", {}).get("targetNamespaces") != [NAMESPACE]):
            raise ValueError("OperatorGroup must target only the operator namespace")
    subscription["spec"]["installPlanApproval"] = approval
    if channel is not None:
        if not re.fullmatch(r"[A-Za-z0-9][-A-Za-z0-9._]*", channel):
            raise ValueError("channel must be an OLM channel name")
        variables = by_kind["AddOnDeploymentConfig"]["spec"].get("customizedVariables", [])
        matches = [item for item in variables if item.get("name") == CHANNEL_VARIABLE]
        if len(matches) != 1:
            raise ValueError(f"expected one {CHANNEL_VARIABLE} variable")
        matches[0]["value"] = channel
    feedback = agent.get("manifestConfigs", [])
    if not any(rule.get("resourceIdentifier", {}).get("resource") == "subscriptions"
               and rule["resourceIdentifier"].get("name") == PACKAGE
               and rule["resourceIdentifier"].get("namespace") == NAMESPACE
               for rule in feedback):
        raise ValueError("Subscription feedback missing; review upstream changes")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True, help="reviewed oc kustomize deploy-ocp output")
    parser.add_argument("--output", type=Path, required=True, help="new YAML file; refuses overwrite")
    parser.add_argument("--activation-output", type=Path,
                        help="separate the ClusterManagementAddOn into this new YAML file")
    parser.add_argument("--cluster", required=True)
    parser.add_argument("--approval", choices=("Automatic", "Manual"), required=True)
    parser.add_argument("--channel", help="override the reviewed upstream OLM channel")
    args = parser.parse_args()
    with args.source.open() as stream:
        documents = list(yaml.safe_load_all(stream))
    prepared = prepare(documents, args.cluster, args.approval, args.channel)
    if args.activation_output is not None:
        if args.activation_output.resolve() == args.output.resolve():
            raise ValueError("staging and activation outputs must differ")
        staged = [doc for doc in prepared if doc["kind"] != "ClusterManagementAddOn"]
        activation = [doc for doc in prepared if doc["kind"] == "ClusterManagementAddOn"]
        with args.output.open("x") as stage:
            with args.activation_output.open("x") as activate:
                yaml.safe_dump_all(staged, stage, sort_keys=False)
                yaml.safe_dump_all(activation, activate, sort_keys=False)
        return
    content = yaml.safe_dump_all(prepared, sort_keys=False)
    with args.output.open("x") as stream:
        stream.write(content)
    print(json.dumps({"addon": ADDON, "cluster": args.cluster,
                      "approval": args.approval, "channel": args.channel, "output": str(args.output.resolve())}))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError, AttributeError, yaml.YAMLError) as exc:
        print(f"Preparation failed: {exc}", file=sys.stderr)
        sys.exit(1)
