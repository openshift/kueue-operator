---
name: cert-manager-addon
description: Deploy and verify the stolostron cert-manager ACM add-on on a selected managed OpenShift cluster. Use for installing cert-manager via AddOnTemplate, troubleshooting its OLM rollout, or verifying certificate issuance end to end.
compatibility: Requires oc, git, Python 3.9+ with PyYAML, openssl, authenticated hub and spoke kubeconfigs, cluster-admin access, ACM template-based add-ons, and OLM Classic with a reachable Red Hat operator catalog.
---

# Deploy the cert-manager ACM add-on

Install from https://github.com/stolostron/cert-manager-addon using its placement-based, OLM-only workflow. This installs the **OpenShift cert-manager operator on the spoke**, not the ACM hub. There is no add-on agent Deployment to wait for.

Upstream is a Helm chart (`charts/cert-manager-addon/`) packaged for the MCE installer, with no plain `manifests/` directory. Its ClusterManagementAddOn rolls out to **every managed cluster** through the `global` Placement in `open-cluster-management-global-set`. Never apply the chart as-is: the bundled helper renders it locally (no `helm` binary needed) and replaces that Placement with one that selects only the target.

Resolve bundled paths relative to this skill directory (`SKILL_DIR`). This is an agent playbook, not an unattended installer. Loading it changes nothing. Never hard-code a previous session's cluster URL, credentials, operator release, or temporary path.

## Safety and scope

- Start read-only. Identify the requested ManagedCluster, hub API server, spoke API server, and proposed scope to the user before mutations.
- Pin **every** cluster command to its kubeconfig and context. Never run `oc login`, switch the current context, or expose tokens, kubeconfig contents, pull secrets, or private keys. Use an existing kubeconfig supplied by the user or clearly associated with the target; ask if credentials are unavailable. Do not extract import/bootstrap Secrets to obtain access.
- Confirm direct spoke access matches one of the ManagedCluster client URLs. If endpoints differ, stop and resolve the identity rather than assuming the cluster name is a context name.
- Preserve existing add-ons, managed-cluster registration, hub settings, unrelated labels, OperatorGroups, Subscriptions, CSVs, and certificates. Do not uninstall an existing cert-manager as a prerequisite. Stop for a reviewed migration plan if one exists outside this add-on.
- An existing same-named add-on/template/placement may control other clusters. Inspect ownership and all consumers; do not overwrite shared resources or narrow an existing placement without approval. A healthy matching installation can be verified without reapplying it.
- Explain OLM approval policy before deployment. Upstream uses `Automatic`, including future upgrades. Retain it only when acceptable to the user; use `Manual` if requested or policy requires it. Do not silently enable automatic upgrades.
- Do not disable TLS verification, admission, RBAC, or network security to make installation succeed.

## 1. Read upstream and discover targets

Clone into a fresh temporary directory and record the exact revision:

```sh
REPO=$(mktemp -d /tmp/cert-manager-addon.XXXXXX)
git clone --depth 1 https://github.com/stolostron/cert-manager-addon.git "$REPO"
git -C "$REPO" rev-parse HEAD
```

Read upstream `README.md`, `AGENTS.md`, `charts/cert-manager-addon/values.yaml`, and **every file in `charts/cert-manager-addon/templates/`**. Review embedded RBAC, namespaces, operator package/channel/catalog, install approval, the install strategy, and feedback rules. Do not run upstream `make`, e2e, or cleanup scripts, and do not install the chart with Helm or the MCE template-override ConfigMap.

See [chart notes](references/chart.md) for the expected upstream resources and renderer limits. Investigate unexpected upstream changes rather than bypassing validation.

Set explicit connection variables from discovery (placeholders below are not literal values):

```sh
HUB_KUBECONFIG='<existing hub kubeconfig path>'
HUB_CTX='<hub context>'
SPOKE_KUBECONFIG='<existing spoke kubeconfig path>'
SPOKE_CTX='<spoke context>'
CLUSTER='<requested ManagedCluster name>'
# Define these helpers in every new shell invocation, or use full flags there.
hub() { oc --kubeconfig="$HUB_KUBECONFIG" --context="$HUB_CTX" --request-timeout=30s "$@"; }
spoke() { oc --kubeconfig="$SPOKE_KUBECONFIG" --context="$SPOKE_CTX" --request-timeout=30s "$@"; }
hub whoami --show-server
spoke whoami --show-server
hub auth can-i '*' '*' --all-namespaces
spoke auth can-i '*' '*' --all-namespaces
hub get managedcluster "$CLUSTER" -o yaml
```

Require accepted, joined, available, untainted target status; check the `name` label equals `$CLUSTER`. The prepared Placement uses this label for exact scoping. If missing or wrong, investigate before changing it.

Read-only preflight:

- Hub: ACM/MCE healthy; required CRDs `addontemplates`, `clustermanagementaddons`, `managedclusteraddons`, `placements`, `placementdecisions` exist in their respective ACM API groups. Add-on manager Deployment is ready (discover its namespace, commonly `open-cluster-management-hub`).
- Check existing `cert-manager-addon`, `cert-manager-addon-template`, `cert-manager-addon-config`, and `cert-manager-addon-placement` resources, ManagedClusterAddOns across namespaces, and clusters labeled `cert-manager=enabled`. Inspect any matches before adoption. An existing `cert-manager-addon` that still uses the `global` Placement (for example from MCE) is fleet-wide: do not narrow or replace it without approval.
- The Placement namespace (default `open-cluster-management-global-set`) must have a ManagedClusterSetBinding whose bound set includes the target. It normally has the `global` binding. Do not create a broad new binding automatically. If you choose another namespace with `--placement-namespace`, check its bindings the same way.
- Spoke: inspect cluster version, node readiness/capacity and `clusteroperators.config.openshift.io`; require healthy operators before installation. List fully qualified `subscriptions.operators.coreos.com`, `clusterserviceversions.operators.coreos.com`, cert-manager Deployments, and cert-manager CRDs across namespaces. Absence must not hide authorization or connectivity failures.
- Inspect OperatorGroups and other operators/workloads in the install namespace (chart default: `cert-manager-operator`). It should not exist or should contain only a previous cert-manager installation. Conflicting OperatorGroups or unrelated OLM installations need review. Never create a second OperatorGroup in a namespace.
- Check the spoke's package, not the hub's:

```sh
spoke get packagemanifests.packages.operators.coreos.com openshift-cert-manager-operator \
  -n openshift-marketplace -o yaml
spoke get catalogsources.operators.coreos.com -n openshift-marketplace
```

Require the selected channel (upstream: `stable-v1`) and source (upstream: `redhat-operators`) to exist and be healthy. Record the channel's current CSV and inspect install modes/Kubernetes requirements. Do not assume a release from a previous run or claim supported compatibility solely because a channel exists. Raise uncertain compatibility before proceeding.

## 2. Prepare, review, and server-validate a scoped copy

Check `hub explain addontemplate.spec.agentSpec --recursive`: `manifestConfigs` belongs alongside `workload`. The offline helper validates feedback and embedded resources, sets approval, and replaces `global` with a Placement requiring both `cert-manager=enabled` and `name=$CLUSTER`. It refuses existing output directories and is not a migration tool.

```sh
# Set to the disclosed/authorized policy, not an unreviewed default.
APPROVAL='<Automatic or Manual>'
PREPARED="$REPO/prepared"  # must not already exist
python3 "$SKILL_DIR/scripts/prepare_manifests.py" \
  --chart "$REPO/charts/cert-manager-addon" --output "$PREPARED" \
  --cluster "$CLUSTER" --approval "$APPROVAL"
# Optional: --channel <reviewed channel>, --placement-namespace <bound namespace>
```

Read the prepared files and compare them with the chart templates; disclose local changes. Keep the upstream channel/catalog unless a separately reviewed adjustment is necessary. If helper validation or live schema validation fails, inspect the change rather than dropping fields or using `--validate=false`.

For a new installation, server-side dry-run **all four files in order** before mutations:

```sh
for f in 01-placement.yaml 02-addondeploymentconfig.yaml 03-addontemplate.yaml 04-clustermanagementaddon.yaml; do
  hub apply --dry-run=server -f "$PREPARED/$f" || exit 1
done
```

Proceed only if every file succeeded. Recheck existing resources just before applying. Do not modify an existing shared installation using the new-install commands.

## 3. Apply and monitor (new installation)

Stage the Placement, configuration and template, leaving the ClusterManagementAddOn unapplied. Label only the authorized target; skip an already-enabled label and review conflicting values.

```sh
for f in 01-placement.yaml 02-addondeploymentconfig.yaml 03-addontemplate.yaml; do
  hub apply -f "$PREPARED/$f" || exit 1
done
hub label managedcluster "$CLUSTER" cert-manager=enabled || exit 1
PLACEMENT_NS='<placement namespace; default open-cluster-management-global-set>'
hub get placementdecision -n "$PLACEMENT_NS" \
  -l cluster.open-cluster-management.io/placement=cert-manager-addon-placement \
  -o jsonpath='{range .items[*].status.decisions[*]}{.clusterName}{"\n"}{end}'
```

Before activating, poll all PlacementDecision objects for up to 10 minutes and require their combined decisions to contain exactly `$CLUSTER`. Stop on unexpected targets or timeout. Then `hub apply -f "$PREPARED/04-clustermanagementaddon.yaml"` and recheck decisions after rollout.

Do not create a ManagedClusterAddOn by hand: the add-on manager creates it from the Placement. Discover the generated ManifestWork (commonly `addon-cert-manager-addon-deploy-0`) and the actual install namespace from its rendered manifests (chart default `cert-manager-operator`). Use those discovered values below as `$WORK` and `$INSTALL_NS`; do not assume the `spec.installNamespace` field is populated.

```sh
hub get managedclusteraddons.addon.open-cluster-management.io -n "$CLUSTER"
hub get manifestworks.work.open-cluster-management.io -n "$CLUSTER"
hub get managedclusteraddon cert-manager-addon -n "$CLUSTER" -o yaml
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
```

Bound creation polling and each installation stage (normally 10 minutes). Wait for objects to exist before `oc wait`. Require ManagedClusterAddOn `Available=True` and ManifestWork `Applied=True`, `Available=True`. This means only that manifests applied: **it is not proof that OLM finished**.

### Manual approval, if chosen

Inspect the spoke Subscription's exact referenced InstallPlan, its owner/subscription association, conditions, and `spec.clusterServiceVersionNames`. Require an initial plan containing only the reviewed cert-manager CSV. Unexpected dependencies, upgrade plans, or failed resolution need separate review. Approve only that plan with `spoke patch installplan <exact-name> -n "$INSTALL_NS" --type=merge -p '{"spec":{"approved":true}}'`. Never approve all pending plans.

## 4. Verify OLM and all components on the spoke

```sh
spoke get subscriptions.operators.coreos.com openshift-cert-manager-operator \
  -n "$INSTALL_NS" -o yaml
spoke get clusterserviceversions.operators.coreos.com -n "$INSTALL_NS"
hub get manifestwork "$WORK" -n "$CLUSTER" -o json
spoke get certmanagers.operator.openshift.io -o yaml
spoke get deployments,pods -n cert-manager
```

Require:

1. Subscription `status.state=AtLatestKnown` and nonempty `installedCSV` matching the reviewed release.
2. That exact CSV reaches `Succeeded` (wait up to 10 minutes after it exists).
3. The operator Deployment from the CSV's `spec.install.spec.deployments` is ready in `$INSTALL_NS`.
4. `cert-manager`, `cert-manager-cainjector`, `cert-manager-webhook` Deployments in `cert-manager` finish rollout, with all pods Ready. Use `spoke rollout status deployment/<name> -n cert-manager --timeout=300s` for each.
5. CertManager conditions report components available, not degraded, and no longer progressing.
6. ManifestWork Subscription feedback surfaces `installedCSV` and `state`. Feedback may lag: distinguish delayed hub feedback from verified spoke health. A missing feedback rule is not grounds to declare end-to-end verification complete.

Do not rely solely on a CSV label selector: operator-generated labels can differ or truncate a long namespace. Query the CSV by the Subscription's `installedCSV` instead.

On failure, read `references/troubleshooting.md`, gather diagnostics, and report partial state. Do not uninstall automatically or retry indefinitely.

## 5. Functional certificate issuance test and cleanup

Use only a **new, unique namespace created by this run**. The self-signed test uses no external issuer credentials, does not configure public trust, and does not prove ACME/DNS integration or long-term renewal.

```sh
SMOKE=$(spoke create -f - -o jsonpath='{.metadata.name}' <<'YAML'
apiVersion: v1
kind: Namespace
metadata:
  generateName: cert-manager-addon-smoke-
  labels:
    app.kubernetes.io/part-of: cert-manager-addon-smoke-test
YAML
)
# Stop if creation failed or SMOKE is empty. Record the returned name for cleanup.
spoke apply -n "$SMOKE" -f "$SKILL_DIR/assets/smoke-test.yaml"
spoke wait --for=condition=Ready issuer/selfsigned -n "$SMOKE" --timeout=60s
spoke wait --for=condition=Ready certificate/smoke-test -n "$SMOKE" --timeout=120s
spoke get certificates,certificaterequests -n "$SMOKE"
spoke get secret smoke-test-tls -n "$SMOKE" -o jsonpath='{.type}{"\n"}'
spoke get secret smoke-test-tls -n "$SMOKE" -o jsonpath='{.data.tls\.crt}' \
  | base64 -d | openssl x509 -noout -dates -ext subjectAltName
```

Require Issuer and Certificate `Ready=True`, CertificateRequest approved and ready, Secret type `kubernetes.io/tls`, correct SAN `smoke-test.example.invalid`, and a valid approximately one-hour certificate. Never print the Secret as YAML/JSON or retrieve `tls.key`.

Whether the test passes or fails, collect nonsensitive diagnostics first, then delete **only the namespace just created by this run** using the pinned spoke connection. Never substitute a pre-existing namespace or delete the cert-manager/add-on namespace:

```sh
spoke delete namespace "$SMOKE" --wait=true --timeout=90s
spoke get namespace "$SMOKE" --ignore-not-found
```

If cleanup times out, report the leftover namespace; do not strip finalizers. Recheck spoke cluster operators, target ManagedCluster availability, add-on conditions, OLM state, and Placement scope after testing.

## 6. Final report

State target and upstream revision, applied resources/local corrections, chosen OLM approval policy, operator version, add-on/ManifestWork health, CSV and pod readiness, certificate test result and cleanup, and any unresolved warnings. Explicitly distinguish successful self-signed issuance from untested external CA/ACME or renewal. Include the local prepared-manifest path for reproducing or upstreaming corrections.
