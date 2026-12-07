# Test Plan for OLMv1 Lifecycle Management

**Plan Status:** Draft
**Feature:** [OCPSTRAT-4111] — OLMv1 Operator Lifecycle Management for Kueue Operator
**Testing Epic:** [OCPKUEUE-1018](https://redhat.atlassian.net/browse/OCPKUEUE-1018)

## Overview

- [References](#references) — JIRA tickets, docs, and related stories
- [Introduction](#introduction) — What OLMv1 changes and what it means for the Kueue operator
- [Test Strategy](#test-strategy) — Upstream vs downstream approach
- [Test Scope](#test-scope) — Upstream and downstream scenarios
- [Out of Scope](#out-of-scope) — What we're not testing and why
- [Target Environments](#target-environments) — OCP versions, architectures, FIPS, disconnected, Hypershift
- [Test Deliverables](#test-deliverables) — PRs and test reports we produce
- [Test Tasks](#test-tasks) — Work breakdown with detailed walkthrough steps
- [Pass/Fail Criteria](#passfail-criteria) — Exit criteria
- [Risks](#risks) — Blockers and unknowns

## References

| Type | Link |
|------|------|
| Testing Epic | [OCPKUEUE-1018](https://redhat.atlassian.net/browse/OCPKUEUE-1018) |
| Feature Strategy | [OCPSTRAT-4111](https://redhat.atlassian.net/browse/OCPSTRAT-4111) — OLMv1 for Kueue Operator |
| Console UI Strategy | [OCPSTRAT-3957](https://redhat.atlassian.net/browse/OCPSTRAT-3957) — OLMv1 Console Support (TechPreview) |
| Automated CI Story | [OCPKUEUE-1042](https://redhat.atlassian.net/browse/OCPKUEUE-1042) — OLMv1 CI automation |
| Manual Test Story | [OCPKUEUE-1043](https://redhat.atlassian.net/browse/OCPKUEUE-1043) — OLMv1 manual testing |
| CI Job PR | [openshift/release#89954](https://github.com/openshift/release/pull/89954) — periodic `test-e2e-upstream-olmv1-5-1` job |
| OLMv1 Docs | [OLMv1 ClusterExtension documentation](https://docs.openshift.com/container-platform/latest/extensions/index.html) |
| Migration CLI | [migrate-operators-v0-to-v1](https://docs.openshift.com/container-platform/latest/extensions/olmv1-migration.html) CLI tool |
| Bugs | None known at time of writing |

## Introduction

Starting with OpenShift 5.0, Operator Lifecycle Manager v1 (OLMv1) becomes the primary mechanism for installing and managing operators, replacing the legacy OLMv0 `Subscription`/`CatalogSource`/`OperatorGroup`/`CSV` model. OLMv1 introduces two new cluster-scoped resources:

- **`ClusterCatalog`**: Defines an operator catalog source using `spec.source.type: Image` and `spec.source.image.ref` pointing to a File-Based Catalog (FBC) image. Replaces the OLMv0 `CatalogSource`.
- **`ClusterExtension`**: Declares which operator to install, its target namespace, version constraints, and upgrade policy. Replaces the OLMv0 `Subscription` + `OperatorGroup` combination.

Key behavioral differences from OLMv0 that require testing:

1. **Namespace handling**: `spec.namespace` on `ClusterExtension` is required, immutable after creation, and the namespace must already exist. Without an explicit `spec.namespace`, OLMv1 defaults to `kueue-operator` instead of `openshift-kueue-operator`.
2. **Service account deprecation**: `spec.serviceAccount` is deprecated on OCP 5.0+; operator-controller now uses cluster-admin privileges directly.
3. **Version resolution**: Without explicit `spec.source.catalog.version`, OLMv1 may resolve to an unexpected version (e.g., 1.3.1 instead of 1.5.1) depending on catalog content and constraint resolution.
4. **Install mode**: Only `AllNamespaces` install mode is supported; `SingleNamespace` mode has been removed in OCP 5.1.
5. **Uninstall behavior**: Deleting the `ClusterExtension` removes the operator deployment and CRDs but leaves the namespace intact.
6. **Upgrade controls**: Version upgrades are controlled via `spec.source.catalog.version` patching with `upgradeConstraintPolicy` (`CatalogProvided` default or `SelfCertified`) and CRD upgrade safety enforcement (`spec.install.preflight.crdUpgradeSafety.enforcement`: `None` or `Strict`).
7. **Migration path**: Existing OLMv0 installations must be migrated either manually (removing OLMv0 resources and creating OLMv1 equivalents) or via the `migrate-operators-v0-to-v1` CLI tool.

The OLMv1 console UI ("Cluster extensions" tab) is available as TechPreview per OCPSTRAT-3957 and requires the `TechPreviewNoUpgrade` feature gate.

## Test Strategy

- **Upstream:** There are no upstream (kubernetes-sigs/kueue) tests for OLMv1 lifecycle management. OLMv1 is an OpenShift-specific operator management framework, so all testing is downstream by nature. The upstream Kueue project has no awareness of OLM or OpenShift operator lifecycle.
- **Downstream:** All OLMv1 lifecycle tests are downstream-specific. The test approach is two-tiered:
  - **Automated CI**: A periodic Prow job (`test-e2e-upstream-olmv1-5-1`) installs the Kueue operator via OLMv1 `ClusterCatalog` + `ClusterExtension` on an OpenShift 5.x nightly cluster with `TechPreviewNoUpgrade` enabled, then runs the upstream Kueue e2e test suite to validate functional correctness of the OLMv1-installed operator. This job is defined in [openshift/release#89954](https://github.com/openshift/release/pull/89954).
  - **Manual testing**: Console UI verification, upgrade path validation, and OLMv0-to-OLMv1 migration testing are performed manually against OpenShift 5.x nightly clusters because the OLMv1 console is TechPreview and migration involves destructive one-time operations that are difficult to automate reliably in CI.

## Test Scope

### Upstream Tests

There are no upstream tests for OLMv1 lifecycle management. OLM is an OpenShift-specific framework. See the [Test Strategy](#test-strategy) section.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| — | _No upstream OLMv1 tests exist_ | _OLM is OpenShift-specific_ |

### Downstream Tests

#### Install / Uninstall

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-001 | Create ClusterCatalog with FBC image reference | ClusterCatalog reaches `Serving` status with `lastUnpacked` timestamp; catalog content is available for resolution |
| OLMV1-002 | Create ClusterExtension with explicit namespace and version | Kueue operator installs into the specified pre-existing namespace with the pinned version; ClusterExtension reaches `Installed` condition |
| OLMV1-003 | Verify operator deployment and CRDs after OLMv1 install | Kueue operator pod is running, `Kueue` CRD is registered, and creating a `Kueue` CR (`metadata.name: cluster`) succeeds |
| OLMV1-004 | Install without explicit `spec.namespace` defaults to `kueue-operator` | The operator is deployed to `kueue-operator` namespace (not `openshift-kueue-operator`), confirming the OLMv1 default behavior |
| OLMV1-005 | Install without explicit `spec.source.catalog.version` resolves to a version | Without version pinning, OLMv1 resolves to a version based on catalog constraints; the resolved version may differ from the latest available |
| OLMV1-006 | Namespace immutability — patch `spec.namespace` is rejected | Attempting to change `spec.namespace` after creation returns an admission error, confirming the field is immutable |
| OLMV1-007 | Namespace must pre-exist — install with non-existent namespace fails | ClusterExtension referencing a namespace that does not exist reports an error condition rather than creating the namespace |
| OLMV1-008 | `spec.serviceAccount` deprecation on OCP 5.0+ | Installing without `spec.serviceAccount` succeeds (operator-controller uses cluster-admin); if specified, it is ignored or deprecated warning is emitted |
| OLMV1-009 | Uninstall via `oc delete clusterextension` | Operator deployment, CRDs, and associated RBAC are removed; the target namespace is preserved |
| OLMV1-010 | Reinstall after uninstall | After deleting and recreating the ClusterExtension (with the same or different version), the operator installs cleanly into the existing namespace |

#### Console Verification (Manual — TechPreview)

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-011 | "Cluster extensions" tab is visible in the console | The TechPreview console UI at `/k8s/cluster/olm.operatorframework.io~v1~ClusterExtension` renders correctly and lists installed ClusterExtensions |
| OLMV1-012 | ClusterExtension details page shows correct status | Clicking on the Kueue operator ClusterExtension shows conditions (`Installed`, `Progressing`), installed version, resolved source, and target namespace |
| OLMV1-013 | ClusterCatalog is visible in the console | The catalog list page shows the created ClusterCatalog with its `Serving` status and image reference |

#### Upgrades

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-014 | Upgrade by patching `spec.source.catalog.version` | Patching the version triggers a rollout to the new version; ClusterExtension transitions through `Progressing` to `Installed` |
| OLMV1-015 | Upgrade with `upgradeConstraintPolicy: CatalogProvided` (default) | Only upgrades allowed by the catalog's upgrade graph succeed; attempting to skip a required intermediate version is rejected |
| OLMV1-016 | Upgrade with `upgradeConstraintPolicy: SelfCertified` | Any version transition is permitted regardless of catalog constraints; the operator upgrades even when skipping versions |
| OLMV1-017 | CRD upgrade safety with `enforcement: Strict` | Upgrades that would remove or modify existing CRD fields are blocked when strict enforcement is enabled |
| OLMV1-018 | CRD upgrade safety with `enforcement: None` | CRD changes are applied without validation; potentially breaking CRD modifications proceed |
| OLMV1-019 | Downgrade attempt is rejected | Attempting to patch to a lower version is rejected by the upgrade constraint policy (with `CatalogProvided`) |
| OLMV1-020 | Post-upgrade operator functionality | After a successful version upgrade, the Kueue operator remains functional — existing `Kueue` CR is reconciled, pods are running, and workloads can be queued |

#### OLMv0 to OLMv1 Migration

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-021 | Manual migration: remove OLMv0 resources and create OLMv1 equivalents | Deleting Subscription, CSV, OperatorGroup, and CatalogSource, then creating ClusterCatalog + ClusterExtension results in a working OLMv1-managed operator |
| OLMV1-022 | Manual migration preserves operator data | After manual migration, existing `Kueue` CR, ClusterQueues, LocalQueues, and workload state are preserved |
| OLMV1-023 | CLI tool `migrate-operators-v0-to-v1 check` | The `check` subcommand identifies OLMv0-installed operators eligible for migration and reports their current state |
| OLMV1-024 | CLI tool `migrate-operators-v0-to-v1 convert` | The `convert` subcommand migrates the Kueue operator from OLMv0 to OLMv1, creating ClusterCatalog and ClusterExtension while removing OLMv0 resources |
| OLMV1-025 | CLI tool `migrate-operators-v0-to-v1 rollback` | The `rollback` subcommand reverts a migration in progress, restoring OLMv0 resources |
| OLMV1-026 | CLI tool `migrate-operators-v0-to-v1 cleanup` | The `cleanup` subcommand removes residual OLMv0 artifacts after a successful migration |
| OLMV1-027 | Migration preserves `AllNamespaces` install mode | Post-migration, the operator remains configured for `AllNamespaces` install mode (the only mode supported in OCP 5.1) |
| OLMV1-028 | Migration from OLMv0 with custom namespace | If the OLMv0 install used a non-default namespace, migration correctly maps the namespace to the ClusterExtension `spec.namespace` |

## Out of Scope

- **OLMv1 framework internals** — Testing of operator-controller, catalogd, or the OLMv1 resolution algorithm itself is the responsibility of the OLM team, not the Kueue operator team
- **OLMv0 regression testing** — OLMv0 lifecycle is covered by existing CI and is not re-tested as part of this plan
- **Non-Kueue operators** — Migration and lifecycle testing for other operators is outside the scope of this plan
- **OLMv1 console GA features** — The console UI is TechPreview; only basic rendering verification is in scope (OLMV1-011 through OLMV1-013)
- **Disconnected/air-gapped OLMv1 installs** — Requires mirrored FBC catalog images and registry configuration that is not yet validated for OLMv1; tracked as a follow-up
- **Multi-architecture catalog images** — ARM/s390x/ppc64le FBC images are not tested in this initial plan

### Scenarios considered and excluded

| Scenario | Reason |
|----------|--------|
| OLMv1 install with `SingleNamespace` mode | `SingleNamespace` mode has been removed in OCP 5.1; only `AllNamespaces` is supported |
| OLMv1 install with custom `spec.serviceAccount` | Deprecated on OCP 5.0+; operator-controller uses cluster-admin; testing deprecated paths is not prioritized |
| Automated console UI testing | Console is TechPreview and lacking stable test selectors; manual verification is sufficient at this stage |
| Stress/scale testing of OLMv1 catalog resolution | Catalog resolution performance is an OLM framework concern, not a per-operator concern |
| Migration during active workload processing | Edge case that depends on Kueue's own reconciliation resilience, not OLMv1 migration mechanics |

## Target Environments

- Disconnected — out of scope for initial plan (see [Out of Scope](#out-of-scope))
- FIPS — OLMv1 lifecycle is not expected to differ under FIPS; smoke-test only
- ARCH: x86_64 (primary)
- OCP versions: OpenShift 5.x nightly with `TechPreviewNoUpgrade` feature gate enabled
- Hypershift — HCP: not yet validated for OLMv1; tracked as follow-up
- Requires `TechPreviewNoUpgrade` feature gate for console UI verification (OLMV1-011 through OLMV1-013)
- CI periodic job `test-e2e-upstream-olmv1-5-1` targets OCP 5.1 nightly clusters

## Test Deliverables

- Periodic Prow job `test-e2e-upstream-olmv1-5-1` validating OLMv1-installed operator functionality ([openshift/release#89954](https://github.com/openshift/release/pull/89954))
- Manual test execution reports for console verification (OLMV1-011 through OLMV1-013), upgrade scenarios (OLMV1-014 through OLMV1-020), and migration scenarios (OLMV1-021 through OLMV1-028)
- Test report summarizing pass/fail per scenario ID, for the Docs team and OCPKUEUE-1018 epic

## Test Tasks

Testing-related work items for OLMv1 lifecycle management — test planning, authoring, and validation:

### Task 1: OLMv1 Install / Uninstall Walkthrough (OLMV1-001 through OLMV1-010)

#### Prerequisites

```bash
# Ensure you are on an OpenShift 5.x nightly cluster with TechPreviewNoUpgrade
oc get clusterversion
oc get featuregate cluster -o jsonpath='{.spec.featureSet}'
# Expected: TechPreviewNoUpgrade
```

#### OLMV1-001: Create ClusterCatalog

```bash
# Create the ClusterCatalog pointing to the Kueue FBC image
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterCatalog
metadata:
  name: kueue-catalog
spec:
  source:
    type: Image
    image:
      ref: registry.redhat.io/redhat/redhat-operator-index:v5.1
EOF

# Verify the catalog is serving
oc get clustercatalog kueue-catalog
oc get clustercatalog kueue-catalog -o jsonpath='{.status.conditions[?(@.type=="Serving")].status}'
# Expected: True

oc get clustercatalog kueue-catalog -o jsonpath='{.status.lastUnpacked}'
# Expected: a valid timestamp
```

#### OLMV1-002: Create namespace and install with explicit version

```bash
# Create the target namespace (must pre-exist)
oc create namespace openshift-kueue-operator

# Create the ClusterExtension with explicit namespace and version
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Wait for the operator to install
oc wait clusterextension kueue-operator \
  --for=condition=Installed \
  --timeout=300s

# Verify the installed version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1
```

#### OLMV1-003: Verify operator deployment and CRDs

```bash
# Check operator pod is running
oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: 1/1 Running

# Check CRD is registered
oc get crd kueues.operator.kueue.x-k8s.io
# Expected: CRD exists with Established condition

# Create a Kueue CR
oc apply -f - <<EOF
apiVersion: operator.kueue.x-k8s.io/v1
kind: Kueue
metadata:
  name: cluster
EOF

# Verify the Kueue CR is reconciled
oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True
```

#### OLMV1-004: Install without explicit namespace

```bash
# Clean up previous install
oc delete clusterextension kueue-operator --ignore-not-found
oc delete kueue cluster --ignore-not-found

# Create ClusterExtension without spec.namespace
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-default-ns
spec:
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Verify the operator deployed to the default namespace
oc get pods -n kueue-operator -l app=kueue-operator
# Expected: Pod running in kueue-operator (NOT openshift-kueue-operator)

# Clean up
oc delete clusterextension kueue-operator-default-ns
```

#### OLMV1-005: Install without explicit version

```bash
# Create ClusterExtension without version pinning
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-no-version
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Check the resolved version — may not be the latest
oc get clusterextension kueue-operator-no-version \
  -o jsonpath='{.status.install.bundle.version}'
# Note: Without explicit version, OLMv1 may resolve to 1.3.1 instead of 1.5.1
# depending on catalog upgrade constraints

# Clean up
oc delete clusterextension kueue-operator-no-version
```

#### OLMV1-006: Namespace immutability

```bash
# Install with explicit namespace
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-immutable
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-immutable \
  --for=condition=Installed --timeout=300s

# Attempt to change the namespace — should be rejected
oc patch clusterextension kueue-operator-immutable \
  --type=merge -p '{"spec":{"namespace":"different-namespace"}}'
# Expected: Error — spec.namespace is immutable

# Clean up
oc delete clusterextension kueue-operator-immutable
```

#### OLMV1-007: Non-existent namespace

```bash
# Attempt to install into a namespace that does not exist
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-bad-ns
spec:
  namespace: this-namespace-does-not-exist
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Check for error condition
oc get clusterextension kueue-operator-bad-ns \
  -o jsonpath='{.status.conditions[?(@.type=="Installed")].message}'
# Expected: Error indicating namespace does not exist

# Clean up
oc delete clusterextension kueue-operator-bad-ns
```

#### OLMV1-008: serviceAccount deprecation

```bash
# Install without spec.serviceAccount (OCP 5.0+ default)
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-no-sa
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-no-sa \
  --for=condition=Installed --timeout=300s

# Verify operator installed successfully without serviceAccount
oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: Running — operator-controller uses cluster-admin

# Clean up
oc delete clusterextension kueue-operator-no-sa
```

#### OLMV1-009: Uninstall

```bash
# Install the operator first
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Delete the ClusterExtension
oc delete clusterextension kueue-operator

# Verify operator resources are removed
oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: No resources found

oc get crd kueues.operator.kueue.x-k8s.io
# Expected: Not found (CRDs are removed)

# Verify namespace is preserved
oc get namespace openshift-kueue-operator
# Expected: Namespace still exists
```

#### OLMV1-010: Reinstall after uninstall

```bash
# Reinstall into the existing namespace (left over from OLMV1-009)
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Verify clean reinstall
oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: 1/1 Running

oc get crd kueues.operator.kueue.x-k8s.io
# Expected: CRD re-registered

# Clean up
oc delete clusterextension kueue-operator
```

### Task 2: Console Verification Walkthrough (OLMV1-011 through OLMV1-013)

#### Prerequisites

```bash
# Ensure TechPreviewNoUpgrade is enabled (required for console UI)
oc get featuregate cluster -o jsonpath='{.spec.featureSet}'
# Expected: TechPreviewNoUpgrade

# Install the operator via OLMv1 (use steps from OLMV1-001 and OLMV1-002)
# Obtain the console URL
oc whoami --show-console
```

#### OLMV1-011: Cluster extensions tab visibility

1. Open the OpenShift console URL in a browser
2. Navigate to the "Cluster extensions" section or directly visit:
   `<console-url>/k8s/cluster/olm.operatorframework.io~v1~ClusterExtension`
3. **Expected**: The page renders without errors and lists the installed `kueue-operator` ClusterExtension
4. **Verify**: The table shows the extension name, installed version, and status

#### OLMV1-012: ClusterExtension details page

1. From the Cluster extensions list, click on `kueue-operator`
2. **Expected**: The details page shows:
   - Conditions: `Installed` = True, `Progressing` = False
   - Installed version matching the pinned `spec.source.catalog.version`
   - Resolved source catalog reference
   - Target namespace (`openshift-kueue-operator`)
3. **Verify**: All status fields are populated and consistent with `oc get clusterextension kueue-operator -o yaml`

#### OLMV1-013: ClusterCatalog visibility

1. Navigate to the catalog list page in the console (if available under TechPreview)
2. **Expected**: The `kueue-catalog` ClusterCatalog is listed with:
   - `Serving` status = True
   - Image reference matching the configured `spec.source.image.ref`
3. **Verify**: Status matches `oc get clustercatalog kueue-catalog -o yaml`

### Task 3: Upgrade Walkthrough (OLMV1-014 through OLMV1-020)

#### Prerequisites

```bash
# Install an older version of the operator to test upgrades
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterCatalog
metadata:
  name: kueue-catalog
spec:
  source:
    type: Image
    image:
      ref: registry.redhat.io/redhat/redhat-operator-index:v5.1
EOF

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.3.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s
```

#### OLMV1-014: Upgrade by patching version

```bash
# Patch the version to trigger an upgrade
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1"}}}}'

# Watch the upgrade progress
oc get clusterextension kueue-operator -w
# Expected: Progressing=True, then Installed=True

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Verify the new version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1
```

#### OLMV1-015: Upgrade with CatalogProvided constraint policy (default)

```bash
# Reset to an older version
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.3.1","upgradeConstraintPolicy":"CatalogProvided"}}}}'

# CatalogProvided is the default — only upgrade paths defined in the
# catalog's upgrade graph are allowed
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1"}}}}'

# If the catalog defines a valid upgrade path from 1.3.1 -> 1.5.1:
# Expected: Upgrade succeeds
# If the catalog requires an intermediate version:
# Expected: Error condition indicating the upgrade path is not allowed

oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Installed")].message}'
```

#### OLMV1-016: Upgrade with SelfCertified constraint policy

```bash
# Set SelfCertified to allow any version transition
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"upgradeConstraintPolicy":"SelfCertified","version":"1.5.1"}}}}'

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Expected: Upgrade succeeds regardless of catalog-defined constraints
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1
```

#### OLMV1-017: CRD upgrade safety — Strict

```bash
# Set enforcement to Strict
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"Strict"}}}}}'

# Attempt an upgrade that modifies CRD fields
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1"}}}}'

# Expected: If the new version modifies existing CRD fields in a
# backward-incompatible way, the upgrade is blocked with a
# CRDUpgradeSafety condition explaining which fields failed validation
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions}'
```

#### OLMV1-018: CRD upgrade safety — None

```bash
# Set enforcement to None (skip CRD safety checks)
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"None"}}}}}'

# Upgrade proceeds without CRD field validation
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1"}}}}'

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Expected: Upgrade succeeds regardless of CRD field changes
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
```

#### OLMV1-019: Downgrade attempt

```bash
# Attempt to downgrade with CatalogProvided policy
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"upgradeConstraintPolicy":"CatalogProvided","version":"1.3.1"}}}}'

# Expected: Error — downgrades are not allowed by the catalog constraint policy
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Installed")].message}'
# Expected: Message indicating the version transition is not permitted
```

#### OLMV1-020: Post-upgrade operator functionality

```bash
# After a successful upgrade (from OLMV1-014 or OLMV1-016), verify functionality

# Check operator pod is running with new version
oc get pods -n openshift-kueue-operator -l app=kueue-operator -o wide
# Expected: Running with updated image

# Create/verify Kueue CR
oc apply -f - <<EOF
apiVersion: operator.kueue.x-k8s.io/v1
kind: Kueue
metadata:
  name: cluster
EOF

oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True

# Verify kueue-controller-manager is running
oc get pods -n openshift-kueue-operator -l app=kueue-controller-manager
# Expected: Running

# Verify workload queueing works
oc get clusterqueues
oc get localqueues --all-namespaces
# Expected: Pre-existing queues are intact and operational
```

### Task 4: OLMv0 to OLMv1 Migration Walkthrough (OLMV1-021 through OLMV1-028)

#### Prerequisites

```bash
# Start with an OLMv0-installed Kueue operator
# Verify OLMv0 resources exist
oc get subscription -n openshift-kueue-operator cluster-kueue-operator
oc get csv -n openshift-kueue-operator
oc get operatorgroup -n openshift-kueue-operator
oc get catalogsource -n openshift-marketplace

# Create test workloads to verify preservation
oc apply -f - <<EOF
apiVersion: operator.kueue.x-k8s.io/v1
kind: Kueue
metadata:
  name: cluster
EOF
```

#### OLMV1-021: Manual migration

```bash
# Step 1: Record the current operator version and namespace
CURRENT_CSV=$(oc get subscription cluster-kueue-operator \
  -n openshift-kueue-operator \
  -o jsonpath='{.status.currentCSV}')
echo "Current CSV: $CURRENT_CSV"

# Step 2: Delete OLMv0 resources (order matters)
oc delete subscription cluster-kueue-operator -n openshift-kueue-operator
oc delete csv "$CURRENT_CSV" -n openshift-kueue-operator
oc delete operatorgroup -n openshift-kueue-operator --all

# Step 3: Wait for OLMv0 operator pods to terminate
oc wait pod -n openshift-kueue-operator \
  -l app=kueue-operator \
  --for=delete --timeout=120s

# Step 4: Create OLMv1 ClusterCatalog
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterCatalog
metadata:
  name: kueue-catalog
spec:
  source:
    type: Image
    image:
      ref: registry.redhat.io/redhat/redhat-operator-index:v5.1
EOF

oc wait clustercatalog kueue-catalog \
  --for=jsonpath='{.status.conditions[?(@.type=="Serving")].status}'=True \
  --timeout=120s

# Step 5: Create OLMv1 ClusterExtension
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    catalog:
      packageName: cluster-kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Step 6: Verify operator is running under OLMv1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1

oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: Running
```

#### OLMV1-022: Manual migration preserves data

```bash
# After completing OLMV1-021, verify operator data is preserved

# Check Kueue CR still exists and is reconciled
oc get kueue cluster
oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True

# Check ClusterQueues are preserved
oc get clusterqueues
# Expected: Pre-existing ClusterQueues are listed

# Check LocalQueues are preserved
oc get localqueues --all-namespaces
# Expected: Pre-existing LocalQueues are listed

# Check workload state
oc get workloads --all-namespaces
# Expected: Pre-existing workloads retain their admission status
```

#### OLMV1-023: CLI tool — check

```bash
# Run the migration check command
oc adm migrate-operators-v0-to-v1 check

# Expected output: Lists OLMv0-installed operators and their migration eligibility
# The Kueue operator should be listed as eligible for migration
# Output includes: operator name, namespace, current version, install mode
```

#### OLMV1-024: CLI tool — convert

```bash
# Run the migration conversion (from a fresh OLMv0 install)
oc adm migrate-operators-v0-to-v1 convert \
  --subscription-namespace=openshift-kueue-operator \
  --subscription-name=cluster-kueue-operator

# Expected: The tool performs the following automatically:
# 1. Creates a ClusterCatalog if one does not exist
# 2. Creates a ClusterExtension for the operator
# 3. Removes the OLMv0 Subscription and CSV
# 4. Reports success with the new ClusterExtension name

# Verify the result
oc get clusterextension
# Expected: kueue-operator ClusterExtension exists

oc get subscription -n openshift-kueue-operator
# Expected: No resources found (OLMv0 Subscription removed)
```

#### OLMV1-025: CLI tool — rollback

```bash
# If the conversion encounters issues, rollback
oc adm migrate-operators-v0-to-v1 rollback \
  --subscription-namespace=openshift-kueue-operator \
  --subscription-name=cluster-kueue-operator

# Expected: OLMv0 resources are restored
oc get subscription -n openshift-kueue-operator cluster-kueue-operator
# Expected: Subscription exists

oc get clusterextension kueue-operator
# Expected: Not found (OLMv1 resources removed)

oc get pods -n openshift-kueue-operator -l app=kueue-operator
# Expected: Running (OLMv0 operator restored)
```

#### OLMV1-026: CLI tool — cleanup

```bash
# After a successful conversion (OLMV1-024), clean up residual OLMv0 artifacts
oc adm migrate-operators-v0-to-v1 cleanup \
  --subscription-namespace=openshift-kueue-operator \
  --subscription-name=cluster-kueue-operator

# Expected: Any remaining OLMv0 artifacts (OperatorGroup, old CSVs) are removed
oc get operatorgroup -n openshift-kueue-operator
# Expected: No resources found

oc get csv -n openshift-kueue-operator
# Expected: No resources found
```

#### OLMV1-027: AllNamespaces install mode preservation

```bash
# After migration (OLMV1-021 or OLMV1-024), verify install mode

# Check the ClusterExtension does not restrict to a single namespace
oc get clusterextension kueue-operator -o yaml | grep -A5 installNamespace
# Expected: No single-namespace restriction

# Verify the operator watches all namespaces
oc logs -n openshift-kueue-operator \
  -l app=kueue-operator --tail=50 | grep -i "namespace"
# Expected: Operator is configured for AllNamespaces mode

# Create a LocalQueue in a different namespace to confirm
oc create namespace test-olmv1-ns
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta1
kind: LocalQueue
metadata:
  name: test-queue
  namespace: test-olmv1-ns
spec:
  clusterQueue: ""
EOF

# Expected: LocalQueue is created successfully (operator watches all namespaces)
# Clean up
oc delete localqueue test-queue -n test-olmv1-ns
oc delete namespace test-olmv1-ns
```

#### OLMV1-028: Migration with custom namespace

```bash
# If the OLMv0 install used a custom namespace, verify migration maps it correctly
# This test assumes the OLMv0 operator was installed in a non-default namespace

# Record the OLMv0 namespace
OLMV0_NS=$(oc get subscription -A \
  -l operators.coreos.com/cluster-kueue-operator \
  -o jsonpath='{.items[0].metadata.namespace}')
echo "OLMv0 namespace: $OLMV0_NS"

# Perform migration (manual or CLI)
# The ClusterExtension spec.namespace should match the original namespace
oc get clusterextension kueue-operator \
  -o jsonpath='{.spec.namespace}'
# Expected: Matches $OLMV0_NS

oc get pods -n "$OLMV0_NS" -l app=kueue-operator
# Expected: Operator running in the original namespace
```

### Task 5: CI Automation Validation

- Verify the periodic Prow job `test-e2e-upstream-olmv1-5-1` is defined and functional in [openshift/release#89954](https://github.com/openshift/release/pull/89954)
- Confirm the job installs the Kueue operator via OLMv1 on an OCP 5.1 nightly cluster
- Review job results to ensure the upstream Kueue e2e test suite passes with the OLMv1-installed operator
- Track job stability and any flake patterns

## Pass/Fail Criteria

- No critical or major defects remain open against OLMV1-001 through OLMV1-028
- The periodic Prow job `test-e2e-upstream-olmv1-5-1` passes consistently, confirming OLMv1-installed operator functionality
- Manual console verification (OLMV1-011 through OLMV1-013) confirms the TechPreview UI renders ClusterExtension and ClusterCatalog resources correctly
- Upgrade scenarios (OLMV1-014 through OLMV1-020) demonstrate version transitions, constraint policies, and CRD safety enforcement work as designed
- Migration scenarios (OLMV1-021 through OLMV1-028) confirm both manual and CLI-assisted migration paths preserve operator data and functionality
- Uninstall (OLMV1-009) correctly removes operator resources while preserving the namespace

## Risks

| Risk | Impact |
|------|--------|
| OLMv1 console UI is TechPreview and may change between OCP releases | Console verification tests (OLMV1-011 through OLMV1-013) may need updates as the UI evolves; test selectors and navigation paths may break |
| `migrate-operators-v0-to-v1` CLI tool is new and may have undiscovered edge cases | Migration tests (OLMV1-023 through OLMV1-026) depend on CLI tool stability; rollback (OLMV1-025) behavior is critical for production safety |
| Version resolution without explicit pinning is non-deterministic | OLMV1-005 may resolve to different versions depending on catalog content and timing, making reproducibility difficult |
| Catalog FBC image availability for older versions | Upgrade tests (OLMV1-014 through OLMV1-016) require multiple operator versions available in the catalog; if older FBC images are pruned, upgrade path testing becomes limited |
| OLMv1 API surface is evolving between OCP 5.0 and 5.1 | Field deprecations (e.g., `spec.serviceAccount`) and behavioral changes may require test plan updates for each OCP release |
| Disconnected and Hypershift environments not covered in initial plan | These environments are deferred; if OLMv1 behavior differs in disconnected or HCP clusters, gaps will not be caught until follow-up testing |
| `SingleNamespace` mode removal in OCP 5.1 | Operators previously installed with `SingleNamespace` mode must be migrated to `AllNamespaces`; this migration path is not separately tested |
| `TechPreviewNoUpgrade` requirement for console testing | Clusters with TechPreview enabled cannot be upgraded, limiting the ability to test upgrade paths that span OCP versions |
