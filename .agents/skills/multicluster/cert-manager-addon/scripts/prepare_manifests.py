#!/usr/bin/env python3
"""Prepare a scoped local copy of reviewed upstream manifests; never contacts a cluster."""

import argparse
import copy
import json
from pathlib import Path
import re
import sys

import yaml

FILES = {
    "01-namespace.yaml": "Namespace",
    "03-placement.yaml": "Placement",
    "04-addontemplate.yaml": "AddOnTemplate",
    "05-clustermanagementaddon.yaml": "ClusterManagementAddOn",
}


def prepare(documents, cluster, approval):
    """Fail closed on unexpected shapes; leave input documents untouched."""
    if not re.fullmatch(r"[a-z0-9](?:[-a-z0-9.]*[a-z0-9])?", cluster) or len(cluster) > 253:
        raise ValueError("cluster must be a Kubernetes resource name")
    if approval not in ("Automatic", "Manual"):
        raise ValueError("approval must be Automatic or Manual")
    result = copy.deepcopy(documents)
    for filename, kind in FILES.items():
        doc = result[filename]
        if not isinstance(doc, dict) or doc.get("kind") != kind:
            raise ValueError(f"{filename}: expected one {kind} document")
    placement = result["03-placement.yaml"]["spec"]
    # Predicates are ORed: scope EVERY predicate, not just the first.
    predicates = placement["predicates"]
    if not predicates:
        raise ValueError("Placement must have explicit predicates")
    for predicate in predicates:
        expressions = predicate["requiredClusterSelector"].setdefault(
            "labelSelector", {}).setdefault("matchExpressions", [])
        expressions.append({"key": "name", "operator": "In", "values": [cluster]})

    agent = result["04-addontemplate.yaml"]["spec"]["agentSpec"]
    workload = agent["workload"]
    nested = workload.pop("manifestConfigs", None)
    if nested is not None:
        if "manifestConfigs" in agent:
            raise ValueError("manifestConfigs exists in both locations; review manually")
        agent["manifestConfigs"] = nested
    subscriptions = [item for item in workload["manifests"]
                     if item.get("kind") == "Subscription"]
    if len(subscriptions) != 1:
        raise ValueError("expected exactly one operator Subscription")
    subscription = subscriptions[0]
    if subscription["spec"]["name"] != "openshift-cert-manager-operator":
        raise ValueError("unexpected operator package; review upstream changes")
    subscription["spec"]["installPlanApproval"] = approval
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True, help="upstream manifests directory")
    parser.add_argument("--output", type=Path, required=True, help="new output directory (must not exist)")
    parser.add_argument("--cluster", required=True, help="exact ManagedCluster name")
    parser.add_argument("--approval", required=True, choices=("Automatic", "Manual"))
    args = parser.parse_args()
    documents = {}
    for filename in FILES:
        with (args.source / filename).open() as stream:
            docs = list(yaml.safe_load_all(stream))
        if len(docs) != 1:
            raise ValueError(f"{filename}: expected one document")
        documents[filename] = docs[0]
    prepared = prepare(documents, args.cluster, args.approval)
    # Refuse overwrites, including files/symlinks. Validate everything before writing.
    args.output.mkdir(parents=True, exist_ok=False)
    for filename, doc in prepared.items():
        (args.output / filename).write_text(yaml.safe_dump(doc, sort_keys=False))
    print(json.dumps({"output": str(args.output.resolve()), "cluster": args.cluster,
                      "approval": args.approval, "files": list(FILES)}, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError, yaml.YAMLError) as exc:
        print(f"Preparation failed: {exc}", file=sys.stderr)
        sys.exit(1)
