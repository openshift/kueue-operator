#!/usr/bin/env python3
"""Render Kueue + MultiKueue manifests for an ACM hub and its workers.

Purely local: never invokes oc, reads credentials, or contacts a cluster.
Writes one YAML file per apply step into a new output directory:

  10-hub-kueue-operator.yaml           hub: Namespace, OperatorGroup, Subscription
  20-hub-kueue-cr.yaml                 hub: Kueue CR (after the hub CSV succeeds)
  30-<cluster>-operator-work.yaml      hub: ManifestWork installing the operator on
                                       <cluster>, plus an aggregate-to-work ClusterRole
                                       so the work agent may manage Kueue CRs
  40-<cluster>-kueue-cr-work.yaml      hub: ManifestWork with the worker's Kueue CR
  50-<cluster>-worker.yaml             worker (direct): MultiKueue service account,
                                       token Secret, scoped RBAC, worker queues
  60-hub-multikueue.yaml               hub: MultiKueueCluster(s) (kubeconfig Secret),
                                       MultiKueueConfig, AdmissionCheck, manager queues

The kubeconfig Secrets themselves are created separately (build_kubeconfig.py),
so no credential ever passes through this renderer.
"""

import argparse
import copy
from pathlib import Path
import re
import sys

import yaml

OPERATOR_NAMESPACE = "openshift-kueue-operator"
PACKAGE = "kueue-operator"
WORKER_SA = "multikueue-sa"
WORKER_TOKEN_SECRET = "multikueue-sa-token"
WORKER_ROLE = "multikueue-worker"
WORK_AGENT_ROLE = "open-cluster-management:kueue-operator:work"
MANAGED_NS_LABEL = "kueue.openshift.io/managed"
KUEUE_API = "kueue.x-k8s.io/v1beta2"

# Kueue operator framework name -> (API group, plural) the worker SA must manage.
FRAMEWORK_RESOURCES = {
    "BatchJob": ("batch", "jobs"),
    "JobSet": ("jobset.x-k8s.io", "jobsets"),
    "LeaderWorkerSet": ("leaderworkerset.x-k8s.io", "leaderworkersets"),
}
# The operator implicitly enables Pod integration for these frameworks, and the
# MultiKueue pod-based adapters need to manage pods on the worker.
POD_BACKED = {"LeaderWorkerSet"}

DNS_LABEL = re.compile(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?")
DNS_SUBDOMAIN = re.compile(r"[a-z0-9](?:[-a-z0-9.]*[a-z0-9])?")
QUANTITY = re.compile(r"[0-9]+(?:\.[0-9]+)?(?:m|k|Ki|Mi|Gi|Ti|M|G|T)?")


def check_label(value, what):
    if len(value) > 63 or not DNS_LABEL.fullmatch(value):
        raise ValueError(f"{what} must be a DNS label: {value!r}")


def check_subdomain(value, what):
    if len(value) > 253 or not DNS_SUBDOMAIN.fullmatch(value):
        raise ValueError(f"{what} must be a DNS subdomain: {value!r}")


def secret_name(cluster):
    return f"{cluster}-kubeconfig"


def operator_install(channel, approval):
    return [
        {"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": OPERATOR_NAMESPACE}},
        {"apiVersion": "operators.coreos.com/v1", "kind": "OperatorGroup",
         "metadata": {"name": OPERATOR_NAMESPACE, "namespace": OPERATOR_NAMESPACE},
         # The kueue-operator CSV supports only AllNamespaces.
         "spec": {}},
        {"apiVersion": "operators.coreos.com/v1alpha1", "kind": "Subscription",
         "metadata": {"name": PACKAGE, "namespace": OPERATOR_NAMESPACE},
         "spec": {"channel": channel, "name": PACKAGE, "source": "redhat-operators",
                  "sourceNamespace": "openshift-marketplace",
                  "installPlanApproval": approval}},
    ]


def kueue_cr(frameworks):
    return {"apiVersion": "kueue.openshift.io/v1", "kind": "Kueue",
            "metadata": {"name": "cluster"},
            "spec": {"managementState": "Managed",
                     "config": {"integrations": {"frameworks": list(frameworks)}}}}


def work_agent_role():
    return {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
            "metadata": {"name": WORK_AGENT_ROLE,
                         "labels": {"open-cluster-management.io/aggregate-to-work": "true"}},
            "rules": [{"apiGroups": ["kueue.openshift.io"],
                       "resources": ["kueues", "kueues/status"],
                       "verbs": ["get", "list", "watch", "create", "update", "patch", "delete"]}]}


def manifestwork(name, cluster, manifests, configs):
    return {"apiVersion": "work.open-cluster-management.io/v1", "kind": "ManifestWork",
            "metadata": {"name": name, "namespace": cluster},
            "spec": {"workload": {"manifests": manifests}, "manifestConfigs": configs}}


def operator_work(cluster, channel, approval):
    feedback = [{"resourceIdentifier": {"group": "operators.coreos.com",
                                        "resource": "subscriptions", "name": PACKAGE,
                                        "namespace": OPERATOR_NAMESPACE},
                 "feedbackRules": [{"type": "JSONPaths", "jsonPaths": [
                     {"name": "installedCSV", "path": ".status.installedCSV"},
                     {"name": "state", "path": ".status.state"}]}]}]
    manifests = operator_install(channel, approval) + [work_agent_role()]
    return manifestwork("kueue-operator", cluster, manifests, feedback)


def kueue_cr_work(cluster, frameworks):
    paths = [{"name": t, "path": f'.status.conditions[?(@.type=="{t}")].status'}
             for t in ("Available", "Degraded", "CertManagerAvailable")]
    paths.append({"name": "degradedMessage",
                  "path": '.status.conditions[?(@.type=="Degraded")].message'})
    feedback = [{"resourceIdentifier": {"group": "kueue.openshift.io", "resource": "kueues",
                                        "name": "cluster"},
                 "feedbackRules": [{"type": "JSONPaths", "jsonPaths": paths}]}]
    return manifestwork("kueue-cr", cluster, [kueue_cr(frameworks)], feedback)


def worker_rules(frameworks):
    rw = ["create", "delete", "get", "list", "watch", "update", "patch"]
    status = ["get", "update", "patch"]
    targets = [FRAMEWORK_RESOURCES[f] for f in frameworks]
    targets.append(("kueue.x-k8s.io", "workloads"))
    if POD_BACKED.intersection(frameworks):
        targets.append(("", "pods"))
    rules = []
    for group, plural in targets:
        rules.append({"apiGroups": [group], "resources": [plural], "verbs": rw})
        rules.append({"apiGroups": [group], "resources": [f"{plural}/status"], "verbs": status})
    return rules


def queues(namespace, flavor, cq, lq, cpu, memory, admission_check=None):
    cluster_queue = {
        "apiVersion": KUEUE_API, "kind": "ClusterQueue", "metadata": {"name": cq},
        "spec": {"namespaceSelector": {}, "resourceGroups": [{
            "coveredResources": ["cpu", "memory"],
            "flavors": [{"name": flavor, "resources": [
                {"name": "cpu", "nominalQuota": cpu},
                {"name": "memory", "nominalQuota": memory}]}]}]}}
    if admission_check:
        cluster_queue["spec"]["admissionChecksStrategy"] = {
            "admissionChecks": [{"name": admission_check}]}
    return [
        {"apiVersion": "v1", "kind": "Namespace",
         "metadata": {"name": namespace, "labels": {MANAGED_NS_LABEL: "true"}}},
        {"apiVersion": KUEUE_API, "kind": "ResourceFlavor", "metadata": {"name": flavor}},
        cluster_queue,
        {"apiVersion": KUEUE_API, "kind": "LocalQueue",
         "metadata": {"name": lq, "namespace": namespace}, "spec": {"clusterQueue": cq}},
    ]


def worker(frameworks, q):
    identity = [
        {"apiVersion": "v1", "kind": "ServiceAccount",
         "metadata": {"name": WORKER_SA, "namespace": OPERATOR_NAMESPACE}},
        {"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/service-account-token",
         "metadata": {"name": WORKER_TOKEN_SECRET, "namespace": OPERATOR_NAMESPACE,
                      "annotations": {"kubernetes.io/service-account.name": WORKER_SA}}},
        {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
         "metadata": {"name": WORKER_ROLE}, "rules": worker_rules(frameworks)},
        {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding",
         "metadata": {"name": WORKER_ROLE},
         "roleRef": {"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole",
                     "name": WORKER_ROLE},
         "subjects": [{"kind": "ServiceAccount", "name": WORKER_SA,
                       "namespace": OPERATOR_NAMESPACE}]},
    ]
    return identity + queues(**q)


def hub_multikueue(clusters, mk_config, admission_check, q):
    docs = [{"apiVersion": KUEUE_API, "kind": "MultiKueueCluster", "metadata": {"name": c},
             "spec": {"clusterSource": {"kubeConfig": {
                 "locationType": "Secret", "location": secret_name(c)}}}}
            for c in clusters]
    docs.append({"apiVersion": KUEUE_API, "kind": "MultiKueueConfig",
                 "metadata": {"name": mk_config}, "spec": {"clusters": list(clusters)}})
    docs.append({"apiVersion": KUEUE_API, "kind": "AdmissionCheck",
                 "metadata": {"name": admission_check},
                 "spec": {"controllerName": "kueue.x-k8s.io/multikueue",
                          "parameters": {"apiGroup": "kueue.x-k8s.io",
                                         "kind": "MultiKueueConfig", "name": mk_config}}})
    return docs + queues(admission_check=admission_check, **q)


def render(clusters, channel, approval, frameworks, namespace="multikueue-demo",
           flavor="default-flavor", cluster_queue="cluster-queue", local_queue="user-queue",
           cpu="6", memory="24Gi", mk_config="multikueue-config", admission_check="multikueue"):
    """Return {filename: [documents]}; validates every input first."""
    if not clusters:
        raise ValueError("at least one --cluster is required")
    if len(set(clusters)) != len(clusters):
        raise ValueError("duplicate --cluster")
    for c in clusters:
        check_label(c, "cluster")
        if c == "local-cluster":
            raise ValueError("local-cluster is the hub itself, not a MultiKueue worker")
    if approval not in ("Automatic", "Manual"):
        raise ValueError("approval must be Automatic or Manual")
    if not re.fullmatch(r"[A-Za-z0-9][-A-Za-z0-9._]*", channel):
        raise ValueError(f"invalid channel: {channel!r}")
    if not frameworks or len(set(frameworks)) != len(frameworks):
        raise ValueError("frameworks must be non-empty and unique")
    unknown = [f for f in frameworks if f not in FRAMEWORK_RESOURCES]
    if unknown:
        raise ValueError(f"unsupported frameworks {unknown}; supported: {sorted(FRAMEWORK_RESOURCES)}")
    check_label(namespace, "namespace")
    check_label(local_queue, "local queue")
    for value, what in ((flavor, "flavor"), (cluster_queue, "cluster queue"),
                        (mk_config, "MultiKueueConfig"), (admission_check, "admission check")):
        check_subdomain(value, what)
    for value, what in ((cpu, "cpu"), (memory, "memory")):
        if not QUANTITY.fullmatch(value):
            raise ValueError(f"{what} must be a plain resource quantity: {value!r}")

    q = {"namespace": namespace, "flavor": flavor, "cq": cluster_queue, "lq": local_queue,
         "cpu": cpu, "memory": memory}
    files = {
        "10-hub-kueue-operator.yaml": operator_install(channel, approval),
        "20-hub-kueue-cr.yaml": [kueue_cr(frameworks)],
    }
    for c in clusters:
        files[f"30-{c}-operator-work.yaml"] = [operator_work(c, channel, approval)]
        files[f"40-{c}-kueue-cr-work.yaml"] = [kueue_cr_work(c, frameworks)]
        files[f"50-{c}-worker.yaml"] = worker(frameworks, q)
    files["60-hub-multikueue.yaml"] = hub_multikueue(clusters, mk_config, admission_check, q)
    return copy.deepcopy(files)


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--cluster", action="append", required=True,
                   help="ManagedCluster name of a MultiKueue worker (repeatable)")
    p.add_argument("--channel", required=True, help="reviewed kueue-operator channel, e.g. stable-v1.5")
    p.add_argument("--approval", required=True, choices=["Automatic", "Manual"],
                   help="OLM installPlanApproval, as disclosed/authorized")
    p.add_argument("--frameworks", default="BatchJob,JobSet,LeaderWorkerSet",
                   help="comma-separated Kueue integrations (default: %(default)s)")
    p.add_argument("--namespace", default="multikueue-demo")
    p.add_argument("--flavor", default="default-flavor")
    p.add_argument("--cluster-queue", default="cluster-queue")
    p.add_argument("--local-queue", default="user-queue")
    p.add_argument("--cpu", default="6", help="nominal CPU quota (hub and each worker)")
    p.add_argument("--memory", default="24Gi", help="nominal memory quota (hub and each worker)")
    p.add_argument("--output-dir", type=Path, required=True, help="new directory; refuses existing")
    a = p.parse_args(argv)
    try:
        files = render(a.cluster, a.channel, a.approval,
                       [f.strip() for f in a.frameworks.split(",") if f.strip()],
                       namespace=a.namespace, flavor=a.flavor, cluster_queue=a.cluster_queue,
                       local_queue=a.local_queue, cpu=a.cpu, memory=a.memory)
        a.output_dir.mkdir(parents=True, exist_ok=False)
    except (ValueError, FileExistsError) as err:
        print(f"error: {err}", file=sys.stderr)
        return 2
    for name, docs in files.items():
        (a.output_dir / name).write_text(yaml.safe_dump_all(docs, sort_keys=False))
        print(a.output_dir / name)
    return 0


if __name__ == "__main__":
    sys.exit(main())
