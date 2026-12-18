# Upstream chart and rendering

Observed at `7a6dd48ee40f2d94dc1b2538383e85645da744aa`:

- `cert-manager-addon-config` (AddOnDeploymentConfig) defaults to hub namespace `open-cluster-management` and agent install namespace `cert-manager-operator`. Variables: `OPERATOR_GROUP_NAME`, `SUBSCRIPTION_NAME`, `CHANNEL` (`stable-v1`), `CATALOG_SOURCE`, `CATALOG_SOURCE_NAMESPACE`, and `UPGRADE_APPROVAL` (`Automatic`).
- `cert-manager-addon-template` (AddOnTemplate) contains the operator Namespace, an AllNamespaces OperatorGroup, a Subscription, and a work-agent ClusterRole allowing creation of OperatorGroups and management of the named group. Subscription feedback matches `*`.
- `cert-manager-addon` (ClusterManagementAddOn) uses the fleet-wide `global` Placement before local preparation.

The helper substitutes `global.namespace` from `--hub-namespace`, resolves MCE overrides to their defaults, and preserves escaped OCM variables such as `{{CHANNEL}}`. It relocates `manifestConfigs` to `spec.agentSpec` if needed; revision `6c1e3f7944726340c3f09e304c7e93b0eb133908` put it under `workload`. New templates, Helm control flow, and unexpected variables require review rather than a validation bypass.
