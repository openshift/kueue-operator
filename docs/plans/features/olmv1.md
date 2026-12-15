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
- [Test Tasks](#test-tasks) — Work breakdown with references to walkthrough steps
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
| Walkthrough | [docs/olmv1/](../../olmv1/) — step-by-step procedures and YAML manifests |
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
  - **E2E (automated)**: A periodic Prow job (`test-e2e-upstream-olmv1-5-1`) installs the Kueue operator via OLMv1 `ClusterCatalog` + `ClusterExtension` on an OpenShift 5.x nightly cluster with `TechPreviewNoUpgrade` enabled, then runs the upstream Kueue e2e test suite to validate functional correctness of the OLMv1-installed operator. This job is defined in [openshift/release#89954](https://github.com/openshift/release/pull/89954).
  - **E2E (manual)**: Console UI verification, upgrade path validation, and OLMv0-to-OLMv1 migration testing are performed manually against OpenShift 5.x nightly clusters because the OLMv1 console is TechPreview and migration involves destructive one-time operations that are difficult to automate reliably in CI.

## Test Scope

### Upstream Tests

There are no upstream tests for OLMv1 lifecycle management. OLM is an OpenShift-specific framework. See the [Test Strategy](#test-strategy) section.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| — | _No upstream OLMv1 tests exist_ | _OLM is OpenShift-specific_ |

### Downstream Tests

Three layers, matching how the operator is actually tested. OLMv1 is an install/lifecycle concern — all scenarios are E2E tests that run on a live OCP cluster. There are no unit or CEL tests because OLMv1 resources (`ClusterExtension`, `ClusterCatalog`) are owned by the OLM team, not the Kueue operator.

#### Unit

There are no unit tests for OLMv1. OLMv1 lifecycle management operates at the cluster level.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| — | _No unit tests — OLMv1 is an install/lifecycle concern_ | _All validation is E2E_ |

#### CEL / envtest (API layer)

There are no CEL/envtest tests for OLMv1. The `ClusterExtension` and `ClusterCatalog` CRDs are owned by the OLM team, not the Kueue operator.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| — | _No CEL tests — CRDs are OLM-owned_ | _CRD validation is the OLM team's responsibility_ |

#### E2E

All OLMv1 scenarios are E2E tests that run on a live OCP cluster. Step-by-step procedures are in [docs/olmv1/](../../olmv1/).

##### Install / Uninstall

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| OLMV1-001 | Implemented | Create ClusterCatalog with FBC image reference | ClusterCatalog reaches `Serving` status with `lastUnpacked` timestamp; optional — built-in `openshift-redhat-operators` already serves the package |
| OLMV1-001b | Implemented | Verify kueue-operator bundle CSV compatibility with OLMv1 | CSV declares only `AllNamespaces` install mode and contains no `dependencies`, `apiservicedefinitions`, `webhookdefinitions`, or `OperatorConditions` |
| OLMV1-002 | Implemented | Create ClusterExtension with explicit namespace and version | Kueue operator installs into the specified pre-existing namespace with the pinned version; ClusterExtension reaches `Installed` condition |
| OLMV1-002b | Implemented | Install Kueue via ClusterExtension WITHOUT cert-manager (negative test) | ClusterExtension reaches `Installed` (OLMv1 does not check dependencies), but Kueue CR reports dependency failure when cert-manager CRDs are missing |
| OLMV1-003 | Implemented | Verify operator deployment and CRDs after OLMv1 install | Kueue operator pod is running, `Kueue` CRD is registered, and creating a `Kueue` CR (`metadata.name: cluster`) succeeds |
| OLMV1-004 | Implemented | Install without explicit `spec.namespace` — OLM-managed namespace | When `spec.namespace` is omitted, OLM creates `openshift-kueue-operator` from bundle metadata; namespace is deleted on uninstall. Negative case: pre-existing namespace causes `ObjectCollision` |
| OLMV1-005 | Implemented | Install without explicit `spec.source.catalog.version` | Without version pinning, OLMv1 resolves to the highest allowed version from the catalog |
| OLMV1-006 | Implemented | Namespace immutability — patch `spec.namespace` is rejected | Attempting to change `spec.namespace` after creation returns an admission error |
| OLMV1-007 | Implemented | Namespace must pre-exist — install with non-existent namespace fails | ClusterExtension referencing a non-existent namespace reports an error condition |
| OLMV1-008 | Implemented | `spec.serviceAccount` deprecation on OCP 5.0+ | Installing without `spec.serviceAccount` succeeds; operator-controller uses cluster-admin |
| OLMV1-009 | Implemented | Uninstall via `oc delete clusterextension` with proper ordering | Proper order: workloads/queues -> Kueue CR -> ClusterExtension. OLM-owned resources removed; operand-created CRDs remain |
| OLMV1-009b | Implemented | Delete ClusterExtension with Kueue CR present — stranded finalizer | Deleting ClusterExtension before CR strands `kueue.openshift.io/finalizer`; recovery: patch finalizer away |
| OLMV1-010 | Implemented | Reinstall after uninstall | After clean OLMV1-009, recreating ClusterExtension installs cleanly; `ObjectCollision` may occur if residual objects remain |

##### Console Verification (Manual — TechPreview)

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| OLMV1-011 | Implemented | "Cluster extensions" tab is visible in the console | TechPreview console UI renders correctly and lists installed ClusterExtensions |
| OLMV1-012 | Implemented | ClusterExtension details page shows correct status | Conditions (`Installed`, `Progressing`), installed version, resolved source, and target namespace |
| OLMV1-013 | Implemented | ClusterCatalog is visible in the console | Catalog list page shows `Serving` status and image reference |

##### Upgrades (OLMv1-to-OLMv1)

> **Note:** All upgrades in this section are within the OLMv1 framework — both the starting
> and target versions (1.4.4, 1.4.5, 1.5.1) are OLMv1 installations managed via
> `ClusterExtension`. This section tests OLMv1 version upgrade mechanics (version patching,
> constraint policies, CRD safety enforcement). For OLMv0-to-OLMv1 migration — which
> changes the management framework from `Subscription`/`CSV` to `ClusterExtension` — see
> the [Migration](#olmv0-to-olmv1-migration) section.

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| OLMV1-014 | Implemented | In-graph upgrade by patching `spec.source.catalog.version` (1.4.4 -> 1.4.5) | Version patch within the same channel triggers rollout; ClusterExtension transitions through `Progressing` to `Installed` with version 1.4.5 |
| OLMV1-015 | Implemented | Cross-channel upgrade rejected under `CatalogProvided` (1.4.5 -> 1.5.1) | Upgrade deterministically rejected — stable-v1.4 and stable-v1.5 channels are not connected; `Progressing` condition shows `reason=Retrying` |
| OLMV1-017 | Implemented | CRD upgrade safety — Strict blocks real upgrade (1.4.5 -> 1.5.1) | With `SelfCertified` + `Strict`, the 1.4.5->1.5.1 upgrade is blocked by the `deviceClassMappings` CEL rule change; `Progressing` shows `reason=Retrying` with CRD validation error. **Customer impact:** Strict is the default when `spec.install.preflight` is omitted |
| OLMV1-016 | Implemented | Upgrade with `SelfCertified` + `enforcement: None` (1.4.5 -> 1.5.1) | After OLMV1-017 showed Strict blocking, switching enforcement to `None` allows the cross-channel upgrade to proceed |
| OLMV1-019 | Implemented | Downgrade attempt is rejected | Patching to 1.4.4 from 1.5.1 is rejected by `CatalogProvided` policy |
| OLMV1-020 | Implemented | Post-upgrade operator functionality | After upgrade, operator remains functional — Kueue CR reconciled, Job submission creates Workload, existing workloads preserved |

##### OLMv0 to OLMv1 Migration

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| OLMV1-M1 | Implemented | Manual migration: back up CR, remove OLMv0 resources, create ClusterExtension, resolve collisions | Full manual migration procedure with collision resolution loop |
| OLMV1-M2 | Implemented | Manual migration preserves operator data | Kueue CR config survives through backup/restore; ClusterQueues, LocalQueues, and workloads survive untouched |
| OLMV1-M3 | Implemented | CLI tool `migrate-operators-v0-to-v1 convert` — OLMv0 to OLMv1 | Removes Subscription and CatalogSource, creates ClusterExtension; reaches `Installed` (~20s after convert) |
| OLMV1-M4 | Implemented | CLI tool `migrate-operators-v0-to-v1 rollback` — OLMv1 to OLMv0 | Restores Subscription and CatalogSource from MigrationTarget CR; uses ClusterExtension name, requires `--acknowledge-installed` |
| OLMV1-M5 | Implemented | CLI tool `migrate-operators-v0-to-v1 convert` — re-convert after rollback | Verifies CLI idempotency; same convert command as OLMV1-M3 |
| OLMV1-M6 | Implemented | CLI tool `migrate-operators-v0-to-v1 cleanup` — remove MigrationTarget | Removes MigrationTarget CR; ClusterExtension remains |
| OLMV1-M7 | Implemented | Migration preserves `AllNamespaces` install mode; OperatorGroup behavior | No `olm.targetNamespaces` annotation post-migration; OperatorGroup remains after CLI convert unless `--delete-operatorgroup` is passed |
| OLMV1-M8 | Implemented | Migration from OLMv0 with custom namespace | Records OLMv0 namespace before migration; post-migration ClusterExtension `spec.namespace` matches the original |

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
- Manual test execution reports for console verification (OLMV1-011 through OLMV1-013), upgrade scenarios (OLMV1-014 through OLMV1-020), and migration scenarios (OLMV1-M1 through OLMV1-M8)
- Test report summarizing pass/fail per scenario ID, for the Docs team and OCPKUEUE-1018 epic

## Test Tasks

Step-by-step walkthrough procedures and YAML manifests are in [docs/olmv1/](../../olmv1/).

### Task 1: OLMv1 Install / Uninstall (OLMV1-001 through OLMV1-010)

Walkthrough: [docs/olmv1/README.md — Section 1](../../olmv1/README.md#1-install--uninstall)

Covers ClusterCatalog creation, ClusterExtension install with various configurations (explicit namespace, default namespace, no version), namespace immutability, serviceAccount deprecation, uninstall ordering with finalizer behavior, and reinstall after clean uninstall. Includes cert-manager dependency negative test (OLMV1-002b) and bundle CSV compatibility check (OLMV1-001b).

### Task 2: Console Verification (OLMV1-011 through OLMV1-013)

Walkthrough: [docs/olmv1/README.md — Section 2](../../olmv1/README.md#2-console-verification-manual--techpreview)

Manual verification of the TechPreview OLMv1 console UI: Cluster extensions tab, ClusterExtension details page, and ClusterCatalog visibility.

### Task 3: OLMv1-to-OLMv1 Upgrades (OLMV1-014 through OLMV1-020)

Walkthrough: [docs/olmv1/README.md — Section 3](../../olmv1/README.md#3-upgrades-olmv1-to-olmv1)

Tests OLMv1 version upgrade mechanics. Both the starting and target versions are OLMv1 installations — this section does not cover OLMv0-to-OLMv1 migration. Covers in-graph upgrade (1.4.4 -> 1.4.5), cross-channel upgrade rejection under CatalogProvided, CRD upgrade safety with Strict enforcement, SelfCertified + None bypass, downgrade rejection, and post-upgrade functionality.

### Task 4: OLMv0 to OLMv1 Migration (OLMV1-M1 through OLMV1-M8)

Walkthrough: [docs/olmv1/README.md — Section 4](../../olmv1/README.md#4-olmv0-to-olmv1-migration)

Manual migration (back up, remove OLMv0 resources, create ClusterExtension, resolve ObjectCollisions, restore CR) and CLI-based migration (convert, rollback, re-convert, cleanup). Verifies data preservation, AllNamespaces install mode, and custom namespace handling.

### Task 5: CI Automation Validation

- Verify the periodic Prow job `test-e2e-upstream-olmv1-5-1` is defined and functional in [openshift/release#89954](https://github.com/openshift/release/pull/89954)
- Confirm the job installs the Kueue operator via OLMv1 on an OCP 5.1 nightly cluster
- Review job results to ensure the upstream Kueue e2e test suite passes with the OLMv1-installed operator
- Track job stability and any flake patterns

## Pass/Fail Criteria

- **All scoped scenarios (OLMV1-001 through OLMV1-020 and OLMV1-M1 through OLMV1-M8) must be executed and pass**
- No critical or major defects remain open against any executed scenario
- The periodic Prow job `test-e2e-upstream-olmv1-5-1` passes consistently, confirming OLMv1-installed operator functionality
- CLI migration scenarios (OLMV1-M3 through OLMV1-M6) use the `migrate-operators-v0-to-v1` binary built from `library-olm` main branch; these scenarios should be re-validated when the official release ships via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693)

## Risks

| Risk | Impact |
|------|--------|
| OLMv1 console UI is TechPreview and may change between OCP releases | Console verification tests (OLMV1-011 through OLMV1-013) may need updates as the UI evolves; test selectors and navigation paths may break |
| `migrate-operators-v0-to-v1` CLI tool not yet in an official release | **Partially mitigated:** The CLI binary is available from `library-olm` main branch and has been validated (OLMV1-M3 through OLMV1-M6). The official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693) is still pending; behavior may change between the main-branch build and the official release |
| Version resolution without explicit pinning is non-deterministic | OLMV1-005 may resolve to different versions depending on catalog content and timing, making reproducibility difficult |
| Catalog FBC image availability for older versions | Upgrade tests (OLMV1-014 through OLMV1-016) require multiple operator versions available in the catalog; if older FBC images are pruned, upgrade path testing becomes limited |
| OLMv1 API surface is evolving between OCP 5.0 and 5.1 | Field deprecations (e.g., `spec.serviceAccount`) and behavioral changes may require test plan updates for each OCP release |
| Disconnected and Hypershift environments not covered in initial plan | These environments are deferred; if OLMv1 behavior differs in disconnected or HCP clusters, gaps will not be caught until follow-up testing |
| `SingleNamespace` mode removal in OCP 5.1 | Operators previously installed with `SingleNamespace` mode must be migrated to `AllNamespaces`; this migration path is not separately tested |
| `TechPreviewNoUpgrade` requirement for console testing | Clusters with TechPreview enabled cannot be upgraded, limiting the ability to test upgrade paths that span OCP versions |
| Uninstall ordering and finalizers | Deleting the ClusterExtension before cleaning up the Kueue CR removes the extension immediately but strands the `kueue.openshift.io/finalizer` on the CR (OLMV1-009b); recovery requires patching the finalizer away. Users must follow the correct uninstall order (workloads -> CR -> ClusterExtension) |
| Migration adoption — ObjectCollision | During OLMv0->OLMv1 migration, pre-existing objects (CRDs, RBAC, namespace) may collide with OLMv1-managed objects, requiring manual deletion of colliding resources from ClusterObjectSet status |
| OLM-managed namespace deleted on uninstall | When `spec.namespace` is omitted from the ClusterExtension, OLM owns the namespace and deletes it on uninstall, potentially removing user-created resources in that namespace |
