#!/usr/bin/env python3
"""Read-only ACM hub discovery. Uses the current context unless --context is set."""

import argparse
import hashlib
import json
import subprocess
import sys


def run_oc(args, context=None):
    command = ["oc", "--request-timeout=30s"]
    if context:
        command += ["--context", context]
    result = subprocess.run(command + args, capture_output=True, text=True, timeout=45)
    if result.returncode:
        # Do not hide authorization, connectivity, or discovery errors as absence.
        raise RuntimeError(f"oc {' '.join(args)} failed: {result.stderr.strip()}")
    return result.stdout.strip()


def identity(obj):
    meta = obj["metadata"]
    return {key: meta[key] for key in ("name", "namespace", "uid") if key in meta}


def registration(obj):
    spec = obj.get("spec", {})
    return {
        **identity(obj),
        "clusterName": spec.get("clusterName"),
        "namespace": spec.get("namespace"),
        "specSHA256": hashlib.sha256(
            json.dumps(spec, sort_keys=True, separators=(",", ":")).encode()
        ).hexdigest(),
        "conditions": obj.get("status", {}).get("conditions", []),
    }


def package_summary(obj):
    status = obj.get("status", {})
    return {
        "name": obj["metadata"]["name"],
        "catalogSource": status.get("catalogSource"),
        "catalogSourceNamespace": status.get("catalogSourceNamespace"),
        "defaultChannel": status.get("defaultChannel"),
        "channels": [
            {
                "name": channel["name"],
                "currentCSV": channel.get("currentCSV"),
                "version": channel.get("currentCSVDesc", {}).get("version"),
                "installModes": channel.get("currentCSVDesc", {}).get("installModes", []),
            }
            for channel in status.get("channels", [])
        ],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", help="Inspect this context without changing kubeconfig")
    args = parser.parse_args()
    context = args.context or run_oc(["config", "current-context"])

    def oc(*arguments):
        return run_oc(list(arguments), context)

    api_resources = set(oc("api-resources", "-o", "name").splitlines())
    unavailable = []

    def objects(resource, namespace=None):
        if resource not in api_resources:
            unavailable.append(resource)
            return []
        scope = ["-n", namespace] if namespace else ["-A"]
        return json.loads(oc("get", resource, *scope, "-o", "json"))["items"]

    versions = objects("clusterversions.config.openshift.io")
    operators = objects("clusteroperators.config.openshift.io")
    nodes = objects("nodes")
    storage = objects("storageclasses.storage.k8s.io")
    catalogs = objects("catalogsources.operators.coreos.com", "openshift-marketplace")
    packages = objects("packagemanifests.packages.operators.coreos.com", "openshift-marketplace")
    subscriptions = objects("subscriptions.operators.coreos.com")
    groups = objects("operatorgroups.operators.coreos.com")
    hubs = objects("multiclusterhubs.operator.open-cluster-management.io")
    engines = objects("multiclusterengines.multicluster.openshift.io")
    klusterlets = objects("klusterlets.operator.open-cluster-management.io")
    console = objects("consoles.operator.openshift.io")
    routes = objects("routes.route.openshift.io", "openshift-console")
    plugins = objects("consoleplugins.console.openshift.io")

    report = {
        "context": context,
        "server": oc("whoami", "--show-server"),
        "user": oc("whoami"),
        "clusterAdmin": oc("auth", "can-i", "*", "*", "--all-namespaces") == "yes",
        "clusterVersions": [
            {**identity(obj), "desired": obj.get("status", {}).get("desired"),
             "conditions": obj.get("status", {}).get("conditions", [])}
            for obj in versions
        ],
        "clusterOperators": [
            {**identity(obj), "conditions": obj.get("status", {}).get("conditions", [])}
            for obj in operators
        ],
        "nodes": [
            {**identity(obj),
             "roles": [label.removeprefix("node-role.kubernetes.io/")
                       for label in obj["metadata"].get("labels", {})
                       if label.startswith("node-role.kubernetes.io/")],
             "allocatable": obj.get("status", {}).get("allocatable", {}),
             "conditions": obj.get("status", {}).get("conditions", [])}
            for obj in nodes
        ],
        "storageClasses": [
            {**identity(obj), "provisioner": obj.get("provisioner"),
             "default": any(obj["metadata"].get("annotations", {}).get(key) == "true"
                            for key in ("storageclass.kubernetes.io/is-default-class",
                                        "storageclass.beta.kubernetes.io/is-default-class"))}
            for obj in storage
        ],
        "catalogs": [
            {**identity(obj), "connectionState": obj.get("status", {}).get("connectionState")}
            for obj in catalogs
        ],
        "packages": [package_summary(obj) for obj in packages
                     if obj["metadata"]["name"] in ("advanced-cluster-management", "multicluster-engine")],
        "subscriptions": [
            {**identity(obj),
             "spec": {key: obj.get("spec", {}).get(key) for key in
                      ("name", "channel", "source", "sourceNamespace", "installPlanApproval", "startingCSV")},
             "status": obj.get("status", {})}
            for obj in subscriptions
        ],
        "operatorGroups": [
            {**identity(obj), "targetNamespaces": obj.get("spec", {}).get("targetNamespaces")}
            for obj in groups
        ],
        "hubs": [
            {**identity(obj),
             "disableHubSelfManagement": obj.get("spec", {}).get("disableHubSelfManagement", False),
             "availabilityConfig": obj.get("spec", {}).get("availabilityConfig"),
             "status": obj.get("status", {})}
            for obj in hubs
        ],
        "engines": [
            {**identity(obj), "targetNamespace": obj.get("spec", {}).get("targetNamespace"),
             "components": [{"name": component["name"], "enabled": component["enabled"]}
                            for component in obj.get("spec", {}).get("overrides", {}).get("components", [])],
             "status": obj.get("status", {})}
            for obj in engines
        ],
        "registrations": [registration(obj) for obj in klusterlets],
        "console": {
            "pluginsEnabled": [name for obj in console for name in obj.get("spec", {}).get("plugins", [])],
            "plugins": [{**identity(obj), "backend": obj.get("spec", {}).get("backend")}
                        for obj in plugins if obj["metadata"]["name"] in ("acm", "mce")],
            "urls": ["https://" + obj["spec"]["host"] for obj in routes
                     if obj["metadata"]["name"] == "console"],
        },
        "unavailableAPIs": unavailable,
    }
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, subprocess.TimeoutExpired, OSError, ValueError, KeyError) as exc:
        print(f"Discovery failed: {exc}", file=sys.stderr)
        sys.exit(1)
