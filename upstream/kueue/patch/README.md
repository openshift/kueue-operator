# Patches

## e2e.patch

This patch sets up our e2e tests to skip waiting for operators as the namespace name is different and set up our namespaces. It also skips the configuration change for admission fair sharing as the configuration is managed in the Kueue instance.

## metrics_pss_security_context.patch

This patch adds PSS-restricted `securityContext` fields to the `curl-metrics` pod container in
the upstream e2e `metrics_test.go` files. It modifies:
- `test/e2e/singlecluster/baseline/metrics_test.go`
- `test/e2e/certmanager/metrics_test.go`
- `test/e2e/sequential/baseline/metrics_test.go`

The TechPreviewNoUpgrade feature set enables `OpenShiftPodSecurityAdmission`, which enforces
the `restricted` Pod Security Standard on new namespaces. Without the proper container-level
`securityContext` (`allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`,
`runAsNonRoot: true`, `seccompProfile.type: RuntimeDefault`), the `curl-metrics` pod is
rejected by the admission webhook.

## test_util_e2e.patch

This patch modifies `test/util/behavioral/namespace.go` and `test/util/behavioral/e2e/metrics.go`
to add the `kueue.openshift.io/managed` label to namespaces created in e2e tests and increases the
metrics timeout from `LongTimeout` to `VeryLongTimeout`.
