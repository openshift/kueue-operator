# JobSet add-on diagnostics

Use the pinned `hub` and `spoke` helpers from SKILL.md in every shell. These are read-only diagnostics. Substitute discovered names and bound event/log output; never dump Secrets, kubeconfigs, private keys or Pod environments.

## Placement/add-on missing or scope wrong

```sh
hub get placement jobset-addon-placement -n open-cluster-management -o yaml
hub get placementdecisions -n open-cluster-management -l cluster.open-cluster-management.io/placement=jobset-addon-placement -o yaml
hub get managedcluster "$CLUSTER" --show-labels
hub get managedclustersets -o yaml
hub get managedclustersetbindings -n open-cluster-management -o yaml
hub get clustermanagementaddon jobset-addon -o yaml
```

Check opt-in `addon.open-cluster-management.io/jobset=enabled`, target `name`, binding/membership, taints, lifecycle annotation and template/config references. All ORed Placement predicates must carry the exact target constraint. Unexpected selection is a scope failure. Never broaden a Placement/binding or overwrite a shared installation without approval.

## Add-on Available, but OLM still pending

```sh
hub get managedclusteraddon jobset-addon -n "$CLUSTER" -o yaml
hub get manifestwork "$WORK" -n "$CLUSTER" -o yaml
spoke get subscriptions.operators.coreos.com job-set -n openshift-jobset-operator -o yaml
spoke get installplans.operators.coreos.com,clusterserviceversions.operators.coreos.com,operatorgroups.operators.coreos.com -n openshift-jobset-operator
spoke get events -n openshift-jobset-operator --sort-by=.lastTimestamp
spoke get catalogsources.operators.coreos.com -n openshift-marketplace
```

Available only confirms applied manifests. Check package **job-set**, channel/source, catalog resolution, approval, install modes and the exact CSV from Subscription `installedCSV` (observed `jobset-operator.v1.0.1`, not a permanent pin). Use fully qualified OLM Subscription resources; ACM serves another API with that plural. Never approve unrelated plans or create another OperatorGroup. The JobSetOperator CR API appears asynchronously; initial no-match errors can resolve through work-agent retries.

Missing feedback: inspect `hub explain addontemplate.spec.agentSpec --recursive` and the template. `manifestConfigs` belongs alongside `workload`, not within it. The merged upstream template already does this correctly. The helper handles either location but intentionally rejects ambiguous dual definitions.

## CSV succeeded, but controller missing/unready

```sh
spoke get jobsetoperator cluster -o yaml
spoke get deployments,pods -n openshift-jobset-operator
spoke logs -n openshift-jobset-operator deployment/jobset-operator --all-containers=true --tail=150 --since=10m
spoke logs -n openshift-jobset-operator deployment/jobset-controller-manager --all-containers=true --tail=150 --since=10m
spoke get deployments -n cert-manager
spoke get certificates.cert-manager.io -n openshift-jobset-operator
```

Use discovered Deployment names if upstream changes. Check `managementState: Managed`, cert-manager Issuer API, webhook/metrics certificates, SCC/admission, probes, capacity and image pulls. Operator Available can precede pod readiness. Do not install another JobSet controller, overlay upstream CRDs or bypass security controls.

## Test ManifestWork forbidden or JobSet incomplete

```sh
hub get manifestwork "$TEST_WORK" -n "$CLUSTER" -o yaml
spoke get clusterrole open-cluster-management:jobset-addon:agent -o yaml
spoke describe jobset smoke-jobset -n "$SMOKE"
spoke get jobs,pods,events -n "$SMOKE"
```

The add-on explicitly grants work-agent access to `jobset.x-k8s.io`; operator editor/viewer roles may not aggregate to admin. Review exact denials and aggregate-to-work RBAC; never grant blanket cluster-admin. Check webhook endpoints/certificates, child Job failures, image pulls, scheduling and SCC. An image pull failure is not by itself a controller failure. The productized JobSet may lack fields/gates documented for newer upstream Helm releases; inspect the served CRD rather than upgrading CRDs independently.

## Cleanup/rollback

On success or failure, gather diagnostics and remove only this run's recorded test ManifestWork and new namespace. Report timeouts/leftovers; never strip finalizers. Add-on removal can cascade to the operator CR/namespace, and deleting CRDs deletes user JobSets. OLM deletion can leave CSVs/CRDs. Rollback/uninstall needs a separately authorized ownership/dependency inventory, not an automatic retry.
