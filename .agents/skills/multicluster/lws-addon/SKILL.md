---
name: lws-addon
description: Deploy and verify the LeaderWorkerSet (LWS) ACM add-on on a selected managed OpenShift cluster using addon-contrib deploy-ocp manifests (merged upstream via PR 141). Use for LWS installation, OLM rollout troubleshooting, work-agent RBAC, or end-to-end LeaderWorkerSet checks.
compatibility: Requires oc with kustomize support, git, Python 3.9+ with PyYAML, authenticated hub and spoke kubeconfigs, cluster-admin access, ACM template-based add-ons, cert-manager on the spoke, and OLM Classic with a reachable Red Hat operator catalog.
---

# Deploy the LeaderWorkerSet ACM add-on on OpenShift

Use `lws-addon/deploy-ocp/` from https://github.com/open-cluster-management-io/addon-contrib. This installs the Red Hat Leader Worker Set operator through OLM; do not substitute the Helm-based `deploy/` path. Resolve bundled paths relative to this skill directory (`SKILL_DIR`). Loading this agent playbook changes nothing. Never reuse a previous session's credentials, cluster URLs, temporary paths, or assumed operator versions.

## 1. Identify targets and review source

- Establish the requested ManagedCluster, hub and direct spoke connections. Pin **every cluster command** to an explicit kubeconfig and context; do not run `oc login` or switch the current context. Use existing credentials clearly associated with the target; ask if unavailable. Do not extract import/bootstrap Secrets or print tokens, kubeconfigs, pull secrets, or private keys.
- Check the spoke API endpoint matches a ManagedCluster client URL. Resolve discrepancies before mutation. State both endpoints and the exact intended target to the user.
- Require an accepted, joined, available target; inspect taints, OpenShift version, nodes/capacity, cluster operators and ACM add-on manager health. Do not bypass unhealthy-cluster scheduling with extra tolerations.
- Inspect existing LWS namespaces, CRDs, workloads, OperatorGroups, Subscriptions, CSVs, operator CRs, hub templates/configs/placements and ManagedClusterAddOns **across all clusters**. Preserve registration, hub settings, cert-manager and unrelated resources. Never overwrite a shared installation or change its placement without approval. A healthy matching installation can be verified without reapplying; an unmanaged/conflicting installation needs a migration decision, not deletion.

Set connection variables from discovery (placeholders are not literal values). Recreate helpers in every shell invocation:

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
hub get clustermanagementaddon lws-addon --ignore-not-found -o yaml
hub get addontemplate lws-addon --ignore-not-found -o yaml
hub get addondeploymentconfig lws-addon-config -n open-cluster-management --ignore-not-found -o yaml
hub get placement lws-addon-placement -n open-cluster-management --ignore-not-found -o yaml
```

Use a fresh checkout of `main` and record the exact revision:

```sh
REPO=$(mktemp -d /tmp/lws-addon.XXXXXX)
git clone --depth 1 https://github.com/open-cluster-management-io/addon-contrib.git "$REPO"
git -C "$REPO" rev-parse HEAD
```

If the user requests a specific revision, check out and review that revision instead; never silently substitute another source. Read applicable repository instructions, `lws-addon/README.md`, `lws-addon/deploy-ocp/README.md`, and **all deploy-ocp YAML** before preparation. Do not execute upstream setup, e2e, uninstall, or cleanup scripts.

## 2. Check prerequisites and scope

- Hub must serve AddOnTemplate, ClusterManagementAddOn, ManagedClusterAddOn, Placement, PlacementDecision and ManifestWork APIs; require healthy template-based add-on management.
- Require the target's `name` label to equal `$CLUSTER` (used by the exact-target constraint). If absent/wrong, investigate rather than overwrite blindly.
- Inspect ManagedClusterSets and bindings in `open-cluster-management`. The target must belong to a bound set. If the target belongs to `default` and its binding is missing, explain scope, then create **only the authorized binding**, using the cluster's served API version:

```yaml
apiVersion: cluster.open-cluster-management.io/v1beta2
kind: ManagedClusterSetBinding
metadata:
  name: default
  namespace: open-cluster-management
spec:
  clusterSet: default
```

Binding a set can also affect other existing Placements in that namespace; review them first. Do not create a global/broad binding as an unexplained workaround.

- On the **spoke**, require cert-manager's `Issuer` API and ready `cert-manager`, `cert-manager-cainjector`, `cert-manager-webhook` Deployments. If missing, offer the `cert-manager-addon` skill as a separate prerequisite; do not reinstall an existing cert-manager.
- Query fully qualified OLM resources; bare `subscriptions` can resolve to another ACM API:

```sh
spoke get packagemanifests.packages.operators.coreos.com leader-worker-set -n openshift-marketplace -o yaml
spoke get catalogsources.operators.coreos.com -n openshift-marketplace
spoke get subscriptions.operators.coreos.com -A
spoke get operatorgroups.operators.coreos.com -n openshift-lws-operator
spoke get leaderworkersetoperators.operator.openshift.io -o yaml
```

A missing operator CR API is expected before installation; distinguish NotFound from auth/network failures. Validate package `leader-worker-set`, selected channel (upstream's AddOnDeploymentConfig pins `stable-v1.0`; catalogs now also serve `stable-v1.1`. Prefer the newest channel the spoke offers, normally `stable-v1.1`, and pass it with `--channel`; switching an existing 1.0 install later needs a reinstall, see troubleshooting), source `redhat-operators`, CSV install modes and platform requirements. Discover current versions; catalog presence alone does not prove supported compatibility. Inspect existing `openshift-lws-operator` namespace contents and ownership; never create a second OperatorGroup or adopt unrelated resources silently.

Disclose that upstream sets `installPlanApproval: Automatic`, including future upgrades. Use only an acceptable/authorized policy; use `Manual` if requested or required. Do not silently enable automatic upgrades.

## 3. Prepare, stage and activate

Check `hub explain addontemplate.spec.agentSpec --recursive`: `manifestConfigs` must be alongside `workload`, not nested under it.

The offline helper accepts the rendered **deploy-ocp** resources, fixes feedback nesting if needed, preserves package/catalog variables, sets explicit OLM approval, and constrains **every ORed Placement predicate** to the target's `name` label. It refuses unexpected input and existing output files. It is not a migration tool.

The helper accepts one namespaced OperatorGroup at most, targeting only the operator namespace. `--channel` overrides the deployment config variable, not the catalog.

```sh
# Local rendering only; no cluster contact.
oc kustomize "$REPO/lws-addon/deploy-ocp" > "$REPO/rendered.yaml"
APPROVAL='<Automatic or Manual, as disclosed/authorized>'
CHANNEL='<reviewed channel>'
python3 "$SKILL_DIR/scripts/prepare_manifests.py" \
  --source "$REPO/rendered.yaml" --output "$REPO/staged.yaml" \
  --activation-output "$REPO/activation.yaml" \
  --cluster "$CLUSTER" --approval "$APPROVAL" --channel "$CHANNEL"
hub apply --dry-run=server -f "$REPO/staged.yaml" -f "$REPO/activation.yaml"
```

Read/compare rendered and prepared manifests, including RBAC, namespaces, approval, feedback and all Placement predicates. Explain local changes. Keep `agentInstallNamespace: ""`; the template uses `openshift-lws-operator`. Review any channel/catalog overrides separately. Do not suppress schema validation or discard fields on errors.

Only after all dry-runs pass and scope/ownership checks are still valid:

```sh
hub apply -f "$REPO/staged.yaml" || exit 1
hub label managedcluster "$CLUSTER" addon.open-cluster-management.io/lws=enabled || exit 1
hub get placementdecisions -n open-cluster-management \
  -l cluster.open-cluster-management.io/placement=lws-addon-placement -o yaml
```

Skip an already-enabled label; review conflicting values. Before activating, poll all PlacementDecision objects for up to 10 minutes and require their combined decisions to contain exactly `$CLUSTER`. Stop on unexpected targets or timeout. Then `hub apply -f "$REPO/activation.yaml"` (the ClusterManagementAddOn alone) and recheck decisions after rollout. Do not create a ManagedClusterAddOn by hand.

## 4. Verify hub, OLM and operand

Bound object-creation polling and each rollout stage (normally 10 minutes). Wait for resources to exist before `oc wait`. Discover `$WORK` from rendered ManifestWorks (commonly `addon-lws-addon-deploy-0`):

```sh
hub get managedclusteraddon lws-addon -n "$CLUSTER" -o yaml
hub get manifestworks -n "$CLUSTER"
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
spoke get subscriptions.operators.coreos.com leader-worker-set -n openshift-lws-operator -o yaml
```

Require ManagedClusterAddOn `Available=True`, `Progressing=False`, not degraded, and ManifestWork `Applied=True`, `Available=True`. **These do not establish OLM/operand readiness.**

For `Manual`, inspect only the Subscription's referenced InstallPlan, association and `spec.clusterServiceVersionNames`. Approve only a reviewed initial plan for the selected CSV; unexpected dependencies or upgrades need separate review. Never approve every pending plan.

Require Subscription `AtLatestKnown`, `installedCSV` matching the reviewed release, that exact CSV `Succeeded`, and its operator Deployment ready. Report unexpected versions without declaring success. Query CSV by `installedCSV`, not just labels. Then:

```sh
spoke get leaderworkersetoperator cluster -o yaml
spoke rollout status deployment/openshift-lws-operator -n openshift-lws-operator --timeout=300s
spoke rollout status deployment/lws-controller-manager -n openshift-lws-operator --timeout=300s
spoke get deployments,pods -n openshift-lws-operator
spoke get crd leaderworkersets.leaderworkerset.x-k8s.io
```

Use actual Deployment names from the reviewed CSV if they change. Require operator CR `Available=True`, `Degraded=False` and all desired controller replicas ready (observed **2/2**, not a permanent default). Its Available condition can precede pod readiness. Verify hub ManifestWork Subscription feedback includes `installedCSV` and `state`. Report missing/delayed feedback separately from spoke health.

**DisaggregatedSet is optional:** the observed Red Hat operator did not install its CRDs, despite upstream README verification examples. Discover served APIs; never require DisaggregatedSet or install upstream CRDs over the operator to pass verification. Test it only if supported and separately requested.

## 5. Smoke test through ManifestWork and clean up

Create a **fresh unique namespace** on the spoke using `metadata.generateName: lws-addon-smoke-`. Record the returned name as `$SMOKE`; stop on empty/failed creation. Before applying any workload, create the bundled `assets/smoke-network-policy.yaml` NetworkPolicy in `$SMOKE` on the spoke (set `metadata.namespace: $SMOKE`), so the namespace's pods are network-isolated. Generate a unique `$TEST_WORK` name, confirm it does not exist on the hub, and create (not overwrite) a ManifestWork in `$CLUSTER` whose sole manifest is the bundled `assets/smoke-test.yaml`, with `metadata.namespace` set to `$SMOKE`. Use a YAML parser for embedding; never hard-code a previous test namespace. Keep the namespace and NetworkPolicy outside ManifestWork ownership so test cleanup can be handled explicitly. The asset deliberately sets no `runAsUser`: OpenShift's restricted-v2 SCC assigns a UID from the namespace range and rejects a fixed one.

This exercises the work agent's aggregated workload permissions as well as the CRD, webhook, controller and pods. Wait for ManifestWork `Applied=True`, then:

```sh
spoke wait leaderworkerset smoke-lws -n "$SMOKE" \
  --for=jsonpath='{.status.readyReplicas}'=1 --timeout=240s
spoke get leaderworkersets,pods -n "$SMOKE"
```

Require one ready group with two Ready pods. The test is CPU-only and does not prove GPU/multi-host inference or gang scheduling. Do not enable feature gates requiring newer Kubernetes APIs to make it pass.

On success or failure, collect bounded diagnostics then delete **only this run's recorded test ManifestWork**, wait for its deletion, and delete **only this run's new namespace** with a bounded wait. Confirm both absent. Do not delete addon-generated ManifestWorks, operator namespaces, CRDs, Subscriptions or add-on labels as test cleanup; never strip finalizers. If cleanup fails, report exact leftovers.

Read `references/troubleshooting.md` on failure. Recheck add-on, Placement scope, operator and controller health after cleanup. Final report: target/endpoints, source revision, local changes/prepared path, binding/labels, approval policy, CSV/version, controller replicas, hub feedback, functional test result/cleanup, and limitations (including unavailable optional APIs).
