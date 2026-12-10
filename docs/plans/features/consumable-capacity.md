# Test Plan for Consumable Capacity (DRA Quota)

**Plan Status:** Draft  
**Feature:** [OCPSTRAT-3317](https://redhat.atlassian.net/browse/OCPSTRAT-3317) — Consumable Capacity (DRA quota-based resource accounting)  
**Testing Epic:** [OCPKUEUE-724](https://redhat.atlassian.net/browse/OCPKUEUE-724)  

## Overview

- [References](#references) — KEPs, JIRA tickets, upstream/downstream PRs, and implementation docs
- [Introduction](#introduction) — Feature overview and scope for RHBoK 1.5
- [Test Strategy](#test-strategy) — Upstream vs downstream approach and deduplication
- [Test Scope](#test-scope) — Upstream and downstream test scenarios (required and optional)
- [Out of Scope](#out-of-scope) — What is not being tested and why
- [Target Environments](#target-environments) — OCP versions, Kubernetes 1.36+
- [Test Deliverables](#test-deliverables) — PRs, test reports, and artifacts
- [Test Tasks](#test-tasks) — Execution and validation work
- [Pass/Fail Criteria](#passfail-criteria) — Exit criteria for testing completion
- [Risks](#risks) — Known blockers and unknowns

## References

| Type | Link |
|------|------|
| Testing Epic | [OCPKUEUE-724](https://redhat.atlassian.net/browse/OCPKUEUE-724) |
| CI Integration Story | [OCPKUEUE-847](https://redhat.atlassian.net/browse/OCPKUEUE-847) — Enable upstream DRA Consumable Capacity e2e suite in downstream CI; runner support implemented in [#2666](https://github.com/openshift/kueue-operator/pull/2666) |
| Kubernetes KEP | [KEP-5075: DRA Consumable Capacity](https://github.com/kubernetes/enhancements/tree/master/keps/sig-scheduling/5075-dra-consumable-capacity) |
| Upstream Kueue docs | [Counter-based vs Capacity-based Quota](https://github.com/kubernetes-sigs/kueue/blob/main/site/content/en/docs/concepts/dynamic_resource_allocation.md#counter-based-vs-capacity-based-quota) |
| Upstream Kueue tests | [PR #13274](https://github.com/kubernetes-sigs/kueue/pull/13274) (consumable capacity quota accounting) |
| Upstream Kueue implementation | [PR #13152](https://github.com/kubernetes-sigs/kueue/pull/13152) |
| Downstream operator tests | [#2546](https://github.com/openshift/kueue-operator/pull/2546) (CRD, config rendering, controller unit tests); [#2687](https://github.com/openshift/kueue-operator/pull/2687) (DE1, DE2, DE9); [#2690](https://github.com/openshift/kueue-operator/pull/2690) (DE3–DE8); [#3229](https://github.com/openshift/kueue-operator/pull/3229) (one DeviceClass mapped to several Capacity dimensions: DU7–DU8, DC9–DC10, DE10–DE11) |
| Partitionable Devices reference | [PR #2069](https://github.com/openshift/kueue-operator/pull/2069) (operator integration) |
| **Bugs** | [#14846](https://github.com/kubernetes-sigs/kueue/issues/14846) (closed by [#14951](https://github.com/kubernetes-sigs/kueue/pull/14951)) — `validateQualifiedName` silently accepted multi-slash capacity names (e.g. `a/b/c`); covered by upstream C3 |

## Introduction

**Consumable Capacity** enables Kueue to enforce quotas on fractional DRA (Dynamic Resource Allocation) device capacity. Previously, Kueue could only track whole-device allocations through the Counter source (Partitionable Devices). With Consumable Capacity, operators can define quota limits per device dimension (e.g., GPU memory, compute units), and Kueue tracks how much capacity each workload consumes, admitting or queueing requests based on available quota. This enables multiple workloads to share fractional portions of the same device—for example, two jobs each using half of a GPU's memory—rather than reserving entire devices.

**How it works:** Consumable Capacity operates across four layers. First, a DRA driver publishes the total capacity available on each device (such as GPU memory or compute units) along with rules for how workloads can request and consume that capacity. Second, users define their capacity needs in ResourceClaimTemplates, specifying how much of each device dimension their workload requires. Third, the Kueue Configuration maps device capacity dimensions to quota resource names, defining which devices contribute to which quota pools. Finally, the ClusterQueue sets the total quota budget—the maximum capacity that can be consumed across all workloads. When a workload requests capacity, Kueue calculates how much it will consume, checks whether quota is available, and either admits the workload (charging its usage against the quota) or queues it until capacity is freed. Multiple workloads can share the same device's capacity pool, with each consuming only what they requested—this is fractional sharing.

**Relationship to Partitionable Devices:** Both features use the same "charge a measured quantity, not a device count" principle. Partitionable Devices answers "how much of a *statically-sliced* device (MIG partition) does this workload use?" by reading counters. Consumable Capacity answers "how much of a *dynamically-shared* device does this workload use?" by reading device capacity—supporting time-slicing and MPS sharing where device capacity is advertised as fractional dimensions instead of partitions.

**RHBoK Version:** 1.5 (ships upstream Kueue 0.19; requires Kubernetes 1.36+ / OCP 4.23+)

**Feature gates:**
- Kubernetes `DRAConsumableCapacity` — beta, default-on at Kubernetes 1.36 (the DRA beta graduation).
- Kueue `KueueDRAIntegrationConsumableCapacity` — alpha, default-off in Kueue 0.19.0 and main. The operator enables it only when a Capacity source is configured and the cluster dependency is available.

**Supported OCP Versions:** 4.23+ and 5.0+ once both carry Kubernetes 1.36+ | **Unsupported:** 4.22 and earlier (Kubernetes 1.35 and below)

**What Changed:** Kueue now tracks *fractional* capacity usage per dimension (not just whole devices), enforces quota exhaustion/preemption/borrowing per dimension, and exposes capacity metrics alongside traditional resource metrics.

## Test Strategy

**Upstream owns quota semantics.** Upstream Kueue tests (Unit/CEL/Integration) validate charge calculation, quota enforcement, and generic behaviors once—no downstream duplication.

**Downstream owns operator wiring.** Downstream tests validate CRD shapes, config rendering, feature-gate auto-enable, and operator lifecycle—operator-specific concerns only.

**E2E validates both through CI integration.** The downstream runner supports upstream's 7 E2E tests (`test/e2e/dra/capacity`) through the OpenShift operator path via [#2666](https://github.com/openshift/kueue-operator/pull/2666), which configures the Capacity mapping before the suite and restores default DRA mappings afterward. Recurring downstream periodic Prow execution is configured and stable execution has been validated as part of [OCPKUEUE-847](https://redhat.atlassian.net/browse/OCPKUEUE-847).

**Strategy:** Single comprehensive test suite across layers; no duplicate efforts; full end-to-end coverage through both upstream (KIND) and downstream (OCP) CI.

### Upstream Kueue (`kubernetes-sigs/kueue`)

Upstream tests comprehensively validate **generic Kueue scheduling and quota semantics** across the full test pyramid:

**Unit Tests (U1–U3):** Charge calculation, rounding logic, and heterogeneous device handling
**CEL Validation (C1–C9):** Configuration validation for capacity sources and feature-gate dependencies
**Integration Tests (I1–I13):** Quota enforcement, rounding (ValidValues/ValidRange), multiply-charge-by-count, device fallbacks, dynamic device arrival, heterogeneous devices
**E2E Tests (E1–E7):** Full-stack end-to-end on KIND: admission, defaults, rounding, multi-device, quota exhaustion, shared capacity, missing dimensions
**Optional Phase 2 (OPT1–OPT3):** Highest-value deferred semantics and observability scenarios

**PR Status:** [#13274](https://github.com/kubernetes-sigs/kueue/pull/13274) (tests) and [#13152](https://github.com/kubernetes-sigs/kueue/pull/13152) (implementation) merged

### Downstream Operator (`openshift/kueue-operator`)

Downstream tests validate **operator-specific and OpenShift-specific wiring**:

**Unit Tests (DU1–DU8):** Config rendering for single and multiple Capacity mappings, several Capacity dimensions of one DeviceClass, feature-gate wiring across mappings, Counter compatibility, source detection, Capacity source filtering when its gate is disabled, and the device-class trim that keeps the rendered config valid
**CEL Validation (DC1–DC10):** Downstream API rejects malformed Capacity source configurations and overlapping DeviceClass mappings before rendering, and accepts several Capacity dimensions of one DeviceClass
**Controller Unit Tests (DI1–DI2):** Dependency/version detection and missing-dependency reporting
**E2E / Manual Tests (DE1–DE11):** Operator-managed install, live ConfigMap verification, workload charging, count multiplication, inadmissibility, sharing, quota exhaustion, runtime update, unsupported-version handling, unrequested-dimension default charging, and single-dimension exhaustion
**Optional Phase 2 (DOPT1–DOPT4):** Lower-priority lifecycle, metrics, and upgrade coverage
**E2E via Upstream Leverage (upstream E1–E7):** Upstream `test/e2e/dra/capacity` runs in downstream periodic Prow jobs with stable execution validated (OCPKUEUE-847), proving operator-managed Kueue passes the same quota/admission/sharing tests on OCP

**PR Status:** [#2546](https://github.com/openshift/kueue-operator/pull/2546) implements downstream unit/CEL/controller tests. [#2687](https://github.com/openshift/kueue-operator/pull/2687) implements DE1, DE2, and DE9; [#2690](https://github.com/openshift/kueue-operator/pull/2690) implements DE3–DE8; [#3229](https://github.com/openshift/kueue-operator/pull/3229) adds DU7–DU8, DC9–DC10 and DE10–DE11 for multi-dimension Capacity mappings. [#2666](https://github.com/openshift/kueue-operator/pull/2666) enables the upstream capacity suite in the downstream runner; recurring downstream periodic Prow execution is configured and stable execution has been validated as part of OCPKUEUE-847.

---

## Test Scope

### Upstream Tests (Kueue 0.19)

#### Unit Tests (Charge Calculation)

[PR #13274](https://github.com/kubernetes-sigs/kueue/pull/13274) — `pkg/dra/capacity_test.go`

| ID | Test | What It Validates |
|----|------|-------------------|
| U1 | TestRoundToValidValues | Rounding to discrete ValidValues set (e.g., 15Gi request → 16Gi valid value) |
| U2 | TestRoundToValidRange | Rounding to ValidRange with step (e.g., 15500Mi request → 16Gi with step=1Gi) |
| U3 | TestComputeCapacityCharge | Heterogeneous devices with different RequestPolicy; charge uses max across devices |

#### CEL Validation Tests

[PR #13274](https://github.com/kubernetes-sigs/kueue/pull/13274) — `pkg/config/validation_test.go` (capacity sources)

| ID | Test Case | What It Validates |
|----|-----------|-------------------|
| C1 | valid capacity source | Capacity source with bare dimension name accepted |
| C2 | valid capacity source with qualified name | Capacity source with driver-qualified name (gpu.example.com/memory) accepted |
| C3 | capacity source with malformed qualified name (more than one slash) | Rejects invalid names with multiple slashes (e.g., `a/b/c`) |
| C4 | capacity source with identifier containing hyphens | Rejects identifier with hyphens (e.g., `gpu.example.com/gpu-memory`; hyphens only allowed in subdomain) |
| C5 | capacity source with identifier containing dots | Rejects identifier with dots (e.g., `gpu.example.com/gpu.memory`; dots only allowed in subdomain) |
| C6 | capacity source with identifier starting with digit | Rejects identifier starting with digit (e.g., `gpu.example.com/123memory`; must start with letter or `_`) |
| C7 | capacity source with invalid DNS subdomain (ends with hyphen) | Rejects malformed subdomain (e.g., `gpu-.example.com/memory`; subdomain can't end with hyphen) |
| C8 | capacity source with CC gate disabled | Rejects Capacity source when feature gate is off |
| C9 | multiple capacity sources (multi-dimension) | Accepts multiple capacity dimensions per DeviceClass |

#### Integration Tests (Quota Semantics)

[PR #13274](https://github.com/kubernetes-sigs/kueue/pull/13274) — `test/integration/singlecluster/controller/dra/dra_cc_test.go`

| ID | Test | What It Validates |
|----|------|-------------------|
| I1 | Should charge explicit capacity request | Charge calculation correctly uses workload's capacity.requests |
| I2 | Should default to max capacity value when no request specified | Falls back to Capacity.Value when capacity.requests omitted and no RequestPolicy.Default is set |
| I3 | Should default to RequestPolicy.Default when no request specified | Falls back to RequestPolicy.Default when capacity.requests omitted and RequestPolicy.Default is set |
| I4 | Should round up capacity request to ValidValues | Rounding logic correctly rounds request to smallest valid value in ValidValues set |
| I5 | Should round up capacity request to ValidRange with step | Rounding logic correctly rounds request to Min + n×Step per ValidRange policy |
| I6 | Should multiply capacity charge by request count | Charge calculation correctly multiplies per-device charge by device request count |
| I7 | Should mark workload inadmissible when request exceeds ValidValues | Quota enforcement blocks oversized requests |
| I8 | Should mark workload inadmissible when no devices have capacity dimension | Quota enforcement handles missing dimension gracefully |
| I9 | Should skip device-count charge when capacity sources configured | Backward compatibility: device-count not charged when capacity source active |
| I10 | Should requeue inadmissible workload when ResourceSlice appears | Supports dynamic device arrival (e.g., hot-add GPUs) |
| I11 | Should use max Default across devices with heterogeneous Defaults | Multiple devices with different policies; uses maximum Default |
| I12 | Should mark inadmissible without retry when all policies reject request | Handles edge case where no policy accepts request |
| I13 | Should use max capacity across multiple devices | Charge calculation handles device heterogeneity correctly |

#### E2E Tests (Full Stack)

[PR #13274](https://github.com/kubernetes-sigs/kueue/pull/13274) — `test/e2e/dra/capacity/dra_test.go`

| ID | Test | What It Validates |
|----|------|-------------------|
| E1 | Should admit workload with explicit capacity request | End-to-end quota charging from workload to ClusterQueue |
| E2 | Should default to full device capacity when no request specified | Full stack: default charge calculation end-to-end |
| E3 | Should round up capacity request to ValidRange step | Full stack: rounding applied correctly end-to-end |
| E4 | Should multiply capacity charge by request count | Full stack: multi-device charge multiplication end-to-end |
| E5 | Should not admit workload when capacity charge exceeds quota | Quota exhaustion blocks admission at full stack |
| E6 | Should admit multiple workloads sharing capacity quota | Multiple workloads share capacity; quota tracking accurate |
| E7 | Should mark workload inadmissible when capacity dimension has no matching devices | Handles missing dimension gracefully at full stack |

---

### Downstream Tests (Operator)

Downstream testing focuses on the operator-owned layers: CRD/API validation, CR-to-ConfigMap rendering, feature-gate/dependency wiring, and a small OpenShift smoke path. Upstream owns the detailed scheduler/quota semantics.

The same e2e suite is invoked on each versioned Prow job (4.18–5.0). Specs `Skip` when the cluster cannot support them. Unit, CEL, and controller unit tests are not part of those jobs.

| OCP version | Kubernetes | DRA APIs | E2E specs |
|-------------|------------|----------|-----------|
| 4.18–4.20 | 1.31–1.33 | absent | **DE9** asserts the DRA missing-dependency message; DE1–DE8 and DE10–DE11 `Skip` |
| 4.21–4.22 | 1.34–1.35 | present | **DE9** asserts the Consumable Capacity missing-dependency message; DE1–DE8 and DE10–DE11 `Skip` |
| 4.23, 5.0+ | 1.36+ | present | **DE1–DE8, DE10–DE11**; DE9 `Skip` |

#### Unit Tests (Operator Logic / Config Rendering)

Locations:
- `pkg/configmap/configmap_test.go`
- `pkg/apis/kueueoperator/v1/dra_sources_test.go`

| ID | Scenario | What It Validates | Status |
|----|----------|-------------------|--------|
| DU1 | Capacity source renders into `kueue-manager-config` | Downstream `type: Capacity` renders to upstream Kueue Configuration `deviceClassMappings[].sources[].capacity` with nested `name`, `driver`, and `deviceSelector.cel.expression` | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DU2 | Capacity source enables only the consumable-capacity feature gate | `KueueDRAIntegrationConsumableCapacity` is emitted when a Capacity source is configured and the dependency is available, including when the first mapping has no sources and only a later mapping contains a Capacity source | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546); later-mapping detection covered in [#2794](https://github.com/openshift/kueue-operator/pull/2794) |
| DU3 | Counter source path remains independent | Existing Partitionable Devices `type: Counter` rendering and `KueueDRAIntegrationPartitionableDevices` behavior are unchanged | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DU4 | Generic DRA source detection helper distinguishes source types | `HasSourceOfType(resources, sourceType)` returns true only when a source matching the requested Capacity or Counter type is configured | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DU5 | Capacity source skipped when gate is disabled | When `draConsumableCapacityEnabled` is false, a configured Capacity source is not rendered into the ConfigMap, preventing upstream from rejecting the ungated source | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DU6 | Multiple mappings, each with one Capacity source | Two mappings on distinct device classes (`gpu.memory` / `memory` and `gpu.compute` / `compute`), each with one Capacity source, render with their names, drivers, and CEL selectors intact and in order; the consumable-capacity feature gate is enabled | Implemented in [#2794](https://github.com/openshift/kueue-operator/pull/2794) ([OCPKUEUE-891](https://redhat.atlassian.net/browse/OCPKUEUE-891)) |
| DU7 | One DeviceClass mapped to several Capacity dimensions | One device class in two mappings, each with its own Capacity source name (`gpu.memory` / `memory`, `gpu.compute` / `compute`), renders both mappings with their dimension names, drivers, and CEL selectors intact | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |
| DU8 | Shared DeviceClass trimmed when the consumable-capacity gate is disabled | With `draConsumableCapacityEnabled=false` the Capacity sources are dropped, so the first mapping keeps the shared device class and a later mapping keeps only its not-yet-rendered device classes; a mapping left with none is dropped. Prevents two device-count mappings covering one DeviceClass, which Kueue rejects | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |

#### CEL / CRD Validation Tests

Location:
- `test/envtest/consumablecapacity/kueue_cc_cel_test.go`

| ID | Scenario | What It Validates | Status |
|----|----------|-------------------|--------|
| DC1 | Valid Capacity source accepted | Generated CRD accepts `sources[].type: Capacity` with `capacity.name`, `capacity.driver`, and CEL `deviceSelector` | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC2 | Mapping without sources remains accepted | Backward compatibility for existing `deviceClassMappings` without explicit `sources` | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC3 | Invalid source type rejected | Source type values outside `Counter` and `Capacity` are rejected | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC4 | Capacity/Counter union rules enforced | `type: Capacity` requires `capacity` and forbids `counter`; `type: Counter` requires `counter` and forbids `capacity` | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC5 | Capacity required fields and names validated | Empty `capacity.name`, invalid qualified dimension names, and invalid `capacity.driver` values are rejected | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC6 | Device selector validation enforced | Invalid `deviceSelector.type` and empty CEL expression are rejected | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DC7 | Single source per mapping enforced | `MaxItems=1` is a deliberate limitation ([#2546](https://github.com/openshift/kueue-operator/pull/2546) API godoc, [KEP-2941](https://github.com/kubernetes-sigs/kueue/blob/main/keps/2941-DRA/README.md)). Multi-dimensional quota is expressed as one mapping per dimension, not as several sources inside one mapping; a second source on the same mapping stays rejected. | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546); one-mapping-per-dimension documented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |
| DC8 | Mixed Counter + Capacity on one mapping rejected | `MaxItems=1` rejects a mapping that has both a Counter source and a Capacity source. Those use different `listMapKey=type` values, so this hits `MaxItems` rather than a duplicate map key. The error identifies the `sources` field and single-item limit. | Implemented in [#2794](https://github.com/openshift/kueue-operator/pull/2794) ([OCPKUEUE-875](https://redhat.atlassian.net/browse/OCPKUEUE-875)) |
| DC9 | One DeviceClass with distinct Capacity names accepted | Two mappings for one device class, each with its own Capacity source name, are accepted; this is the shape that lets one device class back two quota resources | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |
| DC10 | Duplicate dimensions and mixed-source overlaps rejected | A repeated Capacity source name, two overlapping mappings without sources, and a Counter mapping split from a Capacity mapping for the same device class are rejected with the distinct-Capacity-source-name message | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |

#### Controller Unit Tests

Location:
- `pkg/operator/target_config_reconciler_test.go`

These are `go test` helpers with no cluster. DI1 fakes a Kubernetes minor; DI2 passes an on/off boolean. OCP version bands are e2e-only (DE9).

| ID | Scenario | What It Validates | Status |
|----|----------|-------------------|--------|
| DI1 | Kubernetes minor-version / dependency detection works | Kubernetes 1.36+ is treated as supporting default-on DRAConsumableCapacity; unsupported or unparseable versions fail closed | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |
| DI2 | Capacity-only missing-dependency helper | When the Consumable Capacity gate is off, a Capacity source produces the CC missing-dependency string (`OCP 4.23+`). Counter-only and no-source configs do not. Does not cover OCP version bands (see DE9). | Implemented in [#2546](https://github.com/openshift/kueue-operator/pull/2546) |

#### E2E / Manual Tests (OpenShift Operator Path)

Location:
- `test/e2e/e2e_dra_consumable_capacity_test.go`

E2E scenarios (DE1–DE9) are implemented in [#2687](https://github.com/openshift/kueue-operator/pull/2687) and [#2690](https://github.com/openshift/kueue-operator/pull/2690); DE10–DE11 in [#3229](https://github.com/openshift/kueue-operator/pull/3229). The versioned Prow jobs run the same suite; specs `Skip` per the version matrix above.

| ID | Scenario | What It Validates | Status |
|----|----------|-------------------|--------|
| DE1 | Operator-managed install with Capacity source | PR operator image installs on OpenShift, accepts a Kueue CR with `type: Capacity`, and renders the expected operand ConfigMap | Implemented in [#2687](https://github.com/openshift/kueue-operator/pull/2687) |
| DE2 | Feature gate active in live operand config | Rendered `kueue-manager-config` contains `KueueDRAIntegrationConsumableCapacity: true` and the operand starts successfully | Implemented in [#2687](https://github.com/openshift/kueue-operator/pull/2687) |
| DE3 | Explicit capacity request Job admitted and charged | `dra-example-driver` publishes capacity, Job requests `memory: 20Gi`, Workload is admitted, and `resourceUsage["gpu.memory"] == 20Gi` | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE4 | Capacity request count multiplication | ResourceClaimTemplate uses `count: 2` with `memory: 20Gi`; Workload is admitted and charged `gpu.memory=40Gi` | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE5 | No matching capacity dimension or selector is inadmissible | Workload with a non-matching capacity dimension or device selector gets `QuotaReserved=False` and reports insufficient matching devices | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE6 | Multiple workloads share consumable capacity | ClusterQueue quota is `gpu.memory=40Gi`; two Jobs each request `memory: 20Gi`; both admit, reservation reaches `gpu.memory=40Gi`, and a third Job remains pending with `QuotaReserved=False` and an insufficient unused quota message | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE7 | Capacity quota exhaustion blocks admission | ClusterQueue quota is lower than the computed capacity charge; workload remains pending with `QuotaReserved=False` and an insufficient-quota message | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE8 | Runtime CR update adding Capacity rolls controller | Adding Capacity config to an existing Kueue CR refreshes the ConfigMap and recovers controller readiness | Implemented in [#2690](https://github.com/openshift/kueue-operator/pull/2690) |
| DE9 | Unsupported cluster reports missing dependency without crashlooping the operand | Apply a Capacity source. Operator reports `Degraded=True`, `Reason=MissingDependencies`. The condition message contains the band-specific string below. `kueue-controller-manager` stays Available (not CrashLoopBackOff). Skip on 4.23/5.0+. | Implemented in [#2687](https://github.com/openshift/kueue-operator/pull/2687) |
| DE10 | Unrequested dimension charged at the device RequestPolicy default | With one device class mapped to `gpu.memory` and `gpu.compute`, a ResourceClaimTemplate that requests only `memory: 20Gi` is admitted and charged `gpu.memory=20Gi` plus `gpu.compute` at the value the driver publishes as the request-policy default (100); both ClusterQueue reservations match | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |
| DE11 | One exhausted dimension keeps the workload pending | ClusterQueue quotes `gpu.compute` at the device default; the first Job consumes all of it, a second Job needs compute while `gpu.memory` still has room and stays pending with an insufficient-quota message naming `gpu.compute`; deleting the first Job admits the second with both dimensions charged | Implemented in [#3229](https://github.com/openshift/kueue-operator/pull/3229) |

DE9 expected `Degraded` message substrings (from [#2546](https://github.com/openshift/kueue-operator/pull/2546)):

- **4.18–4.20** (DRA APIs absent): `DRA (Dynamic Resource Allocation) requires Kubernetes 1.34+ (OCP 4.21+)`. Do not accept the Consumable Capacity string as a substitute.
- **4.21–4.22** (DRA APIs present, CC not default-on): `DRA Consumable Capacity requires Kubernetes 1.36+ (OCP 4.23+) and the DRAConsumableCapacity feature gate to be enabled`.

The operator wraps those strings as `Please install the following on your cluster: <dependency>`. Assert `Reason=MissingDependencies` and that the wrapped message contains the substring for the band.

---

## Out of Scope

### Intentionally Excluded Scenarios

| Scenario | Reason |
|----------|--------|
| Exhaustive invalid field combinations | Covered by downstream Capacity source validation (DC1–DC10); CEL schema catches most invalid states |
| Boundary variant: single request > available quota | Covered by upstream integration I7 and e2e E5 |
| Capacity increase unblocking pending workloads | Lower priority; adjacent dynamic-device arrival and requeue behavior is covered by upstream I10 |
| Mixed whole-device DRA + consumable capacity in single workload | Lower priority; Counter backward compatibility (downstream DU3) is higher value |
| Multiple capacity sources per mapping (several dimensions inside one mapping) | Blocked by the `MaxItems=1` limit documented in DC7 / KEP-2941; Counter + Capacity on one mapping is also impossible under that limit. Multi-dimensional quota itself is supported as one mapping per dimension (DC9–DC10, DU7–DU8, DE10–DE11) |
| Downstream e2e matrix: borrowing/preemption/fairsharing | These are generic upstream Kueue semantics; consumable-capacity borrowing is deferred as upstream OPT1, with no downstream duplication planned |
| Downstream e2e: exhaustion and capacity release | Covered upstream (integration/e2e quota tests); downstream smoke test (DE3) is sufficient |
| Full uninstall/reinstall cleanup with Capacity CRs | Too broad unless upgrade testing uncovers resource leaks; defer to manual ops |
| ConfigMap update timeout regression guard | Add only if this issue appears for Consumable Capacity; monitor during E2E |
| Generated CRD schema regressions | Covered by downstream CEL/API validation (DC1–DC10); upstream OpenAPI schema testing handles schema specifics |

---

## Target Environments

- **Disconnected**
- **FIPS**
- **ARCH:** x86_64, ARM
- **OCP Versions:** Happy path (DE1–DE8, DE10–DE11) on 4.23+ and 5.0+ once both carry Kubernetes 1.36+. Fail-closed (DE9) on 4.18–4.22, with different expected messages for 4.18–4.20 vs 4.21–4.22.
- **Hypershift:** HCP

---

## Test Deliverables

### Upstream (Kueue) Deliverables

- **PR #13274** (or successor) — Integration tests for quota charging, exhaustion, release, preemption, and coexistence
- **Upstream CI (Prow)** — The upstream capacity e2e suite runs in downstream periodic Prow jobs with stable execution validated

### Downstream (Operator) Deliverables

- **PR #2546** (or successor) — Unit tests, CEL/envtest API validation, and controller unit tests for config rendering, feature-gate wiring, and dependency handling
- **E2E tests automated** — DE1, DE2, and DE9 in [#2687](https://github.com/openshift/kueue-operator/pull/2687); DE3–DE8 in [#2690](https://github.com/openshift/kueue-operator/pull/2690)
- **Upstream capacity suite runner support** — config setup and restoration in [#2666](https://github.com/openshift/kueue-operator/pull/2666)
- **Downstream PRs with e2e tests in kueue-operator (Prow CI)**
- **Test report with information for the Docs team**

---

## Test Tasks

- [x] **Test plan creation and review** — finalize scope, upstream/downstream ownership, and deferred optional scenarios.
- [x] **Implement downstream unit test suite** — one story covering config rendering, feature-gate wiring, Counter compatibility, source detection, CEL/envtest validation, and controller dependency handling.
- [x] **Automate downstream e2e tests** — DE1–DE11 implemented in `test/e2e/e2e_dra_consumable_capacity_test.go`.
- [ ] **Remediate testing defects** — fix issues found during manual validation, e2e automation, or CI runs.
- [x] **Automate and validate recurring Prow CI executions** — runner support and downstream periodic Prow jobs are configured; stable execution of the upstream DRA capacity e2e suite has been validated.
- [ ] **Write technical documentation and code examples** — provide setup/configuration examples and test results input for the Docs team.

---

## Pass/Fail Criteria

- No critical or major defects remain open for the operator API, ConfigMap rendering, dependency handling, or downstream e2e automation.
- Unit, CEL/envtest, and controller unit tests introduced in [#2546](https://github.com/openshift/kueue-operator/pull/2546) pass consistently.
- A valid Capacity source is accepted by the downstream CRD, and invalid source type, union, required-field, and selector configurations are rejected.
- The operator renders `type: Capacity` to the expected upstream Kueue Configuration `deviceClassMappings[].sources[].capacity` shape and enables `KueueDRAIntegrationConsumableCapacity` only when the cluster dependency is available.
- Existing Counter/Partitionable Devices configuration and feature-gate behavior continue to work after Capacity support is added.
- On unsupported clusters, DE9 reports `Degraded=True`, `Reason=MissingDependencies`, with `DRA (Dynamic Resource Allocation) requires Kubernetes 1.34+ (OCP 4.21+)` on 4.18–4.20 or `DRA Consumable Capacity requires Kubernetes 1.36+ (OCP 4.23+) and the DRAConsumableCapacity feature gate to be enabled` on 4.21–4.22, and `kueue-controller-manager` stays Available (does not CrashLoopBackOff from ungated capacity config). **Note:** This requires [#2546](https://github.com/openshift/kueue-operator/pull/2546) to skip rendering capacity sources when the required feature gate cannot be enabled, preventing upstream Kueue from rejecting the configuration.
- Downstream e2e scenarios DE1–DE11 are tracked in JIRA, implemented, and passing in downstream CI on their applicable OCP version bands (DE1–DE8 and DE10–DE11 on 4.23+/5.0+; DE9 on 4.18–4.22).
- The upstream DRA capacity e2e suite (E1–E7 from `test/e2e/dra/capacity`) runs successfully in downstream CI as a recurring periodic Prow job, validating that operator-managed Kueue passes the same quota and admission tests as upstream.
- Supporting test results and configuration examples are available for the Docs team.

---

## Risks

1. **DRA scheduler plugin availability** — Tests require functional DRA scheduler; mock drivers are available but may not fully simulate production behavior.

---

## Appendix: References to Deferred Scenarios

### Deferred Upstream Scenarios (Phase 2)

**Optional Tests (OPT1–OPT3):**

| ID | Scenario | Estimated Effort | Value | Why Deferred |
|----|----------|------------------|-------|--------------|
| OPT1 | Borrowing consumable capacity across cohorts | Medium | High | Highest-value quota semantics; defer to phase 2 or bundle with hierarchical cohorts coverage |
| OPT2 | Workload status/events show insufficient capacity clearly | Medium | Medium | UX/support debugging; pending workloads should explain capacity exhaustion clearly |
| OPT3 | Metrics expose capacity reservation/usage | Medium | Medium | Observability/support; tracked separately from quota enforcement |

### Deferred Downstream Scenarios (Phase 2)

| ID | Scenario | Estimated Effort | Value | Why Deferred | Status |
|----|----------|------------------|-------|--------------|--------|
| DOPT1 | Runtime CR update removing Capacity config triggers cleanup | Medium | Medium | Important lifecycle but lower priority than initial enable | Still needs implementation |
| DOPT2 | Downstream TLS metrics exposes capacity metrics via OpenShift auth | Medium | Medium | Observability for operators; important but not blocking | Still needs implementation |
| DOPT3 | Upgrade from non-Capacity version preserves Counter config | Medium | High | Backward compatibility; can be validated post-GA | Still needs implementation |
| DOPT4 | Upgrade, then enable Capacity; config renders + operand starts | Medium | High | Phased adoption scenario; lower immediate priority | Still needs implementation |
