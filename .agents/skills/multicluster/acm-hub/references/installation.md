# Installation reference

## OLM manifests

Use only for a new installation after ownership checks. Substitute the reviewed values from discovery, not literal placeholders. Server-side dry-run the Namespace first; create it if needed before validating the namespaced documents. Apply only after validation succeeds.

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

## Console navigation

Newer releases use the **Fleet management** perspective, selected from the **Administrator** dropdown; older releases may use **All Clusters**. Confirm the label and route (such as `/multicloud/home/overview`) in the live plugin manifest before giving instructions. See [console diagnostics](troubleshooting.md) for plugin and backend checks.
