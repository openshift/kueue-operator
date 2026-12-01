# MultiKueue secret setup: troubleshooting

## Worker `kueue-cr` ManifestWork: `Applied=False`, forbidden

```
kueues.kueue.openshift.io "cluster" is forbidden: User
"system:serviceaccount:open-cluster-management-agent:klusterlet-work-sa"
cannot get resource "kueues" in API group "kueue.openshift.io"
```

The work agent only has the permissions aggregated into it. The rendered
`kueue-operator` ManifestWork ships ClusterRole
`open-cluster-management:kueue-operator:work` labeled
`open-cluster-management.io/aggregate-to-work: "true"`. If the ManifestWork was
created without it, reapply `30-<cluster>-operator-work.yaml`; the agent retries
`kueue-cr` on its own within about a minute. Do not grant the work agent
cluster-admin.

## `oc get workloads` returns nothing on a worker

Newer OpenShift releases also serve `workloads.scheduling.k8s.io`, and the bare
name can resolve to it. Always use `workloads.kueue.x-k8s.io` (short name
`kwl`). Likewise use `subscriptions.operators.coreos.com` on ACM clusters. A
worker ClusterQueue showing `admittedWorkloads > 0` while `oc get workloads`
is empty is this collision.

## MultiKueueCluster not `Active`

Inspect `status.conditions[?(@.type=="Active")]` reason and message:

- **Secret not found / missing key**: the Secret must be in the Kueue namespace
  (`openshift-kueue-operator`, not `kueue-system`) and its data key must be
  `kubeconfig`. The name must equal `spec.clusterSource.kubeConfig.location`.
- **x509 / TLS errors**: the CA came from a different kubeconfig than the
  worker's API endpoint. Rebuild from a kubeconfig that reaches the same server
  without `insecure-skip-tls-verify`.
- **Unauthorized**: the token Secret was deleted or recreated, or the cluster
  was replaced. Rebuild the kubeconfig and replace the hub Secret.
- **Forbidden on a resource**: extend `multikueue-worker` only with the
  specific group/resource named in the error.
- **Network**: the hub pods must reach the worker API URL. Check from a hub pod
  if egress is restricted.

## Workload stuck `Pending` on the hub with check state `Pending`/`Retry`

- The worker has no LocalQueue with the **same name in the same namespace**, or
  that namespace does not exist on the worker.
- The worker's ClusterQueue lacks quota for the request (check its
  `pendingWorkloads` and Workload events on the worker).
- The worker's Kueue CR does not enable the framework (check its
  `kueue-manager-config`), or the framework's operator/CRD is missing there.

## Workload never created on the hub

- The namespace lacks `kueue.openshift.io/managed=true`; the OpenShift operator
  scopes Kueue webhooks to labeled namespaces.
- The object lacks the `kueue.x-k8s.io/queue-name` label.
- The framework is missing from the hub Kueue CR `integrations.frameworks`.

## Kueue CR `Degraded=True` with a missing dependency

The operator checks for the JobSet / LeaderWorkerSet operator CR (`cluster`) for
each enabled framework, and for cert-manager. Install the operator (or use the
`jobset-addon` / `lws-addon` skills for workers) or remove the framework.
`DisaggregatedSet` additionally needs an LWS release that serves its API.

## Job and JobSet missing on the worker after a successful run

Expected. After the remote job finishes, MultiKueue copies the final status to
the hub object and deletes the worker copy and its Workload. Check completion
on the hub.

## LWS pods `SchedulingGated` on the hub

Expected. For pod-backed integrations the hub keeps gated placeholder pods while
the real pods run on the worker.

## Rotating or revoking the worker credential

Delete `multikueue-sa-token` on the worker to revoke. To rotate, recreate it from
`50-<cluster>-worker.yaml`, rebuild the kubeconfig with `build_kubeconfig.py` to
a new path, and replace the hub Secret
(`oc create secret generic … --dry-run=client -o yaml | oc replace -f -`).
Kueue reloads the Secret and the MultiKueueCluster should return to `Active`.
