---
name: acm-hub
description: Install and verify Red Hat Advanced Cluster Management (ACM) as a hub on a connected OpenShift cluster. Use when asked to make a cluster an ACM hub, install ACM, or troubleshoot initial ACM hub and console access. Detect existing managed-cluster registration and preserve it by disabling hub self-import.
compatibility: Requires oc on PATH, Python 3.9+, an authenticated OpenShift context, cluster-admin permissions, OLM Classic, and an accessible ACM operator catalog.
---

# Install an ACM hub

Make the connected OpenShift cluster an ACM hub. This is **not** the workflow for importing a managed cluster into another hub.

Resolve all bundled paths relative to this skill directory. Read `references/troubleshooting.md` if installation or console access fails.

## Safety and scope

- Begin with read-only discovery. Do not switch kubeconfig contexts, log into another cluster, or expose tokens, pull secrets, or kubeconfigs.
- Identify the API server and cluster name to the user before changes. If their intent is ambiguous, clarify hub installation versus managed-cluster import.
- If the cluster already has a Klusterlet, explain its existing managed-cluster registration and confirm installing a hub **while preserving that registration**. Never delete or reimport the Klusterlet, replace its secrets, or detach from the upstream hub in this workflow.
- With an existing registration, set `disableHubSelfManagement: true`. Without one, normal hub self-management can remain enabled. For an existing MultiClusterHub, preserve its self-management setting; investigate rather than changing it automatically.
- Do not upgrade, replace, or uninstall an existing hub, engine, Subscription, or OperatorGroup as a side effect. Resume a matching incomplete installation only after inspection; report a healthy existing hub without changes.
- Use manual InstallPlan approval. Approve only a reviewed initial ACM or engine plan, never every plan in a namespace. Unexpected dependencies or existing installations require review.
- Do not disable TLS verification, network policies, or security controls as an installation workaround.

## 1. Discover the cluster (read-only)

Run:

```sh
python3 <skill-dir>/scripts/discover_hub.py
```

The JSON report includes the pinned context and API server, OpenShift version and operator health, node capacity, default storage, existing ACM/engine resources, Klusterlet registration status, and available ACM channels. It contains no secret data. Missing optional APIs are reported as unavailable; other command failures stop discovery.

Then pin all subsequent `oc` calls to the reported context:

```sh
CTX='<context from discovery>'
SERVER='<API server from discovery>'
oc --context="$CTX" whoami --show-server
oc --context="$CTX" auth can-i '*' '*' --all-namespaces
```

Stop if the API server differs from the approved target, permissions are insufficient, core cluster operators are unhealthy, workers lack capacity, or required catalogs are unhealthy. Check current Red Hat sizing and compatibility requirements for the proposed ACM/OpenShift versions; default-channel availability alone is **not** proof of support. Explain any uncertainty and obtain approval rather than guessing a supported version.

If OLM Classic (`subscriptions.operators.coreos.com` and `packagemanifests.packages.operators.coreos.com`) is unavailable, stop: this playbook does not implement an OLM v1 installation.

Choose an ACM channel, current CSV, source, and source namespace from the report. Prefer the catalog default channel only when appropriate for this OpenShift version and the user's requirements. Never hard-code a version from a previous cluster. Inspect the selected package if needed:

```sh
oc --context="$CTX" get packagemanifests.packages.operators.coreos.com \
  -n openshift-marketplace -o json
```

Inspect any pre-existing engine and its compatibility with ACM before continuing. Use the standard hub namespace `open-cluster-management` unless an existing installation or user request dictates otherwise. Do not assume that the agent namespaces imply a hub is installed.

## 2. Install the ACM operator

Proceed only after the installation and registration-preservation decisions are authorized. Set these values from discovery, not from this example:

```sh
NS='open-cluster-management'
CHANNEL='<selected ACM channel>'
CSV='<selected channel currentCSV>'
SOURCE='<selected catalogSource>'
SOURCE_NS='<selected catalogSourceNamespace>'
```

For a **new** installation only, apply the following via `oc --context="$CTX" apply -f -`. Substitute the selected values. First check for existing OperatorGroups and Subscriptions; do not overwrite them or create a second OperatorGroup in a namespace. The namespace must be dedicated to ACM; review unexpected existing workloads before adopting it.

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: ${NS}
---
apiVersion: operators.coreos.com/v1
kind: OperatorGroup
metadata:
  name: open-cluster-management
  namespace: ${NS}
spec:
  targetNamespaces:
    - ${NS}
---
apiVersion: operators.coreos.com/v1alpha1
kind: Subscription
metadata:
  name: advanced-cluster-management
  namespace: ${NS}
spec:
  channel: ${CHANNEL}
  installPlanApproval: Manual
  name: advanced-cluster-management
  source: ${SOURCE}
  sourceNamespace: ${SOURCE_NS}
  startingCSV: ${CSV}
```

Poll the **fully qualified** Subscription until `.status.installPlanRef.name` exists. ACM introduces another resource called Subscription, so the short name can select the wrong API.

```sh
oc --context="$CTX" get subscriptions.operators.coreos.com advanced-cluster-management \
  -n "$NS" -o yaml
oc --context="$CTX" get installplans.operators.coreos.com '<referenced-plan>' \
  -n "$NS" -o yaml
```

Verify the referenced plan belongs to the selected Subscription resolution, is awaiting approval, and its `.spec.clusterServiceVersionNames` contains only the selected ACM CSV. Stop and investigate unexpected CSVs or failed resolution. Approve that exact plan:

```sh
oc --context="$CTX" patch installplans.operators.coreos.com '<referenced-plan>' \
  -n "$NS" --type=merge -p '{"spec":{"approved":true}}'
```

Poll until the CSV exists **before** using `oc wait`; `oc wait` does not retry a missing object. Then:

```sh
oc --context="$CTX" wait --for=jsonpath='{.status.phase}'=Succeeded \
  "clusterserviceversion/$CSV" -n "$NS" --timeout=300s
oc --context="$CTX" explain multiclusterhub.spec.disableHubSelfManagement
```

## 3. Create the hub

For a new hub, apply this resource with `oc --context="$CTX" apply -f -`. Set the boolean from the registration decision: **true when preserving an existing managed-cluster registration**, otherwise false. Do not literally apply the placeholder.

```yaml
apiVersion: operator.open-cluster-management.io/v1
kind: MultiClusterHub
metadata:
  name: multiclusterhub
  namespace: ${NS}
spec:
  availabilityConfig: High
  disableHubSelfManagement: ${DISABLE_SELF_MANAGEMENT}
```

Use High availability by default; do not silently switch to Basic to hide resource pressure. The hub operator should create its multicluster engine dependency. Do not create a second engine manually.

Poll `subscriptions.operators.coreos.com` across namespaces to find the engine Subscription created by this hub. Inspect its installer labels, package, catalog, channel, conditions, and referenced InstallPlan. Resolve the expected engine CSV from that package/channel in that catalog. Apply the same narrow initial-plan review and approval process as for ACM, accepting only that engine CSV. Do not assume its channel or version equals ACM's.

Wait for the engine CSV to exist and succeed, then wait for the generated MultiClusterEngine and the MultiClusterHub:

```sh
oc --context="$CTX" get multiclusterengines.multicluster.openshift.io
oc --context="$CTX" wait --for=jsonpath='{.status.phase}'=Available \
  multiclusterengine/'<generated-engine-name>' --timeout=600s
oc --context="$CTX" wait --for=jsonpath='{.status.phase}'=Running \
  multiclusterhub/multiclusterhub -n "$NS" --timeout=600s
```

Bound polling (normally 10 minutes per stage). On failure or timeout, gather diagnostics from the troubleshooting reference and report the partial state. Do not claim success, automatically uninstall, approve unrelated upgrades, or keep retrying forever. Initial resource-creation races can resolve without intervention.

## 4. Verify and explain console access

Verify:

- MultiClusterHub is `Running`, with current/desired versions matching and all hub components ready.
- MultiClusterEngine is `Available`; hub and engine deployments are ready; core OpenShift operators remain healthy.
- If an external Klusterlet existed, its UID and spec remain unchanged, its deployment remains ready, and `HubConnectionDegraded=False` still reports a working upstream connection. If it was unhealthy before installation, report that limitation rather than asserting preservation of a healthy connection.
- `disableHubSelfManagement` has the intended value, and the generated engine's `local-cluster` component is disabled when preserving an upstream registration.
- The `acm` and `mce` ConsolePlugins exist, are enabled in `console.operator.openshift.io/cluster`, and have reachable backends. `Running` alone does not verify the browser experience.

Discover the console URL:

```sh
oc --context="$CTX" get route console -n openshift-console \
  -o jsonpath='https://{.spec.host}{"\n"}'
```

Inspect the installed plugin manifest to determine navigation labels and routes (see troubleshooting). Do **not** assume “All Clusters”: newer releases use the **Fleet management** perspective, selected from the **Administrator** dropdown. Older releases can use **All Clusters**. Confirm the manifest before giving a direct route such as `/multicloud/home/overview`.

Tell the user to refresh the browser after plugin installation. If self-management is disabled, explain proactively that an empty hub or “import a cluster” onboarding screen is expected: the hub is already installed, and importing **another** cluster is optional. Do not tell them to import this cluster into itself or bypass the preserved upstream registration.

Finish with a concise summary: target cluster, ACM/engine versions and health, self-management setting, upstream registration health if applicable, manual upgrade policy, verified console link/navigation, and any unresolved warnings.
