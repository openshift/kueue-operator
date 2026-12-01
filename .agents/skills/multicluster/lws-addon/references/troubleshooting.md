# LWS add-on diagnostics

Use the explicit `hub` and `spoke` helpers from SKILL.md in each shell. Commands below are read-only; substitute discovered names. Bound event/log output. Never dump Secrets, kubeconfigs, private keys or Pod environments.

## No add-on or wrong Placement decisions

```sh
hub get placement lws-addon-placement -n open-cluster-management -o yaml
hub get placementdecisions -n open-cluster-management -l cluster.open-cluster-management.io/placement=lws-addon-placement -o yaml
hub get managedcluster "$CLUSTER" --show-labels
hub get managedclustersets -o yaml
hub get managedclustersetbindings -n open-cluster-management -o yaml
hub get clustermanagementaddon lws-addon -o yaml
```

Check opt-in `addon.open-cluster-management.io/lws=enabled`, target `name` label, all ORed predicates' exact-target constraints, bindings, membership, taints and lifecycle/template/config references. Review existing shared consumers before any change. An unexpected target is a scope failure, not grounds to broaden the Placement.

## Add-on Available but operator not ready

```sh
hub get managedclusteraddon lws-addon -n "$CLUSTER" -o yaml
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
spoke get subscriptions.operators.coreos.com leader-worker-set -n openshift-lws-operator -o yaml
spoke get installplans.operators.coreos.com,clusterserviceversions.operators.coreos.com,operatorgroups.operators.coreos.com -n openshift-lws-operator
spoke get events -n openshift-lws-operator --sort-by=.lastTimestamp
spoke get catalogsources.operators.coreos.com -n openshift-marketplace
```

This is normal during bounded startup. Verify package/channel/source health, approval and CSV install modes. Do not approve unrelated InstallPlans. The operator CR may initially fail with no matching API until OLM installs its CRD; the work agent retries. Query the exact installed CSV from Subscription status. Use fully qualified Subscription names to avoid ACM API collisions.

## Missing hub Subscription feedback

```sh
hub explain addontemplate.spec.agentSpec --recursive
hub get addontemplate lws-addon -o yaml
```

The merged upstream template places `manifestConfigs` correctly. Older PR 141 heads (e.g. `73a90f69da35d58a37fb3c7f628f4a03d6d61c87`) nested it under `workload`; the API can silently drop it. The preparation helper moves it alongside `workload`. If both locations exist, review manually. Reapply only reviewed, authorized changes and verify generated ManifestWork feedback; do not edit generated works or disable validation.

## CSV succeeded, but no healthy LWS controller

```sh
spoke get leaderworkersetoperator cluster -o yaml
spoke get deployments,pods -n openshift-lws-operator
spoke logs -n openshift-lws-operator deployment/openshift-lws-operator --all-containers=true --tail=150 --since=10m
spoke logs -n openshift-lws-operator deployment/lws-controller-manager --all-containers=true --tail=150 --since=10m
spoke get deployments -n cert-manager
spoke get certificates.cert-manager.io -n openshift-lws-operator
```

Check `managementState: Managed`, cert-manager Issuer API, issued webhook certificates, SCC/admission, image pulls, capacity, probes and operator conditions. Operator CR Available is not proof that all controller pods are Ready. Discover actual Deployment names from CSV. Do not bypass security controls or install a parallel unmanaged controller.

## Switching channels (for example `stable-v1.0` to `stable-v1.1`)

Change only the channel variable in `lws-addon-config` on the hub; the work agent updates the spoke Subscription. Observed with 1.0.1 to 1.1.x: OLM keeps reporting `AtLatestKnown` and creates no InstallPlan, because `stable-v1.1` has no upgrade edge from 1.0.1 (`catalog-operator` logs show `no subscriptions were updated`).

Moving across requires a reinstall. Do it only with authorization, after confirming no LeaderWorkerSets exist (or that their owners accept a controller outage):

```sh
spoke get leaderworkersets.leaderworkerset.x-k8s.io -A
spoke delete subscriptions.operators.coreos.com leader-worker-set -n openshift-lws-operator
spoke delete csv '<installed 1.0 CSV>' -n openshift-lws-operator
```

The work agent recreates the Subscription on the new channel; review and approve only its initial InstallPlan. CRDs and the `cluster` operator CR stay.

The 1.1 operator then fails to update the old controller: events show `DeploymentUpdateFailed ... lws-controller-manager ... spec.selector: field is immutable` (1.1 changed the selector labels), and the controller keeps the 1.0 image. Delete only that Deployment so the operator recreates it:

```sh
spoke delete deployment lws-controller-manager -n openshift-lws-operator
spoke rollout status deployment/lws-controller-manager -n openshift-lws-operator --timeout=300s
```

Confirm its image matches the CSV's `lws` related image. A new operator pod may also wait up to the old leader lease duration (about 137s) before reconciling.

## Smoke ManifestWork forbidden or LWS never ready

```sh
hub get manifestwork "$TEST_WORK" -n "$CLUSTER" -o yaml
spoke get clusterrole open-cluster-management:lws-addon:agent -o yaml
spoke describe leaderworkerset smoke-lws -n "$SMOKE"
spoke get statefulsets,pods,events -n "$SMOKE"
```

The work agent needs explicit LeaderWorkerSet RBAC: these operator CRDs may not aggregate into built-in admin/edit. Review the denied action and the add-on's aggregate-to-work ClusterRole; never grant blanket cluster-admin. Otherwise check webhook endpoints/certificates, events, image pulls, SCC and pod scheduling. A pod rejected with `unable to validate against any security context constraint` usually means a fixed `runAsUser`; the bundled asset has none. Busybox pull failure is not proof the controller is broken; report the failing stage.

DisaggregatedSet CRDs are **not installed by every Red Hat LWS version**. Their absence is not an LWS failure. Never overlay upstream CRDs solely to satisfy an upstream README example.

## Cleanup/rollback

Collect diagnostics, then clean up only this run's recorded test ManifestWork and newly created namespace. Report timeouts and leftovers; never strip finalizers. Removing an add-on label/ManagedClusterAddOn can delete its ManifestWork, operator CR and namespace. OLM uninstall may leave CSVs/CRDs; deleting CRDs deletes users' workloads. Uninstall/rollback requires separate authorization and an ownership/dependency inventory, not an automatic retry strategy.
