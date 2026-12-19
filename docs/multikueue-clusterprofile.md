# MultiKueue with ClusterProfile

Configure ClusterProfile access on the MultiKueue manager cluster. Worker clusters
run Kueue but do not need the credential plugin.

The cluster manager must create `ClusterProfile` objects in the Kueue operator
namespace (`openshift-kueue-operator` by default). The
`clusterprofiles.multicluster.x-k8s.io` CRD must serve `v1alpha2`, and each worker
ClusterProfile must have an `open-cluster-management` entry in
`status.accessProviders`. With the OCM Kueue add-on, OCM must also sync the
`multikueue` ManagedServiceAccount credentials into this namespace.

On the manager cluster, configure the `Kueue` resource:

```yaml
apiVersion: kueue.openshift.io/v1
kind: Kueue
metadata:
  name: cluster
spec:
  managementState: Managed
  config:
    integrations:
      frameworks:
      - BatchJob
    multiKueue:
      clusterProfile:
        accessProviders:
        - name: open-cluster-management
          execConfig:
            apiVersion: client.authentication.k8s.io/v1
            command: /plugins/cp-creds
            args:
            - --managed-serviceaccount=multikueue
            provideClusterInfo: true
            interactiveMode: Never
```

When `/plugins/cp-creds` is configured, the operator mounts the image in its
`RELATED_IMAGE_CP_CREDS` environment variable as a read-only image volume at
`/plugins` in the Kueue manager pod. This requires image volume support; on
OpenShift, use 4.22 or later so the pod is allowed by the default Security
Context Constraints. The image is pinned in the operator deployment and bundle;
mirror it and update the related image when using a disconnected registry.
The operator also allows manager egress to TCP port 9092 in the
`open-cluster-management-addon` namespace for the OCM cluster proxy. Other
access providers can be configured, but their executable must already be
available in the Kueue manager image.

The operator does not install the ClusterProfile CRD, OCM add-ons, or the
MultiKueue queues and admission checks. After configuring those components,
check `oc -n openshift-kueue-operator get clusterprofiles` and
`oc get multikueueclusters` on the manager cluster.
