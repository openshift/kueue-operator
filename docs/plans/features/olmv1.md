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
| Migration CLI Epic | [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) — Migration CLI tool tracking epic |
| Bugs | None known at time of writing |

## Introduction

Starting with OpenShift 5.0, Operator Lifecycle Manager v1 (OLMv1) becomes the primary mechanism for installing and managing operators, replacing the legacy OLMv0 `Subscription`/`CatalogSource`/`OperatorGroup`/`CSV` model. OLMv1 introduces two new cluster-scoped resources:

- **`ClusterCatalog`**: Defines an operator catalog source using `spec.source.type: Image` and `spec.source.image.ref` pointing to a File-Based Catalog (FBC) image. Replaces the OLMv0 `CatalogSource`.
- **`ClusterExtension`**: Declares which operator to install, its target namespace, version constraints, and upgrade policy. Replaces the OLMv0 `Subscription` + `OperatorGroup` combination.

Key behavioral differences from OLMv0 that require testing:

1. **Namespace handling**: `spec.namespace` on `ClusterExtension` is immutable after creation. When `spec.namespace` is omitted, the namespace comes from bundle metadata (`openshift-kueue-operator`) and is OLM-managed — created, owned, and deleted on uninstall. When `spec.namespace` is explicitly set, the namespace must already exist.
2. **Service account deprecation**: `spec.serviceAccount` is deprecated on OCP 5.0+; operator-controller now uses cluster-admin privileges directly.
3. **Version resolution**: Without explicit `spec.source.catalog.version`, OLMv1 resolves to the highest allowed version from the catalog.
4. **Install mode**: Only `AllNamespaces` install mode is supported; `SingleNamespace` mode has been removed in OCP 5.1.
5. **Uninstall behavior**: Deleting the `ClusterExtension` removes only OLM-owned objects: operator deployment, `kueues.kueue.openshift.io` CRD, and associated RBAC. Operand-created `kueue.x-k8s.io` CRDs remain. The namespace is removed if OLM-managed (i.e., created by OLM when `spec.namespace` was omitted); explicitly created namespaces are preserved.
6. **Upgrade controls**: Version upgrades are controlled via `spec.source.catalog.version` patching with `upgradeConstraintPolicy` (`CatalogProvided` default or `SelfCertified`) and CRD upgrade safety enforcement (`spec.install.preflight.crdUpgradeSafety.enforcement`: `None` or `Strict`).
7. **Migration path**: Existing OLMv0 installations must be migrated either manually (removing OLMv0 resources and creating OLMv1 equivalents) or via the `migrate-operators-v0-to-v1` CLI tool.
8. **Bundle compatibility**: The kueue-operator CSV declares only the `AllNamespaces` install mode and contains no `dependencies`, `apiservicedefinitions`, `webhookdefinitions`, or `OperatorConditions`. OLMv1 validates install mode, dependencies, API services, and webhooks at install time (OperatorConditions are never checked by OLMv1). These properties can be verified with grep assertions on the CSV to catch future bundle changes that could break OLMv1 compatibility (see OLMV1-001b).
9. **cert-manager dependency**: The kueue-operator bundle references cert-manager resources for TLS certificate management. Under OLMv0, cert-manager was resolved automatically via the CSV's `required` field. OLMv1 does not resolve operator dependencies — the Red Hat cert-manager operator (stable-v1 channel) must be installed manually before installing Kueue. If cert-manager is absent, the ClusterExtension still reports `Installed` (OLMv1 does not validate runtime dependencies), but the Kueue CR will fail to reconcile when cert-manager CRDs are missing (see OLMV1-002b).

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
| OLMV1-001 | Create ClusterCatalog with FBC image reference (optional — built-in `openshift-redhat-operators` already serves the package) | ClusterCatalog reaches `Serving` status with `lastUnpacked` timestamp; if used alongside built-in catalog, pin resolution via `spec.source.catalog.selector.matchLabels` |
| OLMV1-001b | Verify kueue-operator bundle CSV compatibility with OLMv1 | CSV declares only `AllNamespaces` install mode and contains no `dependencies`, `apiservicedefinitions`, `webhookdefinitions`, or `OperatorConditions` — properties that OLMv1 checks (or ignores) at install time |
| OLMV1-002 | Create ClusterExtension with explicit namespace and version | Kueue operator installs into the specified pre-existing namespace with the pinned version; ClusterExtension reaches `Installed` condition |
| OLMV1-002b | Install Kueue via ClusterExtension WITHOUT cert-manager (negative test) | ClusterExtension reaches `Installed` (OLMv1 does not check dependencies), but Kueue CR reports dependency failure when cert-manager CRDs are missing; documents the behavior change from OLMv0 |
| OLMV1-003 | Verify operator deployment and CRDs after OLMv1 install | Kueue operator pod is running, `Kueue` CRD is registered, and creating a `Kueue` CR (`metadata.name: cluster`) succeeds |
| OLMV1-004 | Install without explicit `spec.namespace` — OLM-managed namespace from bundle metadata | When `spec.namespace` is omitted, OLM creates `openshift-kueue-operator` from bundle metadata with `olm.operatorframework.io/owner-name` label; namespace is deleted on uninstall. Negative case: pre-existing namespace causes `ObjectCollision` |
| OLMV1-005 | Install without explicit `spec.source.catalog.version` resolves to highest allowed version | Without version pinning, OLMv1 resolves to the highest allowed version from the catalog |
| OLMV1-006 | Namespace immutability — patch `spec.namespace` is rejected | Attempting to change `spec.namespace` after creation returns an admission error, confirming the field is immutable |
| OLMV1-007 | Namespace must pre-exist — install with non-existent namespace fails | ClusterExtension referencing a namespace that does not exist reports an error condition rather than creating the namespace |
| OLMV1-008 | `spec.serviceAccount` deprecation on OCP 5.0+ | Installing without `spec.serviceAccount` succeeds (operator-controller uses cluster-admin); if specified, it is ignored or deprecated warning is emitted |
| OLMV1-009 | Uninstall via `oc delete clusterextension` with proper ordering | Proper uninstall order: workloads/queues → Kueue CR → ClusterExtension. Operator deployment, `kueues.kueue.openshift.io` CRD, and RBAC are removed; operand-created `kueue.x-k8s.io` CRDs remain. OLM-managed namespace is deleted |
| OLMV1-009b | Delete ClusterExtension with Kueue CR present — stranded finalizer | Deleting ClusterExtension before cleaning up the CR removes the extension immediately, but the operator is gone before it can process the Kueue CR's `kueue.openshift.io/finalizer`; the CR and its CRD stay in Terminating state. Recovery: patch the finalizer away with `oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'` |
| OLMV1-010 | Reinstall after uninstall | After a clean OLMV1-009 uninstall, recreating the ClusterExtension installs cleanly. Note: if prior uninstall left residual objects, `ObjectCollision` may occur |

#### Console Verification (Manual — TechPreview)

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-011 | "Cluster extensions" tab is visible in the console | The TechPreview console UI at `/k8s/cluster/olm.operatorframework.io~v1~ClusterExtension` renders correctly and lists installed ClusterExtensions |
| OLMV1-012 | ClusterExtension details page shows correct status | Clicking on the Kueue operator ClusterExtension shows conditions (`Installed`, `Progressing`), installed version, resolved source, and target namespace |
| OLMV1-013 | ClusterCatalog is visible in the console | The catalog list page shows the created ClusterCatalog with its `Serving` status and image reference |

#### Upgrades

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-014 | In-graph upgrade by patching `spec.source.catalog.version` (1.4.4 → 1.4.5) | Patching the version within the same channel triggers a rollout; kueue-operator.v1.4.5 skips 1.4.0–1.4.4 in stable-v1.4; ClusterExtension transitions through `Progressing` to `Installed` with version 1.4.5 |
| OLMV1-015 | Cross-channel upgrade rejected under `CatalogProvided` (1.4.5 → 1.5.1) | Upgrade from 1.4.5 to 1.5.1 is deterministically rejected under default `CatalogProvided` policy because stable-v1.4 and stable-v1.5 channels are not connected; `Progressing` condition shows reason `Retrying` |
| OLMV1-017 | CRD upgrade safety — Strict blocks real upgrade (1.4.5 → 1.5.1) | With `SelfCertified` + `Strict`, the 1.4.5→1.5.1 upgrade is blocked: v1.5.1 adds a CEL rule to `deviceClassMappings` that OLM treats as unsafe. Version stays at 1.4.5; `Progressing` shows `Retrying` with CRD validation error. **Customer impact:** Strict is the default when `spec.install.preflight` is omitted |
| OLMV1-016 | Upgrade with `SelfCertified` + `enforcement: None` (1.4.5 → 1.5.1) | After 017 showed Strict blocking, switching enforcement to `None` while keeping `SelfCertified` allows the cross-channel upgrade to 1.5.1 to proceed |
| OLMV1-018 | CRD upgrade safety with `enforcement: None` | Validated by OLMV1-016: enforcement `None` skips CRD field validation, allowing the `deviceClassMappings` CEL rule change through |
| OLMV1-019 | Downgrade attempt is rejected | Attempting to patch to 1.4.4 from 1.5.1 is rejected by the upgrade constraint policy (with `CatalogProvided`) |
| OLMV1-020 | Post-upgrade operator functionality | After a successful version upgrade, the Kueue operator remains functional — existing `Kueue` CR is reconciled, pods are running, concrete Job submission creates a Workload resource, and existing workloads are preserved |

#### OLMv0 to OLMv1 Migration

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| OLMV1-021 | Manual migration: back up CR, remove OLMv0 resources, create ClusterExtension, resolve collisions | Back up and delete Kueue CR while OLMv0 operator runs, delete Subscription/CSV/OperatorGroup (NOT CatalogSource), create ClusterExtension, delete colliding objects from ClusterObjectSet status, wait for Installed, restore Kueue CR |
| OLMV1-022 | Manual migration preserves operator data | After manual migration, Kueue CR config survives only through backup/restore. ClusterQueues, LocalQueues, and workloads survive untouched |
| OLMV1-023 | CLI tool `migrate-operators-v0-to-v1 convert` — OLMv0 to OLMv1 | Removes Subscription and CatalogSource, creates ClusterExtension; ClusterExtension reaches `Installed` (~20s after convert). CLI binary built from `library-olm` main branch; official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) pending |
| OLMV1-024 | CLI tool `migrate-operators-v0-to-v1 rollback` — OLMv1 to OLMv0 | Restores Subscription and CatalogSource from the MigrationTarget CR; takes ~12s. Uses ClusterExtension name (`kueue-operator-migrate`), requires `--acknowledge-installed` |
| OLMV1-025 | CLI tool `migrate-operators-v0-to-v1 convert` — re-convert after rollback | Re-runs convert after a rollback to verify idempotency; same command as OLMV1-023 |
| OLMV1-026 | CLI tool `migrate-operators-v0-to-v1 cleanup` — remove MigrationTarget | Removes the MigrationTarget CR; takes ~15s. Final step after a successful convert when rollback is no longer needed |
| OLMV1-027 | Migration preserves `AllNamespaces` install mode; OperatorGroup behavior | Post-migration, no `olm.targetNamespaces` annotation is present, confirming cluster-wide scope (the only mode supported in OCP 5.1). After CLI `convert`, the OperatorGroup remains by default unless `--delete-operatorgroup` is passed — this is by design (the OperatorGroup is not harmful, just unnecessary for OLMv1). After manual migration, no OperatorGroup exists (it was explicitly deleted in OLMV1-021) |
| OLMV1-028 | Migration from OLMv0 with custom namespace | Record the OLMv0 namespace (via `operators.coreos.com/kueue-operator.<ns>` label) BEFORE deleting the Subscription; post-migration ClusterExtension `spec.namespace` matches the original |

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

# Install the Red Hat cert-manager operator (stable-v1 channel).
# OLMv1 does not resolve operator dependencies automatically — unlike OLMv0,
# which pulled in cert-manager via the CSV's `required` field.
# cert-manager must be installed before the Kueue operator.
oc create namespace cert-manager-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: openshift-cert-manager-operator
spec:
  namespace: cert-manager-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: openshift-cert-manager-operator
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension openshift-cert-manager-operator \
  --for=condition=Installed --timeout=300s

# Verify cert-manager CRDs are available
oc get crd certificates.cert-manager.io
oc get crd issuers.cert-manager.io
# Expected: Both CRDs exist
```

#### OLMV1-001: Create ClusterCatalog

> **Note:** The built-in `openshift-redhat-operators` ClusterCatalog already serves the
> `kueue-operator` package. Creating a custom catalog is optional and only needed to test
> catalog creation itself. If both catalogs exist, pin resolution in ClusterExtensions
> using `spec.source.catalog.selector.matchLabels: {olm.operatorframework.io/metadata.name: kueue-catalog}`.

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

# Clean up the custom catalog to avoid resolution ambiguity in subsequent tests
# (subsequent tests use the built-in openshift-redhat-operators catalog)
oc delete clustercatalog kueue-catalog
```

#### OLMV1-001b: Verify bundle CSV compatibility with OLMv1

> **Purpose:** The kueue-operator bundle must declare only `AllNamespaces` install mode
> and contain no `dependencies`, `apiservicedefinitions`, `webhookdefinitions`, or
> `OperatorConditions` in its CSV. OLMv1 validates install mode, dependencies, API services,
> and webhooks at install time (OperatorConditions are never checked). These grep assertions
> catch future bundle changes that could break OLMv1 compatibility.

```bash
# Render the kueue-operator bundle metadata from the catalog
# Use the built-in openshift-redhat-operators catalog
CATALOG_URL=$(oc get clustercatalog openshift-redhat-operators \
  -o jsonpath='{.status.urls.base}')

# Extract the latest kueue-operator bundle's CSV properties
BUNDLE_CSV=$(curl -sk "${CATALOG_URL}/api/v1/all" | \
  jq -r '[.[] | select(.schema == "olm.bundle" and .package == "kueue-operator")] | last | .properties[] | select(.type == "olm.csv.metadata") | .value')

# Verify AllNamespaces is the only supported install mode
echo "$BUNDLE_CSV" | jq -e '.installModes[] | select(.supported == true and .type == "AllNamespaces")'
# Expected: match found

echo "$BUNDLE_CSV" | jq -e '[.installModes[] | select(.supported == true)] | length == 1'
# Expected: true (only AllNamespaces is supported)

# Verify no required dependencies (OLMv1 checks these at install time)
echo "$BUNDLE_CSV" | jq -e '.apiservicedefinitions == {} or .apiservicedefinitions == null'
# Expected: true (no API service definitions)

# Alternative: grep the rendered bundle for absence of dependency/webhook declarations
curl -sk "${CATALOG_URL}/api/v1/all" | \
  jq -r '[.[] | select(.schema == "olm.bundle" and .package == "kueue-operator")] | last' | \
  grep -c '"olm.package.required"' || echo "No package dependencies declared (expected)"
# Expected: 0 or "No package dependencies declared"

curl -sk "${CATALOG_URL}/api/v1/all" | \
  jq -r '[.[] | select(.schema == "olm.bundle" and .package == "kueue-operator")] | last' | \
  grep -c '"olm.webhookdefinitions"' || echo "No webhook definitions declared (expected)"
# Expected: 0 or "No webhook definitions declared"

# Verify no OperatorConditions (OLMv1 never checks these, but verify none exist)
oc get operatorcondition -n openshift-kueue-operator 2>&1 || true
# Expected: No resources found or resource type not recognized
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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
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

#### OLMV1-002b: Install WITHOUT cert-manager — dependency failure (negative test)

> **Purpose:** OLMv1 does not resolve operator dependencies automatically. Under OLMv0,
> cert-manager was pulled in via the CSV's `required` field. With OLMv1, if a user forgets
> to install cert-manager before Kueue, the ClusterExtension still reports `Installed`
> (OLMv1 does not validate runtime dependencies), but the Kueue CR will fail to reconcile
> because cert-manager CRDs are missing. This is a behavior change from OLMv0 that users
> will encounter.

```bash
# Precondition: cert-manager is NOT installed
# Remove cert-manager if present from a previous test
oc delete clusterextension openshift-cert-manager-operator --ignore-not-found
oc delete clusterextension kueue-operator --ignore-not-found

# Wait for cert-manager CRDs to be removed
sleep 15
oc get crd certificates.cert-manager.io 2>&1 || true
# Expected: Not found (cert-manager is not installed)

# Create namespace and install Kueue WITHOUT cert-manager
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# OLMv1 does NOT check dependencies — the ClusterExtension reaches Installed
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s
# Expected: Condition met — OLMv1 reports Installed even without cert-manager

# Now create the Kueue CR — this is where the dependency failure surfaces
oc apply -f - <<EOF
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
EOF

# The Kueue CR will fail to reconcile — cert-manager CRDs are missing
sleep 30
oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: False or empty — the operator cannot create Certificate/Issuer resources

oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Degraded")]}'
# Expected: Degraded condition present, message references missing cert-manager resources

# Document the error for users: this is what happens when cert-manager is forgotten
oc get kueue cluster -o yaml
# Note: Under OLMv0, this scenario was impossible because OLM resolved the cert-manager
# dependency automatically. With OLMv1, users must install cert-manager manually first.

# Clean up
oc delete kueue cluster --ignore-not-found --timeout=30s || \
  oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'
oc delete clusterextension kueue-operator --ignore-not-found

# Re-install cert-manager for subsequent tests (see Prerequisites)
oc create namespace cert-manager-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: openshift-cert-manager-operator
spec:
  namespace: cert-manager-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: openshift-cert-manager-operator
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension openshift-cert-manager-operator \
  --for=condition=Installed --timeout=300s
```

#### OLMV1-003: Verify operator deployment and CRDs

```bash
# Check operator pod is running
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: 2/2 Running

# Check CRD is registered
oc get crd kueues.kueue.openshift.io
# Expected: CRD exists with Established condition

# Create a Kueue CR
oc apply -f - <<EOF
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
EOF

# Verify the Kueue CR is reconciled
oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True
```

#### OLMV1-004: Install without explicit namespace (OLM-managed namespace)

```bash
# Precondition: openshift-kueue-operator namespace must NOT exist
oc delete namespace openshift-kueue-operator --ignore-not-found
oc delete clusterextension kueue-operator --ignore-not-found

# Create ClusterExtension without spec.namespace
# OLM will create the namespace from bundle metadata (openshift-kueue-operator)
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-default-ns
spec:
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-default-ns \
  --for=condition=Installed --timeout=300s

# Verify OLM created the namespace from bundle metadata
oc get namespace openshift-kueue-operator
# Expected: Namespace exists (created by OLM, NOT manually)

# Verify the OLM-managed label is present
oc get namespace openshift-kueue-operator \
  -o jsonpath='{.metadata.labels.olm\.operatorframework\.io/owner-name}'
# Expected: kueue-operator-default-ns (the ClusterExtension name)

# Verify operator pods are running (expect 2/2)
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: 2/2 Running

# Verify namespace is DELETED on uninstall (OLM-managed namespace)
oc delete clusterextension kueue-operator-default-ns
oc get namespace openshift-kueue-operator
# Expected: Not found (OLM-managed namespace is deleted on uninstall)
```

**Negative case: Pre-existing namespace causes ObjectCollision**

```bash
# Create the namespace before the ClusterExtension
oc create namespace openshift-kueue-operator

# Create ClusterExtension without spec.namespace
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-collision
spec:
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Expected: ObjectCollision — OLM cannot take ownership of a pre-existing namespace
oc get clusterextension kueue-operator-collision \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}'
# Expected: reason=Retrying, message indicates ObjectCollision

# Clean up
oc delete clusterextension kueue-operator-collision --ignore-not-found
oc delete namespace openshift-kueue-operator --ignore-not-found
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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Check the resolved version
oc get clusterextension kueue-operator-no-version \
  -o jsonpath='{.status.install.bundle.version}'
# Note: Without explicit version, OLMv1 resolves to the highest allowed version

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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Check for error condition on the Progressing condition
oc get clusterextension kueue-operator-bad-ns \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}'
# Expected: reason=Retrying, message indicates namespace does not exist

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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-no-sa \
  --for=condition=Installed --timeout=300s

# Verify operator installed successfully without serviceAccount
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: Running — operator-controller uses cluster-admin

# Clean up
oc delete clusterextension kueue-operator-no-sa
```

#### OLMV1-009: Uninstall (proper ordering)

```bash
# Install the operator first
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Create a Kueue CR and verify it's reconciled
oc apply -f - <<EOF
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
EOF

oc wait kueue cluster --for=condition=Available --timeout=120s

# Step 1: Delete workloads and queues first
oc delete workloads.kueue.x-k8s.io --all --all-namespaces --ignore-not-found
oc delete localqueues --all --all-namespaces --ignore-not-found
oc delete clusterqueues --all --ignore-not-found

# Step 2: Delete the Kueue CR
oc delete kueue cluster

# Step 3: Delete the ClusterExtension
oc delete clusterextension kueue-operator

# Verify OLM-owned resources are removed
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: No resources found

# kueues.kueue.openshift.io CRD is removed (OLM-owned)
oc get crd kueues.kueue.openshift.io
# Expected: Not found

# Operand-created kueue.x-k8s.io CRDs REMAIN
oc get crd clusterqueues.kueue.x-k8s.io
# Expected: CRD still exists (not OLM-owned)

# Namespace behavior depends on how it was created:
# - If explicitly created (spec.namespace was set): namespace is preserved
# - If OLM-managed (spec.namespace was omitted): namespace is deleted
oc get namespace openshift-kueue-operator
# Expected: Namespace still exists (we explicitly created it in this test)
```

#### OLMV1-009b: Delete ClusterExtension with CR present — stranded finalizer

> **Finding:** When the ClusterExtension is deleted before the Kueue CR, the extension
> resource itself is removed immediately — OLM does not block on the CR. However, the
> operator is now gone, so nothing can process the `kueue.openshift.io/finalizer` on the
> Kueue CR. The CR enters `Terminating` state and stays there. The
> `kueues.kueue.openshift.io` CRD also stays because it is owned by the Terminating CR.
>
> **Recovery:** Patch the finalizer away — the CR is already Terminating, it just cannot
> complete deletion on its own:
> ```
> oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'
> ```
> Note: `oc delete kueue cluster` does NOT work here because the CR is already marked for
> deletion. The delete command returns immediately but the CR remains stuck.

```bash
# Install the operator
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Create a Kueue CR
oc apply -f - <<EOF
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
EOF

oc wait kueue cluster --for=condition=Available --timeout=120s

# Delete ClusterExtension WITHOUT deleting the CR first (incorrect order)
oc delete clusterextension kueue-operator

# Expected: ClusterExtension is deleted immediately (resource is removed)
oc get clusterextension kueue-operator
# Expected: Not found — the extension resource itself is gone

# The operator is now removed, but the Kueue CR has a stranded finalizer
oc get kueue cluster -o jsonpath='{.metadata.finalizers}'
# Expected: ["kueue.openshift.io/finalizer"]

oc get kueue cluster -o jsonpath='{.metadata.deletionTimestamp}'
# Expected: Not set yet — the CR is not automatically deleted, it stays Active
# but cannot be cleaned up because the operator that processes the finalizer is gone

# Attempt to delete the CR — it enters Terminating but stays stuck
oc delete kueue cluster --timeout=30s || true

oc get kueue cluster -o jsonpath='{.metadata.deletionTimestamp}'
# Expected: Deletion timestamp is set (CR is Terminating)

# The CRD also stays because it is owned by the Terminating CR
oc get crd kueues.kueue.openshift.io
# Expected: CRD still exists

# Recovery: patch the finalizer away (oc delete does NOT work — CR is already Terminating)
oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'

# Wait for the CR to complete deletion now that the finalizer is removed
sleep 5

# Verify clean state
oc get kueue cluster
# Expected: Not found (CR deletion completed after finalizer was patched away)

oc get crd kueues.kueue.openshift.io
# Expected: Not found (CRD is removed now that the owning CR is gone)
```

#### OLMV1-010: Reinstall after uninstall

> **Note:** This test depends on a clean OLMV1-009 uninstall. If the previous uninstall
> left residual objects (e.g., from an incomplete 009b scenario), reinstall may fail
> with `ObjectCollision`. In that case, delete the colliding objects shown in the
> ClusterObjectSet status before retrying.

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
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Verify clean reinstall (expect 2/2)
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: 2/2 Running

oc get crd kueues.kueue.openshift.io
# Expected: CRD re-registered

# If ObjectCollision occurs, check ClusterObjectSet for colliding objects:
# oc get clusterobjectset -l olm.operatorframework.io/owner-name=kueue-operator -o yaml
# Delete the listed colliding objects, then wait for Installed condition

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
2. **Expected**: The `openshift-redhat-operators` ClusterCatalog (built-in) is listed with:
   - `Serving` status = True
   - Image reference matching the configured `spec.source.image.ref`
3. **Verify**: Status matches `oc get clustercatalog openshift-redhat-operators -o yaml`

### Task 3: Upgrade Walkthrough (OLMV1-014 through OLMV1-020)

#### Prerequisites

```bash
# Install an older version of the operator to test upgrades
# Uses the built-in openshift-redhat-operators catalog (no custom catalog needed)
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.4.4"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s
```

#### OLMV1-014: In-graph upgrade by patching version (1.4.4 → 1.4.5)

```bash
# Patch the version to trigger an in-graph upgrade (same channel)
# kueue-operator.v1.4.5 skips 1.4.0–1.4.4 in stable-v1.4
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.4.5"}}}}'

# Watch the upgrade progress
oc get clusterextension kueue-operator -w
# Expected: Progressing=True, then Installed=True

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Verify the new version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.4.5 (in-graph upgrade succeeds under default CatalogProvided policy)
```

#### OLMV1-015: Cross-channel upgrade rejected under CatalogProvided (1.4.5 → 1.5.1)

```bash
# After OLMV1-014, the operator is at 1.4.5
# Attempt cross-channel upgrade to 1.5.1 with CatalogProvided (default)
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1","upgradeConstraintPolicy":"CatalogProvided"}}}}'

# Expected: Upgrade is deterministically rejected — stable-v1.4 and stable-v1.5 are not connected
# Check the Progressing condition for the rejection
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}'
# Expected: reason=Retrying, message indicates no valid upgrade path from 1.4.5 to 1.5.1

# Verify the operator remains at the previous version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.4.5 (unchanged — upgrade was rejected)

# Reset the version back to 1.4.5 to clear the error state
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.4.5"}}}}'
```

#### OLMV1-017: CRD upgrade safety — Strict blocks 1.4.5 → 1.5.1

> **Finding:** From 1.4.5, Strict enforcement blocks the upgrade to 1.5.1. The v1.5.1
> bundle adds a CEL validation rule to `spec.config.resources.deviceClassMappings` — a
> field that already exists in the 1.4 CRD. OLM treats adding a CEL rule to an existing
> field as an unsafe CRD change:
>
> ```
> validating upgrade for CRD "kueues.kueue.openshift.io": v1:
> ^.spec.config.resources.deviceClassMappings.items.sources.items: unhandled: unhandled changes found
> (Rule <empty> -> "has(self.type) && self.type == 'Capacity' ? has(self.capacity) : !has(self.capacity)";
> Message <empty> -> "capacity is required when type is Capacity, and forbidden otherwise")
> ```
>
> No crafted bundle is needed — this is a real negative test. From 1.3.x the
> `deviceClassMappings` field does not exist, so the same change counts as additive and
> Strict does not block it. The difference is specific to the 1.4 → 1.5 transition.
>
> **Customer impact:** `Strict` is the default when `spec.install.preflight` is omitted.
> A customer on 1.4.x needs **both** `upgradeConstraintPolicy: SelfCertified` **and**
> `crdUpgradeSafety.enforcement: None` to reach 1.5.1. This should be called out in the
> product documentation.

```bash
# After OLMV1-015, the operator is at 1.4.5 with CatalogProvided
# Apply SelfCertified (to bypass channel constraints) + Strict + version 1.5.1 in one patch
oc patch clusterextension kueue-operator --type=merge -p \
  '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"Strict"}}},"source":{"catalog":{"upgradeConstraintPolicy":"SelfCertified","version":"1.5.1"}}}}'

# Expected: Upgrade is blocked by Strict CRD safety enforcement
# The deviceClassMappings CEL rule change is flagged as unsafe
sleep 30

oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}'
# Expected: reason=Retrying, message contains "unhandled changes found" and
# references the deviceClassMappings CEL rule

# Verify the version is unchanged
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.4.5 (upgrade blocked by Strict enforcement)
```

#### OLMV1-016: Upgrade with SelfCertified + enforcement: None (1.4.5 → 1.5.1)

> **Note:** This step follows OLMV1-017. The extension already has `SelfCertified` and
> `version: "1.5.1"` set from the 017 patch. Only the enforcement needs to change.
> This validates both the SelfCertified cross-channel upgrade and enforcement: None.

```bash
# After OLMV1-017 showed Strict blocking, switch enforcement to None
# SelfCertified and version 1.5.1 are already set from 017
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"None"}}}}}'

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Expected: Cross-channel upgrade to 1.5.1 succeeds with SelfCertified + enforcement: None
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1
```

#### OLMV1-018: CRD upgrade safety — None

> **Note:** Validated by OLMV1-016 above. Switching enforcement from `Strict` to `None`
> allowed the `deviceClassMappings` CEL rule change to pass through without validation,
> completing the 1.4.5 → 1.5.1 upgrade. No separate step is needed.

```bash
# Confirm enforcement: None is in effect and the upgrade completed
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1 — confirming enforcement: None allowed the CRD changes through
```

#### OLMV1-019: Downgrade attempt

```bash
# Attempt to downgrade with CatalogProvided policy (from 1.5.1 back to 1.4.4)
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"upgradeConstraintPolicy":"CatalogProvided","version":"1.4.4"}}}}'

# Expected: Error — downgrades are not allowed by the catalog constraint policy
# Check the Progressing condition for the rejection
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}'
# Expected: reason=Retrying, message indicates the version transition is not permitted

# Verify the operator remains at the current version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1 (unchanged — downgrade was rejected)
```

#### OLMV1-020: Post-upgrade operator functionality

```bash
# After a successful upgrade (from OLMV1-014 or OLMV1-016), verify functionality

# Check operator pod is running with new version (expect 2/2)
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator -o wide
# Expected: 2/2 Running with updated image

# Create/verify Kueue CR
oc apply -f - <<EOF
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
EOF

oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True

# Verify kueue-controller-manager is running
oc get pods -n openshift-kueue-operator -l control-plane=controller-manager
# Expected: Running

# Verify workload queueing works — existing queues preserved
oc get clusterqueues
oc get localqueues --all-namespaces
# Expected: Pre-existing queues are intact and operational

# Submit a concrete Job and verify Workload resource is created
oc create namespace test-post-upgrade --dry-run=client -o yaml | oc apply -f -
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ResourceFlavor
metadata:
  name: test-flavor
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ClusterQueue
metadata:
  name: test-cq
spec:
  resourceGroups:
  - coveredResources: ["cpu", "memory"]
    flavors:
    - name: test-flavor
      resources:
      - name: cpu
        nominalQuota: 1
      - name: memory
        nominalQuota: 1Gi
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: LocalQueue
metadata:
  name: test-lq
  namespace: test-post-upgrade
spec:
  clusterQueue: test-cq
EOF
oc apply -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: test-post-upgrade-job
  namespace: test-post-upgrade
  labels:
    kueue.x-k8s.io/queue-name: test-lq
spec:
  template:
    spec:
      containers:
      - name: test
        image: registry.access.redhat.com/ubi9/ubi-minimal:latest
        command: ["sleep", "5"]
        resources:
          requests:
            cpu: 100m
            memory: 128Mi
      restartPolicy: Never
EOF

# Verify a Workload resource was created for the Job
oc get workloads.kueue.x-k8s.io -n test-post-upgrade
# Expected: A workload corresponding to test-post-upgrade-job is listed

# Verify existing workloads are preserved
oc get workloads.kueue.x-k8s.io --all-namespaces
# Expected: Pre-existing workloads retain their admission status

# Clean up test resources
oc delete job test-post-upgrade-job -n test-post-upgrade --ignore-not-found
oc delete localqueue test-lq -n test-post-upgrade --ignore-not-found
oc delete clusterqueue test-cq --ignore-not-found
oc delete resourceflavor test-flavor --ignore-not-found
oc delete namespace test-post-upgrade --ignore-not-found
```

### Task 4: OLMv0 to OLMv1 Migration Walkthrough (OLMV1-021 through OLMV1-028)

#### Prerequisites

```bash
# Start with an OLMv0-installed Kueue operator
# Verify OLMv0 resources exist
oc get subscription -n openshift-kueue-operator kueue-operator
oc get csv -n openshift-kueue-operator
oc get operatorgroup -n openshift-kueue-operator
oc get catalogsource -n openshift-marketplace

# Create a Kueue CR and test workloads to verify preservation
oc apply -f - <<EOF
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
EOF

oc wait kueue cluster --for=condition=Available --timeout=120s
```

#### OLMV1-021: Manual migration

> **Important:** Do NOT delete the `redhat-operators` CatalogSource. The built-in
> `openshift-redhat-operators` ClusterCatalog already serves the package for OLMv1.
>
> **Warning:** The backup in Step 1 is **mandatory**, not optional. Step 5 may require
> deleting `kueues.kueue.openshift.io` CRD to resolve collisions, which cascade-deletes
> any remaining Kueue CR.

```bash
# Step 1: Back up and delete the Kueue CR while the OLMv0 operator is still running
# WARNING: This backup is MANDATORY — Step 5 may delete the kueues.kueue.openshift.io
# CRD, which cascade-deletes any remaining Kueue CR. Without this backup, the CR is lost.
oc get kueue cluster -o yaml > /tmp/kueue-cr-backup.yaml
oc delete kueue cluster --wait --timeout=180s
# --wait confirms the finalizer was processed while the OLMv0 operator was still running.
# This avoids stranding kueue.openshift.io/finalizer (see OLMV1-009b for the same hazard).

# Step 2: Record the current CSV and delete OLMv0 resources
CURRENT_CSV=$(oc get subscription kueue-operator \
  -n openshift-kueue-operator \
  -o jsonpath='{.status.currentCSV}')
echo "Current CSV: $CURRENT_CSV"

oc delete subscription kueue-operator -n openshift-kueue-operator
oc delete csv "$CURRENT_CSV" -n openshift-kueue-operator
oc delete operatorgroup -n openshift-kueue-operator --all

# Step 3: Wait for OLMv0 operator pods to terminate
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=delete --timeout=120s

# Step 4: Create OLMv1 ClusterExtension
# (No custom catalog needed — uses built-in openshift-redhat-operators)
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Step 5: Resolve ObjectCollisions in a loop
# Collisions appear one phase at a time — fixing one reveals the next.
# On 1.5.1, the known colliding objects are:
#   - customresourcedefinitions/kueues.kueue.openshift.io
#   - clusterroles/kueue-batch-admin-role
#   - clusterroles/kueue-batch-user-role
#
# WARNING: Deleting kueues.kueue.openshift.io CRD will cascade-delete any remaining
# Kueue CR. The backup in Step 1 is mandatory for this reason.

# List colliding objects:
oc get clusterobjectset -o json | jq -r '.items[].status.observedPhases[]?.objectDetails[]?
  | select(.messages[]? | test("collision")) | [.resource, .name] | join("/")' | sort -u

# Delete each colliding object, then recheck — collisions surface one phase at a time:
# oc delete <resource>/<name>
# Re-run the jq command above after each round of deletions until no collisions remain.

# Step 6: Wait for Installed condition
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Step 7: Restore the Kueue CR from backup
oc apply -f /tmp/kueue-cr-backup.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s

# Step 8: Verify operator is running under OLMv1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: 1.5.1

oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: 2/2 Running
```

#### OLMV1-022: Manual migration preserves data

```bash
# After completing OLMV1-021, verify operator data is preserved

# Kueue CR config survives only through backup/restore (from step 7 in OLMV1-021)
oc get kueue cluster
oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}'
# Expected: True (restored from backup)

# Verify the restored CR has the correct spec
oc get kueue cluster -o jsonpath='{.spec.managementState}'
# Expected: Managed
oc get kueue cluster -o jsonpath='{.spec.config.integrations.frameworks}'
# Expected: ["BatchJob"]

# ClusterQueues survive untouched (not removed during migration)
oc get clusterqueues
# Expected: Pre-existing ClusterQueues are listed

# LocalQueues survive untouched
oc get localqueues --all-namespaces
# Expected: Pre-existing LocalQueues are listed

# Workloads survive untouched
oc get workloads.kueue.x-k8s.io --all-namespaces
# Expected: Pre-existing workloads retain their admission status
```

#### OLMV1-023: CLI tool — convert (OLMv0 → OLMv1)

> **Note:** The `migrate-operators-v0-to-v1` CLI binary is built from the `library-olm`
> main branch. The `olm-0to1` release build has a stale pin and should not be used.
> The official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693)
> is still pending.

```bash
# Precondition: OLMv0-installed Kueue operator is running
oc get subscription -n openshift-kueue-operator kueue-operator
# Expected: Subscription exists

# Run the CLI convert command (~25 seconds)
migrate-operators-v0-to-v1 convert kueue-operator \
  -n openshift-kueue-operator

# Expected: The tool performs the following automatically:
# 1. Removes the OLMv0 Subscription and CatalogSource
# 2. Creates a ClusterExtension for the operator
# 3. Reports success with the new ClusterExtension name (kueue-operator-migrate)

# Verify the ClusterExtension reaches Installed (~20s after convert finishes)
oc wait clusterextension kueue-operator-migrate \
  --for=condition=Installed --timeout=120s

oc get clusterextension kueue-operator-migrate \
  -o jsonpath='{.status.install.bundle.version}'
# Expected: Installed version matches the OLMv0 version

# Verify OLMv0 resources are removed
oc get subscription -n openshift-kueue-operator kueue-operator 2>&1 || true
# Expected: Not found (removed by convert)

# Verify operator is running under OLMv1
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: Running
```

#### OLMV1-024: CLI tool — rollback (OLMv1 → OLMv0)

> **Note:** The rollback command takes the **ClusterExtension name** (`kueue-operator-migrate`),
> NOT the operator name. The `--acknowledge-installed` flag is required.
> CLI binary built from `library-olm` main branch; official release via
> [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) pending.

```bash
# Precondition: OLMV1-023 convert has been completed
oc get clusterextension kueue-operator-migrate
# Expected: ClusterExtension exists (created by convert)

# Run the CLI rollback command (~12 seconds)
# Note: uses the ClusterExtension name, NOT the operator package name
migrate-operators-v0-to-v1 rollback kueue-operator-migrate \
  -n openshift-kueue-operator \
  --acknowledge-installed

# Expected: The tool restores OLMv0 resources:
# 1. Restores the Subscription
# 2. Restores the CatalogSource
# 3. Removes the ClusterExtension

# Verify OLMv0 resources are restored
oc get subscription -n openshift-kueue-operator kueue-operator
# Expected: Subscription exists again

oc get catalogsource -n openshift-marketplace
# Expected: CatalogSource exists

# Verify the ClusterExtension is removed
oc get clusterextension kueue-operator-migrate 2>&1 || true
# Expected: Not found (removed by rollback)

# Verify operator is running under OLMv0
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: Running
```

#### OLMV1-025: CLI tool — re-convert after rollback

> **Note:** This verifies the CLI tool is idempotent after a rollback. Uses the same
> convert command as OLMV1-023. CLI binary built from `library-olm` main branch;
> official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693)
> pending.

```bash
# Precondition: OLMV1-024 rollback has been completed — operator is back on OLMv0
oc get subscription -n openshift-kueue-operator kueue-operator
# Expected: Subscription exists (restored by rollback)

# Re-run the same convert command as OLMV1-023
migrate-operators-v0-to-v1 convert kueue-operator \
  -n openshift-kueue-operator

# Verify the ClusterExtension reaches Installed again
oc wait clusterextension kueue-operator-migrate \
  --for=condition=Installed --timeout=120s

# Verify OLMv0 resources are removed again
oc get subscription -n openshift-kueue-operator kueue-operator 2>&1 || true
# Expected: Not found

# Verify operator is running under OLMv1
oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: Running
```

#### OLMV1-026: CLI tool — cleanup

> **Note:** The cleanup command removes the MigrationTarget CR. This is the final step
> after a successful convert when rollback is no longer needed. CLI binary built from
> `library-olm` main branch; official release via
> [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) pending.

```bash
# Precondition: OLMV1-023 or OLMV1-025 convert has been completed
oc get clusterextension kueue-operator-migrate
# Expected: ClusterExtension exists

# Run the CLI cleanup command (~15 seconds)
migrate-operators-v0-to-v1 cleanup kueue-operator-migrate \
  -n openshift-kueue-operator

# Expected: MigrationTarget CR is removed

# Verify operator continues to run normally under OLMv1
oc get clusterextension kueue-operator-migrate
# Expected: ClusterExtension still exists (cleanup only removes MigrationTarget)

oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator
# Expected: Running
```

#### OLMV1-027: AllNamespaces install mode preservation and OperatorGroup behavior

> **Note:** After a CLI `convert` (OLMV1-023), the OperatorGroup **remains** by default.
> Pass `--delete-operatorgroup` to the `convert` command to remove it. This is by design —
> the OperatorGroup is not harmful, just unnecessary for OLMv1.
>
> After a manual migration (OLMV1-021), the OperatorGroup does not exist because it was
> explicitly deleted in Step 2.

```bash
# After migration (OLMV1-021 or OLMV1-023), verify install mode

# Check OperatorGroup status:
# - After manual migration (OLMV1-021): No OperatorGroup expected (explicitly deleted)
# - After CLI convert (OLMV1-023): OperatorGroup remains unless --delete-operatorgroup was passed
oc get operatorgroup -n openshift-kueue-operator
# Expected (manual migration): No resources found
# Expected (CLI convert without --delete-operatorgroup): OperatorGroup still present (harmless)

# Verify no olm.targetNamespaces annotation is present on the operator deployment
oc get deployment -n openshift-kueue-operator -o yaml | grep olm.targetNamespaces || echo "No olm.targetNamespaces annotation found"
# Expected: No olm.targetNamespaces annotation found (confirms cluster-wide scope)

# Create a ClusterQueue and LocalQueue in a different namespace to confirm
oc create namespace test-olmv1-ns
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ClusterQueue
metadata:
  name: test-cq-allns
spec:
  resourceGroups:
  - coveredResources: ["cpu", "memory"]
    flavors:
    - name: default-flavor
      resources:
      - name: cpu
        nominalQuota: 1
      - name: memory
        nominalQuota: 1Gi
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: LocalQueue
metadata:
  name: test-queue
  namespace: test-olmv1-ns
spec:
  clusterQueue: test-cq-allns
EOF

# Expected: LocalQueue is created successfully (operator watches all namespaces)
oc get localqueue test-queue -n test-olmv1-ns -o jsonpath='{.status}'
# Expected: status is populated (operator is reconciling across namespaces)

# Clean up
oc delete localqueue test-queue -n test-olmv1-ns
oc delete clusterqueue test-cq-allns
oc delete namespace test-olmv1-ns
```

#### OLMV1-028: Migration with custom namespace

```bash
# If the OLMv0 install used a custom namespace, verify migration maps it correctly
# This test assumes the OLMv0 operator was installed in a non-default namespace

# IMPORTANT: Record the OLMv0 namespace BEFORE deleting the Subscription
# The label format is: operators.coreos.com/kueue-operator.<namespace>
OLMV0_NS=$(oc get subscription -A \
  -o jsonpath='{range .items[?(@.spec.name=="kueue-operator")]}{.metadata.namespace}{end}')
echo "OLMv0 namespace: $OLMV0_NS"

# Verify the OLMv0 label exists on the namespace
oc get namespace "$OLMV0_NS" --show-labels | grep "operators.coreos.com/kueue-operator"
# Expected: Label operators.coreos.com/kueue-operator.$OLMV0_NS is present

# Perform migration using OLMV1-021 procedure with the recorded namespace
# (back up CR, delete OLMv0 resources, create ClusterExtension, resolve collisions)
# The ClusterExtension spec.namespace should match the original namespace
oc get clusterextension kueue-operator \
  -o jsonpath='{.spec.namespace}'
# Expected: Matches $OLMV0_NS

oc get pods -n "$OLMV0_NS" -l name=openshift-kueue-operator
# Expected: 2/2 Operator running in the original namespace
```

### Task 5: CI Automation Validation

- Verify the periodic Prow job `test-e2e-upstream-olmv1-5-1` is defined and functional in [openshift/release#89954](https://github.com/openshift/release/pull/89954)
- Confirm the job installs the Kueue operator via OLMv1 on an OCP 5.1 nightly cluster
- Review job results to ensure the upstream Kueue e2e test suite passes with the OLMv1-installed operator
- Track job stability and any flake patterns

## Pass/Fail Criteria

- **All scoped scenarios (OLMV1-001 through OLMV1-028) must be executed and pass**
- No critical or major defects remain open against any executed scenario
- The periodic Prow job `test-e2e-upstream-olmv1-5-1` passes consistently, confirming OLMv1-installed operator functionality
- CLI migration scenarios (OLMV1-023 through OLMV1-026) use the `migrate-operators-v0-to-v1` binary built from `library-olm` main branch; these scenarios should be re-validated when the official release ships via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693)

## Risks

| Risk | Impact |
|------|--------|
| OLMv1 console UI is TechPreview and may change between OCP releases | Console verification tests (OLMV1-011 through OLMV1-013) may need updates as the UI evolves; test selectors and navigation paths may break |
| `migrate-operators-v0-to-v1` CLI tool not yet in an official release | **Partially mitigated:** The CLI binary is available from `library-olm` main branch and has been validated (OLMV1-023 through OLMV1-026). The official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) is still pending; behavior may change between the main-branch build and the official release |
| Version resolution without explicit pinning is non-deterministic | OLMV1-005 may resolve to different versions depending on catalog content and timing, making reproducibility difficult |
| Catalog FBC image availability for older versions | Upgrade tests (OLMV1-014 through OLMV1-016) require multiple operator versions available in the catalog; if older FBC images are pruned, upgrade path testing becomes limited |
| OLMv1 API surface is evolving between OCP 5.0 and 5.1 | Field deprecations (e.g., `spec.serviceAccount`) and behavioral changes may require test plan updates for each OCP release |
| Disconnected and Hypershift environments not covered in initial plan | These environments are deferred; if OLMv1 behavior differs in disconnected or HCP clusters, gaps will not be caught until follow-up testing |
| `SingleNamespace` mode removal in OCP 5.1 | Operators previously installed with `SingleNamespace` mode must be migrated to `AllNamespaces`; this migration path is not separately tested |
| `TechPreviewNoUpgrade` requirement for console testing | Clusters with TechPreview enabled cannot be upgraded, limiting the ability to test upgrade paths that span OCP versions |
| Uninstall ordering and finalizers | Deleting the ClusterExtension before cleaning up the Kueue CR removes the extension immediately but strands the `kueue.openshift.io/finalizer` on the CR (OLMV1-009b); the CR and CRD stay in Terminating state. Recovery requires patching the finalizer away: `oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'`. Users must follow the correct uninstall order (workloads → CR → ClusterExtension) or perform this recovery |
| Migration adoption — ObjectCollision | During OLMv0→OLMv1 migration, pre-existing objects (CRDs, RBAC, namespace) may collide with OLMv1-managed objects, requiring manual deletion of colliding resources from ClusterObjectSet status |
| OLM-managed namespace deleted on uninstall | When `spec.namespace` is omitted from the ClusterExtension, OLM owns the namespace and deletes it on uninstall, potentially removing user-created resources in that namespace |
