---
name: jobset-addon
description: Deploy and verify the JobSet ACM add-on on a selected managed OpenShift cluster using addon-contrib deploy-ocp manifests (merged upstream via PR 142). Use for JobSet installation, OLM rollout troubleshooting, work-agent RBAC, or end-to-end JobSet completion checks.
compatibility: Requires oc with kustomize support, git, Python 3.9+ with PyYAML, authenticated hub and spoke kubeconfigs, cluster-admin access, ACM template-based add-ons, cert-manager on the spoke, and OLM Classic with a reachable Red Hat operator catalog.
---

# Deploy the JobSet ACM add-on on OpenShift

Use `jobset-addon/deploy-ocp/` from https://github.com/open-cluster-management-io/addon-contrib. This installs the Red Hat JobSet operator through OLM, **not** the upstream Helm chart in `deploy/`. Resolve bundled paths relative to this skill directory (`SKILL_DIR`). Loading this agent playbook changes nothing. Never reuse previous session credentials, endpoints, temporary paths or assumed operator versions.

## 1. Identify targets and review source

- Establish the exact requested ManagedCluster, hub and direct spoke connections. Pin **every cluster command** to an explicit kubeconfig and context. Never run `oc login`, switch current context, print credentials, or extract import/bootstrap Secrets to gain access. Use existing credentials clearly associated with the target; ask if unavailable.
- Confirm the spoke API endpoint matches a ManagedCluster client URL. Resolve mismatches before mutation. Tell the user both endpoints and the proposed scope.
- Require accepted, joined, available target status; inspect taints, OpenShift version, node health/capacity, cluster operators and ACM add-on manager health. Do not add tolerations to deploy to an unhealthy cluster.
- Inspect existing JobSet workloads, CRDs, namespaces, operator CRs, Subscriptions, CSVs, OperatorGroups, hub templates/configs/placements and ManagedClusterAddOns **across all clusters**. Preserve registration, hub settings, cert-manager and unrelated resources. A healthy matching installation can be verified without reapplying. Conflicting/unmanaged or shared installations need a reviewed migration/change plan, not deletion or silent adoption.

Set connection variables from discovery; placeholders are not literal. Recreate helpers in every shell invocation:

```sh
HUB_KUBECONFIG='<existing hub kubeconfig>'
HUB_CTX='<hub context>'
SPOKE_KUBECONFIG='<existing spoke kubeconfig>'
SPOKE_CTX='<spoke context>'
CLUSTER='<requested ManagedCluster>'
hub() { oc --kubeconfig="$HUB_KUBECONFIG" --context="$HUB_CTX" --request-timeout=30s "$@"; }
spoke() { oc --kubeconfig="$SPOKE_KUBECONFIG" --context="$SPOKE_CTX" --request-timeout=30s "$@"; }
hub whoami --show-server
spoke whoami --show-server
hub get managedcluster "$CLUSTER" -o yaml
hub get managedclusteraddons -A
hub get clustermanagementaddon jobset-addon --ignore-not-found -o yaml
hub get addontemplate jobset-addon --ignore-not-found -o yaml
hub get addondeploymentconfig jobset-addon-config -n open-cluster-management --ignore-not-found -o yaml
hub get placement jobset-addon-placement -n open-cluster-management --ignore-not-found -o yaml
```

Use a fresh checkout of `main` and record the exact revision:

```sh
REPO=$(mktemp -d /tmp/jobset-addon.XXXXXX)
git clone --depth 1 https://github.com/open-cluster-management-io/addon-contrib.git "$REPO"
git -C "$REPO" rev-parse HEAD
```

If the user requests a specific revision, check out and review that revision instead; do not silently substitute sources. Read applicable repository instructions, `jobset-addon/README.md`, `jobset-addon/deploy-ocp/README.md` and **all deploy-ocp YAML** before preparation. Do not execute upstream setup, e2e, uninstall or cleanup scripts.

## 2. Check prerequisites and scope

- Require the hub's AddOnTemplate, ClusterManagementAddOn, ManagedClusterAddOn, Placement, PlacementDecision and ManifestWork APIs and healthy template-based add-on management.
- Require the target's `name` label to equal `$CLUSTER`; it scopes the prepared Placement. Investigate a missing/wrong value rather than blindly overwrite it.
- Inspect ManagedClusterSets and bindings in `open-cluster-management`; the target must belong to a bound set. If it belongs to `default` and the binding is missing, explain impact and create **only the authorized binding**, using the live served API version:

```yaml
apiVersion: cluster.open-cluster-management.io/v1beta2
kind: ManagedClusterSetBinding
metadata:
  name: default
  namespace: open-cluster-management
spec:
  clusterSet: default
```

A new binding can affect other existing Placements in that namespace. Review them first; do not create a broad/global binding as an unexplained workaround.

- Require cert-manager's `Issuer` API and ready `cert-manager`, `cert-manager-cainjector`, `cert-manager-webhook` Deployments on the **spoke**. If absent, offer the `cert-manager-addon` skill as a separate prerequisite; never reinstall a healthy existing cert-manager.
- Query fully qualified OLM resources, because bare `subscriptions` can resolve to an ACM API:

```sh
spoke get packagemanifests.packages.operators.coreos.com job-set -n openshift-marketplace -o yaml
spoke get catalogsources.operators.coreos.com -n openshift-marketplace
spoke get subscriptions.operators.coreos.com -A
spoke get operatorgroups.operators.coreos.com -n openshift-jobset-operator
spoke get jobsetoperators.operator.openshift.io -o yaml
```

The package/Subscription is **`job-set`**, not `jobset-operator` (the latter occurs in the CSV name). A missing operator CR API is normal before installation; do not hide auth/network failures. Check selected channel (observed `stable-v1.0`, the only JobSet channel at the time; pick the newest channel the spoke's catalog offers and pass it with `--channel` if it differs from upstream), source `redhat-operators`, source health, CSV install modes and Kubernetes/OpenShift requirements. Upstream states OCP 4.18+; verify current support rather than infer compatibility from package presence. Inspect contents and ownership of `openshift-jobset-operator`; never create a second OperatorGroup or take over unrelated resources.

Disclose upstream `installPlanApproval: Automatic`, including future upgrades. Use only an acceptable/authorized policy; use `Manual` if requested or required. Do not silently enable automatic upgrades.

## 3. Prepare, stage and activate

The offline helper reads **rendered deploy-ocp** YAML, validates expected resources/package/operator CR, sets explicit OLM approval, and adds an exact-target constraint to **every ORed Placement predicate**, preserving opt-in selectors and channel/catalog variables. It also relocates `manifestConfigs` from `spec.agentSpec.workload` to `spec.agentSpec` if needed (the merged upstream template already has it correct). Ambiguous nesting or unexpected input fails closed. Existing output files are never overwritten. It is not a migration tool.

The helper accepts one namespaced OperatorGroup at most, targeting only the operator namespace. `--channel` overrides the deployment config variable, not the catalog.

```sh
# Local rendering only; no cluster contact.
oc kustomize "$REPO/jobset-addon/deploy-ocp" > "$REPO/rendered.yaml"
APPROVAL='<Automatic or Manual, as disclosed/authorized>'
python3 "$SKILL_DIR/scripts/prepare_manifests.py" \
  --source "$REPO/rendered.yaml" --output "$REPO/staged.yaml" \
  --activation-output "$REPO/activation.yaml" \
  --cluster "$CLUSTER" --approval "$APPROVAL"   # optional: --channel <reviewed channel>
hub apply --dry-run=server -f "$REPO/staged.yaml" -f "$REPO/activation.yaml"
```

Read/compare rendered and prepared resources, RBAC, feedback, namespaces, approval and all Placement predicates; explain changes. Keep `agentInstallNamespace: ""` so manifests retain `openshift-jobset-operator`. Review any catalog/channel adjustment separately. If schema differs, inspect `hub explain addontemplate.spec.agentSpec --recursive`; never suppress validation or discard fields to force success.

For a new installation, once dry-runs pass and ownership/scope checks remain valid:

```sh
hub apply -f "$REPO/staged.yaml" || exit 1
hub label managedcluster "$CLUSTER" addon.open-cluster-management.io/jobset=enabled || exit 1
hub get placementdecisions -n open-cluster-management \
  -l cluster.open-cluster-management.io/placement=jobset-addon-placement -o yaml
```

Skip an already-enabled label; review conflicting values. Before activating, poll all PlacementDecision objects for up to 10 minutes and require their combined decisions to contain exactly `$CLUSTER`. Stop on unexpected targets or timeout. Then `hub apply -f "$REPO/activation.yaml"` (the ClusterManagementAddOn alone) and recheck decisions after rollout. Do not create a ManagedClusterAddOn by hand.

## 4. Verify hub, OLM and operand

Bound object creation and each rollout stage (normally 10 minutes). Wait for objects to exist before `oc wait`. Discover `$WORK` (commonly `addon-jobset-addon-deploy-0`):

```sh
hub get managedclusteraddon jobset-addon -n "$CLUSTER" -o yaml
hub get manifestworks -n "$CLUSTER"
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
spoke get subscriptions.operators.coreos.com job-set -n openshift-jobset-operator -o yaml
```

Require ManagedClusterAddOn `Available=True`, `Progressing=False`, not degraded, and ManifestWork `Applied=True`, `Available=True`. **Available only means manifests applied; OLM and the operand can still be starting.**

If `Manual`, inspect the Subscription's referenced InstallPlan, its association and `spec.clusterServiceVersionNames`. Approve only a reviewed initial plan containing the selected CSV; unexpected dependencies or upgrades need separate review. Never approve every pending plan.

Require Subscription `AtLatestKnown`, `installedCSV` matching the reviewed release, that exact CSV `Succeeded`, and its operator Deployment ready. Report unexpected versions without declaring success. Query CSV by the Subscription's field rather than assume labels match. Then:

```sh
spoke get jobsetoperator cluster -o yaml
spoke rollout status deployment/jobset-operator -n openshift-jobset-operator --timeout=300s
spoke rollout status deployment/jobset-controller-manager -n openshift-jobset-operator --timeout=300s
spoke get deployments,pods -n openshift-jobset-operator
spoke get crd jobsets.jobset.x-k8s.io
```

Use discovered operator Deployment names if the CSV changes. Require operator CR `Available=True`, `Degraded=False` and every desired controller replica ready (observed **1/1**, not a permanent default); CR Available can precede pod readiness. Verify ManifestWork Subscription feedback contains `installedCSV` and `state`; distinguish delayed/missing feedback from verified spoke health.

The Red Hat operator can bundle an older JobSet than upstream Helm. Inspect the served CRD before using new fields or feature gates. Do not overlay upstream CRDs or enable Workload-Aware Scheduling on an incompatible cluster to pass a test.

## 5. Smoke test through ManifestWork and clean up

Create a **fresh unique namespace** on the spoke using `metadata.generateName: jobset-addon-smoke-`. Record the returned name as `$SMOKE`; stop on empty/failed creation. Generate a unique `$TEST_WORK` name, confirm absent on the hub, and create (not overwrite) a ManifestWork in `$CLUSTER` embedding the bundled `assets/smoke-test.yaml` with `metadata.namespace` set to `$SMOKE`. Use a YAML parser, not raw string substitution. Never reuse a previous namespace; keep it outside ManifestWork ownership for explicit cleanup. The asset deliberately sets no `runAsUser`: OpenShift's restricted-v2 SCC assigns a UID from the namespace range and rejects a fixed one.

This exercises aggregated work-agent RBAC, the CRD, webhook, controller and child Jobs. Wait for ManifestWork `Applied=True`, then:

```sh
spoke wait jobset smoke-jobset -n "$SMOKE" --for=condition=Completed --timeout=240s
spoke get jobsets,jobs,pods -n "$SMOKE"
```

Require JobSet `Completed=True`, both child Jobs complete and both pods Succeeded. This CPU-only test does not prove distributed training, GPU placement or gang scheduling.

Whether success or failure, collect bounded diagnostics first. Delete **only this run's recorded test ManifestWork**, wait for deletion, then delete **only this run's new namespace** with bounded waits. Confirm both absent. Do not delete addon-generated ManifestWorks, operator namespaces, CRDs, Subscriptions or opt-in labels as test cleanup; never strip finalizers. Report exact leftovers if cleanup fails.

Read `references/troubleshooting.md` on failure. Recheck target/add-on health, Placement scope, operator and controller after cleanup. Final report: target/endpoints, source revision, prepared path/local corrections, binding/labels, approval policy, CSV/version, controller replicas, hub feedback, functional test and cleanup, unresolved warnings and untested features.
