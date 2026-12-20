# Troubleshooting cert-manager add-on rollout

Use the pinned `hub` and `spoke` helpers from `SKILL.md` in each shell invocation. All commands here are read-only. Replace placeholders with discovered names. Bound log/event output; do not dump Secrets, kubeconfigs, private keys, or full Pod environments.

## Strict decoding: unknown workload.manifestConfigs

Inspect `hub explain addontemplate.spec.agentSpec --recursive`. In the observed API, `manifestConfigs` belongs to `spec.agentSpec`, as a sibling of `workload`, not a child. The local preparation helper relocates this field if needed. If both locations exist, it fails intentionally: reconcile the rules manually. Never suppress validation or discard feedback fields just to get a successful apply.

## Placement selects nothing or the wrong cluster

```sh
hub get placement cert-manager-addon-placement -n "$PLACEMENT_NS" -o yaml
hub get placementdecisions -n "$PLACEMENT_NS" \
  -l cluster.open-cluster-management.io/placement=cert-manager-addon-placement -o yaml
hub get managedcluster "$CLUSTER" --show-labels
hub get managedclustersetbindings -n "$PLACEMENT_NS" -o yaml
hub get clustermanagementaddon cert-manager-addon -o jsonpath='{.spec.installStrategy}'
hub get managedclustersets -o yaml
```

Check both `cert-manager=enabled` and `name=<target>`, binding/set membership, and target taints/availability. Confirm the install strategy names `cert-manager-addon-placement`, not the upstream fleet-wide `global` Placement. Placement predicates are ORed, so every predicate must carry the exact-target constraint. Do not add tolerations to roll out onto an unhealthy cluster. Do not broaden a binding or shared placement as a workaround.

## Add-on not created, unavailable, or degraded

```sh
hub get clustermanagementaddon cert-manager-addon -o yaml
hub get addontemplate cert-manager-addon-template -o yaml
hub get managedclusteraddon cert-manager-addon -n "$CLUSTER" -o yaml
hub get manifestworks -n "$CLUSTER"
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
```

Check the lifecycle annotation, Placements install strategy, placement reference, and `supportedConfigs.defaultConfig` template reference. Read each ManifestWork resource's conditions. Discover the add-on manager Deployment and namespace; collect its recent logs, for example:

```sh
hub logs -n '<discovered-namespace>' deployment/cluster-manager-addon-manager-controller \
  --all-containers=true --tail=150 --since=10m
```

RBAC denials require reviewing the exact denied action and work-agent aggregation; do not grant blanket cluster-admin. Namespace and OperatorGroup ownership must remain intact for other add-ons.

## Available=True, but operator is not installed

This is expected temporarily: the OLM-only ManifestWork health check does not establish OLM readiness.

```sh
spoke get subscriptions.operators.coreos.com openshift-cert-manager-operator -n "$INSTALL_NS" -o yaml
spoke get installplans,clusterserviceversions,operatorgroups -n "$INSTALL_NS" -o yaml
spoke get events -n "$INSTALL_NS" --sort-by=.lastTimestamp
spoke get catalogsources -n openshift-marketplace
```

Check the exact Subscription package/channel/catalog; source health; catalog resolution conditions; OperatorGroup install mode; and approval policy. With Manual approval, review only the referenced initial plan. With Automatic approval, pending resolution is not fixed by patching unrelated plans. A second OperatorGroup or existing cert-manager elsewhere requires a migration decision, not deletion.

## CSV succeeded, but cert-manager pods are missing/unready

```sh
spoke get certmanagers.operator.openshift.io -o yaml
spoke get deployments,pods -n cert-manager
spoke get events -n cert-manager --sort-by=.lastTimestamp
spoke describe deployment cert-manager -n cert-manager
spoke logs -n "$INSTALL_NS" deployment/'<operator-deployment-from-CSV>' \
  --all-containers=true --tail=150 --since=10m
```

Allow a bounded startup window: the operator creates components asynchronously. Diagnose image pulls, scheduling capacity, SCC/admission failures, probes, and operator conditions. Do not create a second unmanaged installation or remove security controls. Inspect namespace rewriting in rendered ManifestWork; do not assume operator Deployment and operand Deployments share a namespace.

## Certificate smoke test fails

```sh
spoke describe issuer selfsigned -n "$SMOKE"
spoke describe certificate smoke-test -n "$SMOKE"
spoke get certificaterequests -n "$SMOKE" -o yaml
spoke get events -n "$SMOKE" --sort-by=.lastTimestamp
spoke logs -n cert-manager deployment/cert-manager --tail=150 --since=10m
spoke logs -n cert-manager deployment/cert-manager-webhook --tail=100 --since=10m
```

Check controller readiness, webhook Service endpoints and CA injection, issuance/approval conditions, and API errors. Do not disable webhooks or auto-approve requests globally to pass a test. Capture diagnostics, then clean up only this run's recorded temporary namespace. Report failure honestly even when the add-on and CSV are healthy.

## Helper rejects the chart

`unexpected chart templates`, `unrendered Helm expression`, or `unexpected AddOnDeploymentConfig variables` means upstream changed shape since the helper was reviewed. Read the upstream diff, then update the helper and its tests deliberately; do not hand-edit rendered output to get past validation.

## Incomplete cleanup / rollback

Do not automatically delete the ClusterManagementAddOn, ManagedClusterAddOn, ManifestWork, or shared namespace. Their ownership and cascading deletion can affect other clusters or agents. OLM removal does not guarantee operand/CRD/certificate cleanup. A rollback requires a separately reviewed inventory and user authorization; never strip finalizers as routine cleanup.
