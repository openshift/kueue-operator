---
name: multikueue-secret-setup
description: Install the Red Hat build of Kueue on an ACM hub and its managed OpenShift clusters, enable Job/JobSet/LeaderWorkerSet integrations, and connect them with MultiKueue using kubeconfig Secrets backed by a scoped worker service account. Use for MultiKueue environment setup, Kueue-over-ACM installation, MultiKueueCluster connection problems, or end-to-end MultiKueue dispatch checks.
compatibility: Requires oc, Python 3.9+ with PyYAML, an authenticated hub kubeconfig, a kubeconfig for each worker (needed to read the worker token), cluster-admin, ACM ManifestWork, cert-manager on every cluster, and OLM Classic with the Red Hat kueue-operator package. JobSet/LWS integrations require those operators on the hub and every worker.
---

# Set up MultiKueue across an ACM hub and managed clusters (kubeconfig Secrets)

The ACM hub is the MultiKueue **manager**; each selected ManagedCluster is a **worker**. Kueue is installed on the hub directly and on workers through hub ManifestWorks. Each worker gets a dedicated service account whose token goes into a hub Secret referenced by a `MultiKueueCluster` (`clusterSource.kubeConfig.locationType: Secret`). Resolve bundled paths relative to this skill directory (`SKILL_DIR`). Loading this playbook changes nothing. Never reuse a previous session's credentials, cluster URLs, temporary paths, or assumed versions.

## 1. Identify targets (read-only)

- Establish the hub and each requested worker ManagedCluster. Pin **every command** to an explicit kubeconfig and context; do not `oc login` or switch the current context. Use existing credentials clearly associated with each target; ask if unavailable (cluster-bot clusters usually have a downloaded `*.kubeconfig`; match it by `server:`). Do not extract import/bootstrap Secrets or print tokens, kubeconfigs or private keys.
- Match each worker kubeconfig's API server to the ManagedCluster's client URL before mutation. State hub endpoint, worker endpoints, and the exact intended workers to the user.
- Require every worker `HubAcceptedManagedCluster`, `ManagedClusterJoined` and `ManagedClusterConditionAvailable` True. `local-cluster` is the hub itself and is never a worker.

```sh
HUB_KUBECONFIG='<hub kubeconfig>'; HUB_CTX='<hub context>'
W_KUBECONFIG='<worker kubeconfig>'; W_CTX='<worker context>'
CLUSTER='<worker ManagedCluster name>'
hub() { oc --kubeconfig="$HUB_KUBECONFIG" --context="$HUB_CTX" --request-timeout=30s "$@"; }
wk()  { oc --kubeconfig="$W_KUBECONFIG" --context="$W_CTX" --request-timeout=30s "$@"; }
hub whoami --show-server; wk whoami --show-server
hub get managedcluster "$CLUSTER" -o wide
hub get manifestwork -n "$CLUSTER"
```

Recreate the helpers in every shell invocation; repeat worker steps per worker.

## 2. Check prerequisites and existing state

On the hub **and** each worker (use fully qualified names; bare `subscriptions` and `workloads` can resolve to other APIs):

```sh
X=hub   # then X=wk
$X get csv.operators.coreos.com -A | grep -Ei 'kueue|cert-manager|jobset|leader-worker'
$X get kueues.kueue.openshift.io --ignore-not-found
$X get subscriptions.operators.coreos.com -n openshift-kueue-operator --ignore-not-found
$X get jobsetoperators.operator.openshift.io,leaderworkersetoperators.operator.openshift.io --ignore-not-found
$X get resourceflavors.kueue.x-k8s.io,clusterqueues.kueue.x-k8s.io,localqueues.kueue.x-k8s.io -A --ignore-not-found
hub get multikueueclusters.kueue.x-k8s.io,multikueueconfigs.kueue.x-k8s.io,admissionchecks.kueue.x-k8s.io --ignore-not-found
```

- **cert-manager** must be installed and ready everywhere; the Kueue CR reports `CertManagerAvailable`. If missing on a worker, offer the `cert-manager-addon` skill; on the hub, install the Red Hat cert-manager operator separately.
- **JobSet / LWS**: for each requested integration the matching operator and its `cluster` operator CR must exist on the hub and every worker (the hub needs the CRDs for the MultiKueue adapters; the Kueue operator degrades on a missing dependency). Offer `jobset-addon` / `lws-addon` for workers. Drop an integration from `--frameworks` rather than installing upstream CRDs.
- An existing Kueue installation, Kueue CR, queue, MultiKueue object, or kubeconfig Secret with a planned name is a **decision point**: verify a healthy matching setup without reapplying, or ask. Never overwrite or delete existing queues or Kueue CR configuration (other frameworks, preemption, etc.); merge only after review.
- Read the catalog and disclose choices:

```sh
hub get packagemanifests.packages.operators.coreos.com kueue-operator -n openshift-marketplace \
  -o jsonpath='{.status.defaultChannel}{"\n"}{range .status.channels[*]}{.name} {.currentCSV}{"\n"}{end}'
```

Use a reviewed channel whose current CSV matches across the hub and all workers. Check each catalog, source health, and OpenShift compatibility; channel names alone do not guarantee equal versions. Record the expected CSV and verify the actual installed CSV on each cluster before configuring MultiKueue. Stop on unexpected skew. The OperatorGroup must be `AllNamespaces`. Disclose that `Automatic` allows future upgrades; use `Manual` if requested or required.

Pick quotas from worker allocatable capacity (`wk get nodes -l node-role.kubernetes.io/worker -o custom-columns=N:.metadata.name,CPU:.status.allocatable.cpu,MEM:.status.allocatable.memory`). The hub ClusterQueue quota gates how much the manager dispatches; workers' quotas gate what actually runs.

## 3. Render manifests locally

```sh
OUT=$(mktemp -d /tmp/multikueue.XXXXXX)/manifests
NS=multikueue-demo
LOCAL_QUEUE=user-queue
FRAMEWORKS=BatchJob,JobSet,LeaderWorkerSet  # set to the approved integrations
# Repeat --cluster once per worker.
python3 "$SKILL_DIR/scripts/render_manifests.py" \
  --cluster "$CLUSTER" \
  --channel '<reviewed channel>' --approval '<Automatic|Manual>' \
  --frameworks "$FRAMEWORKS" \
  --namespace "$NS" --local-queue "$LOCAL_QUEUE" --cluster-queue cluster-queue \
  --cpu '<quota>' --memory '<quota>' \
  --output-dir "$OUT"
```

Review every rendered file in numeric order. Check for collisions by kind, namespace and name on the destination, including each ManifestWork and its embedded worker resources. Do not adopt existing objects implicitly; explain conflicts and get a reviewed reuse or migration decision. Missing CR APIs before installation are expected; distinguish that from failed access and recheck when the APIs are served. Check for conflicting OperatorGroups in the install namespace even if their names differ. Dry-run each apply (`hub apply --dry-run=server -f …`; direct worker files with `wk`). ManifestWork dry-runs validate the wrapper, not its payload.

## 4. Install Kueue on the hub

```sh
hub apply -f "$OUT/10-hub-kueue-operator.yaml"
```

For `Manual`, approve only the Subscription's referenced initial InstallPlan after verifying its association and exact reviewed CSV; unexpected dependencies or upgrades need review. Wait up to 10 minutes for `installedCSV` to match the reviewed CSV, that CSV to reach `Succeeded`, and the Kueue CRD to exist. Then:

```sh
hub apply -f "$OUT/20-hub-kueue-cr.yaml"
hub wait kueues.kueue.openshift.io/cluster --for=condition=Available --timeout=300s
hub get kueues.kueue.openshift.io cluster -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
hub rollout status deploy/kueue-controller-manager -n openshift-kueue-operator --timeout=300s
```

Require `Available=True`, `Degraded=False`, `CertManagerAvailable=True`. Confirm the rendered integrations in `configmap/kueue-manager-config` (`controller_manager_config.yaml` → `integrations.frameworks`).

## 5. Install Kueue on each worker through ManifestWork

```sh
hub apply -f "$OUT/30-$CLUSTER-operator-work.yaml"
hub get manifestwork kueue-operator -n "$CLUSTER" -o jsonpath='{range .status.conditions[*]}{.type}={.status} {end}{"\n"}{range .status.resourceStatus.manifests[*]}{.resourceMeta.kind} {.statusFeedback.values}{"\n"}{end}'
```

This ManifestWork also carries a ClusterRole labeled `open-cluster-management.io/aggregate-to-work: "true"` granting `kueues.kueue.openshift.io`; **without it the work agent is forbidden to create the Kueue CR**. Wait for Subscription feedback `state=AtLatestKnown` and `installedCSV` matching the reviewed hub CSV (for `Manual`, approve on the worker as above). Verify the worker CSV is `Succeeded` and the Kueue CRD exists. Then:

```sh
hub apply -f "$OUT/40-$CLUSTER-kueue-cr-work.yaml"
hub get manifestwork kueue-cr -n "$CLUSTER" -o jsonpath='{range .status.conditions[*]}{.type}={.status} {end}{"\n"}{.status.resourceStatus.manifests[0].statusFeedback.values}{"\n"}'
```

Require ManifestWork `Applied=True`, `Available=True`, and feedback `Available=True`, `Degraded=False`, `CertManagerAvailable=True`. ManifestWork health alone does not prove operand health: also check `wk get pods -n openshift-kueue-operator` and the worker's `kueue-manager-config` integrations.

## 6. Create the worker identity and queues; build the hub Secret

Before creating any worker identity, obtain approval for a long-lived token stored in a hub Secret. Its `ClusterRoleBinding` grants CRUD on Kueue Workloads and enabled framework resources (including Pods for LWS) **across all worker namespaces**, not just the demo namespace. It grants no Secret access. Recheck the rendered names, including ServiceAccount, token Secret, ClusterRole, ClusterRoleBinding, queues and planned hub Secret; stop on collisions unless reuse was explicitly reviewed.

```sh
wk apply --dry-run=server -f "$OUT/50-$CLUSTER-worker.yaml"
wk apply -f "$OUT/50-$CLUSTER-worker.yaml"
```

This creates the worker identity and queues. Namespace and LocalQueue names **must match** the hub's.

Build the kubeconfig without exposing the token (it is piped, never echoed or placed in argv), and verify it:

```sh
MK_KCFG="$(dirname "$OUT")/$CLUSTER-multikueue.kubeconfig"
for i in 1 2 3 4 5 6; do
  wk get secret multikueue-sa-token -n openshift-kueue-operator -o jsonpath='{.data.token}' | grep -q . && break; sleep 5
done
wk get secret multikueue-sa-token -n openshift-kueue-operator -o jsonpath='{.data.token}' | base64 -d |
  python3 "$SKILL_DIR/scripts/build_kubeconfig.py" --cluster "$CLUSTER" \
    --source-kubeconfig "$W_KUBECONFIG" --source-context "$W_CTX" --output "$MK_KCFG"
oc --kubeconfig="$MK_KCFG" --context="$CLUSTER" whoami  # system:serviceaccount:openshift-kueue-operator:multikueue-sa
oc --kubeconfig="$MK_KCFG" --context="$CLUSTER" auth can-i create workloads.kueue.x-k8s.io -n "$NS"  # yes
oc --kubeconfig="$MK_KCFG" --context="$CLUSTER" auth can-i get secrets -n "$NS"  # no
```

The helper copies only the server URL and CA from the worker kubeconfig, rejects `insecure-skip-tls-verify`, writes mode 0600, and refuses overwrite. Then create the Secret in the **Kueue namespace** on the hub (do not replace an existing one without review):

```sh
hub create secret generic "$CLUSTER-kubeconfig" -n openshift-kueue-operator --from-file=kubeconfig="$MK_KCFG"
```

Verify the hub Secret exists without printing its contents (`hub get secret "$CLUSTER-kubeconfig" -n openshift-kueue-operator -o name`). Delete the local `$MK_KCFG` unless the user explicitly requested retention in a secure location.

## 7. Configure the MultiKueue manager on the hub

After every worker in `60-hub-multikueue.yaml` has its Secret:

```sh
hub apply -f "$OUT/60-hub-multikueue.yaml"
hub get multikueueclusters.kueue.x-k8s.io -o jsonpath='{range .items[*]}{.metadata.name}: {range .status.conditions[*]}{.type}={.status} {.reason} {.message}{end}{"\n"}{end}'
hub get admissionchecks.kueue.x-k8s.io multikueue -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
hub get clusterqueues.kueue.x-k8s.io cluster-queue -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
```

Require each MultiKueueCluster `Active=True` (reason `Active`, message `Connected`), the AdmissionCheck `Active=True`, and the hub ClusterQueue `Active=True`. Only the hub ClusterQueue carries the admission check; worker ClusterQueues must not.

## 8. Smoke test end to end; clean up

Render unique, run-specific names using the namespace, LocalQueue and framework list used at install time:

```sh
SMOKE_DIR="$(dirname "$OUT")/smoke"
# Set NS, LOCAL_QUEUE and FRAMEWORKS to the reviewed install values.
python3 "$SKILL_DIR/scripts/render_smoke.py" --namespace "$NS" \
  --local-queue "$LOCAL_QUEUE" --frameworks "$FRAMEWORKS" --output-dir "$SMOKE_DIR"
```

Review the generated files. Run `hub create -f "$f" -o name` once per file and record the successful file/name pairs. Stop on the first error; never adopt a collision. If a create times out, report and inspect that object separately rather than adding it blindly to the cleanup inventory. Inspect only this run's Workloads and the enabled framework resource types on their assigned workers; do not query disabled APIs.

Expect (within ~2 minutes):

- Each hub Workload `Admitted=True`, `clusterName` = a worker, check state `Ready` ("The workload was admitted on …").
- Job and JobSet run on the worker, then the corresponding generated hub Job shows `Complete=True` and JobSet `Completed=True`. MultiKueue then removes the worker copies, so **absence on the worker after completion is success**, not failure.
- The LWS runs on the worker (leader + worker pods `Running`, worker Workload admitted). On the hub its pods stay `SchedulingGated`; that is expected.

The test is CPU-only and does not exercise GPUs, TAS, or multi-worker placement policy. Delete it on success or failure after collecting bounded diagnostics, and confirm hub and worker objects are gone:

For each file confirmed created by this run, use `hub delete -f "$f" --ignore-not-found --wait --timeout=120s`. Check the recorded hub objects, associated Workloads, and worker copies are gone; report leftovers. Do not delete the namespace or queues as smoke cleanup.

## Report and limitations

Read `references/troubleshooting.md` on failure. Report: hub/worker endpoints, channel/CSV and approval policy per cluster, Kueue CR conditions and frameworks, ManifestWork names, worker SA/RBAC and Secret names (never their contents), MultiKueue/AdmissionCheck/ClusterQueue status, smoke-test results and cleanup.

Report that the hub Secret holds a long-lived worker token and whether the local copy was removed. **Revoke** by deleting `multikueue-sa-token` on the worker (the hub Secret then stops working); **rotate** by recreating that token Secret, rebuilding the kubeconfig, and replacing the hub Secret. Worker kubeconfigs from cluster-bot expire with the cluster; the setup must be redone on a new cluster.

Teardown (only when asked, scoped to what this skill created): hub MultiKueue objects and queues, hub `<cluster>-kubeconfig` Secrets, worker namespace/queues/SA/RBAC, then `kueue-cr` before `kueue-operator` ManifestWorks (delete the Kueue CR before the operator), and the hub Kueue CR before its Subscription/CSV. Never strip finalizers.
