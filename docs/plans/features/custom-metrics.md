# Test Plan for Custom Metric Labels

**Plan Status:** Draft
**Feature:** TBD — no OCPSTRAT feature link is recorded on the epic
**Testing Epic:** [OCPKUEUE-961](https://redhat.atlassian.net/browse/OCPKUEUE-961) — Graduate custom metrics label to beta
**Test Plan Story:** [OCPKUEUE-966](https://redhat.atlassian.net/browse/OCPKUEUE-966) — Evaluate expanding e2e coverage on the Operator

## Overview

- [References](#references) — KEPs, JIRA tickets, docs, and known bugs
- [Introduction](#introduction) — What custom metric labels are and what changed for beta
- [Test Strategy](#test-strategy) — Upstream vs downstream approach
- [Test Scope](#test-scope) — Upstream and downstream scenarios
- [Out of Scope](#out-of-scope) — What we're not testing and why
- [Target Environments](#target-environments) — OCP versions, architectures, FIPS, disconnected, Hypershift
- [Test Deliverables](#test-deliverables) — PRs and test reports we produce
- [Test Tasks](#test-tasks) — Work breakdown
- [Pass/Fail Criteria](#passfail-criteria) — Exit criteria
- [Risks](#risks) — Blockers and unknowns

## References

| Type | Link |
|------|------|
| Testing Epic | [OCPKUEUE-961](https://redhat.atlassian.net/browse/OCPKUEUE-961) — Graduate custom metrics label to beta (children 962–966) |
| Test plan story | [OCPKUEUE-966](https://redhat.atlassian.net/browse/OCPKUEUE-966) — Evaluate expanding e2e coverage on the Operator |
| KEP | [KEP-7066: Custom Metadata Labels for Kueue Metrics](https://github.com/kubernetes-sigs/kueue/tree/main/keps/7066-custom-metric-labels) (beta criteria and test plan sections are authoritative for scope) |
| Upstream beta tracking issue | [kubernetes-sigs/kueue#17837](https://github.com/kubernetes-sigs/kueue/issues/17837) — closed; every beta criterion checked off |
| Upstream graduation PR | [kubernetes-sigs/kueue#18706](https://github.com/kubernetes-sigs/kueue/pull/18706) — gate default-on at 0.21 + `kep.yaml` beta (this is the commit the operator pins: `79b7321a`) |
| Upstream KEP update PR | [kubernetes-sigs/kueue#18467](https://github.com/kubernetes-sigs/kueue/pull/18467) — beta decision on tracking Workload label value combinations |
| Upstream docs | https://kueue.sigs.k8s.io/docs/tasks/manage/observability/configure_custom_metric_labels/ |
| Downstream docs | TBD — no downstream document other than this plan mentions `customLabels` today |
| Bugs (upstream, Workload kind) | [#19174](https://github.com/kubernetes-sigs/kueue/issues/19174) — `kueue_pending_workloads` double-counts ConcurrentAdmission variants with Workload custom labels (open); [#14186](https://github.com/kubernetes-sigs/kueue/issues/14186) — cohort admitted-active metric missing Workload label support (open enhancement) |
| Bugs (downstream) | None known in OCPBUGS for this feature |

## Introduction

Custom metric labels let a cluster administrator promote selected Kubernetes labels or annotations from `ClusterQueue`, `LocalQueue`, `Cohort` and `Workload` objects into Prometheus metric labels, so queue metrics can be aggregated by team, cost center or org unit without PromQL joins. The feature gate is `CustomMetricLabels`, the config field is `metrics.customLabels`, and the emitted label name is always `custom_<name>`. In RHBoK the configuration is exposed on the singleton `Kueue` CR at `spec.config.controllerManager.metrics.customLabels`, where each entry has a `name`, a `sourceKind` and a `sourceKey` union (`sourceType: Label|Annotation` plus the matching `label`/`annotation` key).

Upstream the feature was alpha since Kueue 0.17 (gate default off). Beta in Kueue 0.21 flips the gate default on and records the beta decisions in KEP-7066: Workload label values are bounded by `trackedValues` (1–12 values, max 2 Workload labels) with `kueue.x-k8s.io/_UNTRACKED_VALUE_` as sentinel for anything outside the list; on relabel, gauges are always cleared and rebuilt for the new value, while counters/histograms keep their recorded values only when every label of that source kind has `trackedValues`. Beta also adds `kueue_local_queue_workload_creation_latency_seconds`. All of that is operand behavior.

Downstream, 1.5 shipped the feature as alpha with the operator injecting `featureGates: {CustomMetricLabels: true}` whenever `customLabels` were configured; [PR #3070](https://github.com/openshift/kueue-operator/pull/3070) removed that injection so 1.6 relies on the beta default. The current CRD exposes only `Cohort`, `LocalQueue` and `ClusterQueue`, has no `trackedValues` field, and caps `customLabels` at 18 entries. This plan assumes the 1.6 CRD will be extended with `sourceKind: Workload`, `trackedValues`, and a 20-entry total (upstream parity), and proposes the downstream tests for that surface.

## Test Strategy

The approach is to **leverage the upstream tests and add only the downstream tests that the operator layer requires**. Upstream owns the label semantics (operand code); downstream owns the operator wiring — CRD validation, CR→ConfigMap rendering, operand activation, and the TLS metrics endpoint that OpenShift scrapes.

**Upstream — what already exists** at the operator's pinned revision `79b7321a` (Kueue 0.21):

- **Unit (15 test functions plus 24 validation cases):** label-name construction and value resolution, the `trackedValues` allow-list and `_UNTRACKED_VALUE_`, config validation (name and key formats, per-kind and total limits, `trackedValues` rules), and stored label-value cleanup.
- **Integration (40 specs, 15 of them Workload-related, 6 on retention):** dimensions on ClusterQueue/LocalQueue/Cohort/Workload metrics, label vs annotation sources, empty values, gate-off behaviour, counter/histogram retention under `trackedValues`, gauge resync and stale-series cleanup, preemption, cohort metrics and deletion cleanup.
- **E2E (3 specs):** Workload label/annotation copy for a single pod and a pod group, plus the annotation-mismatch negative — they assert the Workload object, not the metrics endpoint.

Only the e2e layer is partially reused downstream: the `test-e2e-upstream-*` jobs run `singlecluster` + `certmanager` with label filters (~66 specs per OCP version). The upstream unit and integration suites have no downstream runner (there is no `test-integration` target or CI job), and the custom-metrics e2e lives in `sequential`, which is not enabled — see the E1 note in Test Scope. That is why the Workload/`trackedValues` behavior still needs a downstream e2e (DE2) even though upstream asserts it in depth.

**Downstream — already implemented** by the feature team with the 1.5 API and the 1.6 gate change (3 tests):

- **Unit (1 case):** `customLabels` for ClusterQueue and LocalQueue render into the operand config (DU1).
- **CEL/envtest (10 specs):** CRD validation envelope for the currently supported fields (DC1).
- **E2E (1 spec):** ClusterQueue label and annotation, LocalQueue label and Cohort label exported through the operator's TLS metrics endpoint (DE1).

**Downstream — to be added** (proposed in this plan, 4 tests plus 1 optional):

- **Unit (2):** `Workload` entries with `trackedValues` render into the operand config (DU2); CRD limits equal the pinned operand's limits, static check (DU3).
- **CEL/envtest:** `trackedValues` required for Workload, 1–12 values, ≤16 for other kinds, no duplicates, ≤2 Workload labels; a mixed 20-entry config accepted and 21 rejected (DC2).
- **E2E (1 new, 1 extended):** tracked value passes through and an out-of-list value becomes `kueue.x-k8s.io/_UNTRACKED_VALUE_`, with no raw untracked series (DE2); Workload label and annotation sources, including the auto-copy without `labelKeysToCopy` (DE1 extension).
- **Optional:** metric and config continuity across an upgrade (DOPT1).

## Test Scope

### Upstream Tests

All upstream coverage below exists today at the operator's pinned revision `79b7321a` (Kueue `v0.21.0-rc.0+9`); it is shipped, not proposed.

**Unit** — `pkg/metrics/custom_labels_test.go`, `pkg/config/validation_test.go`:

*Where it runs:* `periodic-kueue-test-unit-shard-0-main` and `-shard-1-main` (two shards, `make test` with `-race -count 3`), every 12h.
TestGrid: https://testgrid.k8s.io/sig-scheduling-kueue#periodic-kueue-test-unit-shard-0-main and `#periodic-kueue-test-unit-shard-1-main`; coverage postsubmit tab `#post-kueue-test-unit-coverage-main`.
Presubmit: `pull-kueue-test-unit-shard-0-main` / `-shard-1-main`.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| U1 | Label-name construction and value resolution | `custom_` prefixing, label vs annotation sources, empty value for a missing label when no `trackedValues` are configured (with `trackedValues` the empty value is subject to the allow-list), `_UNTRACKED_VALUE_` for values outside `trackedValues` |
| U2 | Config validation of `customLabels` | Name regex, duplicates, mutually exclusive source keys, qualified-name keys, per-kind limits (6; 2 for Workload), total limit (20), `trackedValues` requirements (required + 1–12 for Workload, ≤16 otherwise, no duplicates) |

**Integration** — `test/integration/singlecluster/controller/core/custom_labels_test.go` (40 specs):

*Where it runs:* `periodic-kueue-test-integration-shard-{0..3}-main` plus `periodic-kueue-test-integration-multikueue-main`, every 12h.
TestGrid: https://testgrid.k8s.io/sig-scheduling-kueue#periodic-kueue-test-integration-shard-0-main and `-1-`, `-2-`, `-3-` on the same dashboard; MultiKueue tab `#periodic-kueue-test-integration-multikueue-main`.
Sharding is per package (`go list ./test/integration/singlecluster/...` → `index % 4`), so all 40 specs run together in whichever shard hosts `controller/core` (shard 3 as of 2026-12-03; the index shifts as packages are added).
Presubmit: `pull-kueue-test-integration-shard-{0..3}-main`.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| I1 | Values appear on CQ and LQ metrics | `custom_<name>` present on pending-workload and resource metrics; empty string when the source label/annotation is absent, or `kueue.x-k8s.io/_UNTRACKED_VALUE_` when that label has `trackedValues` that do not include the empty value |
| I2 | Source key variants | `sourceLabelKey` and `sourceAnnotationKey` both read correctly |
| I3 | Gate off / `LocalQueueMetrics` off | No custom dimensions when the gate is disabled; LQ metrics not registered when `LocalQueueMetrics` is off |
| I4 | Config-driven end-to-end | Labels configured through the `Configuration` object reach the metrics registry |
| I5 | Counter/histogram retention on relabel | Counters and histograms keep or drop old series depending on `trackedValues` (keep CQ / remove LQ, keep cohort, remove cohort, mixed) |
| I6 | Gauge resync and stale cleanup | `should resync LQ gauge metrics on label value change`, `should resync cohort gauge metrics on label value change`, `should clean up stale series on label value change`; relabeled CQ moves admitted-active series |
| I7 | Preemption | `PreemptedWorkloadsTotal` carries labels read from the preempting ClusterQueue |
| I8 | Cohort metrics | `CohortWeightedShare`, subtree quota and admitted-active series carry cohort labels; per-ancestor tracking |
| I9 | Workload source kind (15 specs) | Workload labels/annotations with `trackedValues`, `_UNTRACKED_VALUE_` mapping, pending/inadmissible/LQ pending/cohort subtree breakdowns, updates on workload relabel, decrement on delete |
| I10 | Deletion cleanup | Series and cached label values dropped when a CQ, LQ, Cohort or admitted workload is deleted |

**E2E** — `test/e2e/sequential/baseline/custom_metrics_test.go` (3 specs):

*Where it runs:* `periodic-kueue-test-e2e-sequential-baseline-shard-{0,1}-main`; the file is labeled `e2e.Shard0`, so shard 0.
TestGrid: https://testgrid.k8s.io/sig-scheduling-kueue#periodic-kueue-test-e2e-sequential-baseline-shard-0-main (`-shard-1-` for completeness).
Presubmit: `pull-kueue-test-e2e-sequential-baseline-shard-0-main`.
Note: this suite is *not* enabled downstream — it asserts the Workload object, not metrics, and enabling it would need folder/filter changes plus upstream patch maintenance.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| E1 | Pod label/annotation copy into the Workload | Single pod, pod group, and annotation-mismatch (no Workload created). Asserts the **Workload object**, not metrics, and needs `labelKeysToCopy`; not enabled downstream (see the note above). |

### Downstream Tests

Three layers, matching how the operator is actually tested. Status: *Implemented* = in the repo today (team-authored); *Proposed* = added by this plan; *Extended* = existing test gains scope.

#### Unit

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| DU1 | Implemented | ConfigMap rendering of `customLabels` | `pkg/configmap/configmap_test.go` case "custom metric labels" (line 91): a `LocalQueue` entry with `sourceAnnotationKey` and two `ClusterQueue` entries with `sourceLabelKey` render to `metrics.customLabels` with the right `sourceKind`, and no `CustomMetricLabels` gate is emitted. |
| DU2 | Proposed (add) | ConfigMap rendering of the new fields | Two cases: (a) a `Workload` label entry and a `Workload` annotation entry with `trackedValues: [platform]` render `sourceKind: Workload` plus the `trackedValues` list; (b) a `ClusterQueue` entry with `trackedValues: []` renders with no `trackedValues` key (`omitempty`). Empty `trackedValues` is not a valid `Workload` config — CEL requires 1–12 values. |
| DU3 | Proposed (add) | CRD limits equal the operand's limits | Static comparison, no cluster. Compares the limits of the `customLabels` list — 20 entries total, at most 6 per ClusterQueue/LocalQueue/Cohort and 2 per Workload — and the per-label value caps — 1–12 `trackedValues` for a Workload label, up to 16 for any other label — between `upstream/kueue/src/pkg/config/validation.go` and our CRD (`maxItems` plus the CEL rules). Fails if they differ, typically a submodule bump that changes a limit without updating the CRD. |

#### CEL / envtest (API layer)

There is no downstream Go integration suite; the API-level layer is the CEL envtest suite, executed by `go test ./test/envtest/...` in the `test` CI job.

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| DC1 | Implemented | CRD CEL envelope, current fields | `test/envtest/customlabels/kueue_customlabels_cel_test.go` (10 specs): 6-per-kind boundary for CQ and LQ, label+annotation mutual exclusion, missing source key, duplicate names, invalid name, invalid label/annotation keys, empty list. |
| DC2 | Implemented | CRD CEL for the new fields and limits | Cases: (a) `Workload` without `trackedValues`, or with `trackedValues: []`, rejected; (b) 13 values for Workload rejected and 17 values for ClusterQueue rejected; (c) duplicate values rejected; (d) 3 Workload entries rejected (max 2); (e) a mixed 20-entry config (6 ClusterQueue + 6 LocalQueue + 6 Cohort + 2 Workload, unique names) accepted, 21 entries rejected — the total cap cannot be violated in isolation because the per-kind caps sum to 20, so accept either the `maxItems` or the per-kind error; (f) baseline accepted — two Workload labels with `trackedValues` in the mixed 20-entry config, single-value Workload, 16-value ClusterQueue. Isolation: the helper sets `trackedValues` on Workload entries, and case (d) asserts the error does **not** contain `sourceKind Workload requires 1 to 12 trackedValues`. |

#### E2E

| ID | Status | Scenario | What It Validates |
|----|--------|----------|-------------------|
| DE1 | Implemented → proposed extension | End-to-end label export through the operator | **Implemented:** CQ label (`tenant_id`) + CQ annotation (`cost_center`) + LQ label (`tenant_id2`) + Cohort label (`org_unit`) asserted on `kueue_cluster_queue_nominal_quota`, `kueue_cluster_queue_resource_usage`, `kueue_local_queue_resource_usage` and `kueue_cohort_subtree_quota` through the TLS endpoint, with no feature gate configured (also the regression guard for the beta default). **Proposed extension:** 5th entry `sourceKind: Workload` (label, `trackedValues: [platform]`) and 6th entry from a Workload **annotation** (e.g. `cc` from `cost-center`, `trackedValues: [cc-1]`); assert both `custom_team="platform"` and `custom_cc="cc-1"` on `kueue_admitted_active_workloads`, and both keys copied onto the Workload with no `labelKeysToCopy` configured. Do **not** assert Workload (or Cohort) labels on `kueue_cohort_subtree_admitted_active_workloads` — that gauge only carries ClusterQueue custom labels (upstream [#14186](https://github.com/kubernetes-sigs/kueue/issues/14186)). |
| DE2 | Proposed (add) | `trackedValues` bounds Workload label values | (a) Setup: one ClusterQueue `cq-team` with `nominalQuota: 500m` CPU and a LocalQueue `lq-team`; the CR configures a Workload label `team` with `trackedValues: [platform]`. (b) Two Jobs in the same namespace on `lq-team`, each requesting 1 CPU (twice the quota, so neither fits and both stay pending as `inadmissible`): Job A with `metadata.labels.team: platform` (tracked), Job B with `team: contractor` (not tracked). Both labels are auto-copied onto their Workloads. (c) Assert `kueue_pending_workloads{cluster_queue="cq-team",status="inadmissible",custom_team="platform"} 1` and `…{custom_team="kueue.x-k8s.io/_UNTRACKED_VALUE_"} 1`; assert **no** series with `custom_team="contractor"`; assert both Workload objects carry the copied `team` label. |
| DOPT1 | Optional (add, outside the operator e2e suite) | Metric and config continuity across an operator upgrade (generic) | Pre-upgrade, in the upgrade chain's existing CR-setup phase: configure `customLabels` (one ClusterQueue label, e.g. `tenant_id` from `foo.io/tenant`) and create the objects that produce a known set of series — ResourceFlavor, ClusterQueue labeled `tenant-1`, LocalQueue, and a Job that stays pending (quota 500m, request 1 CPU). Record the expected series (metric name + label subset) as data in `$SHARED_DIR`, so other features can append their own entries. Post-upgrade: a new step running **before** the e2e suite rewrites any config waits for the rollout, scrapes the metrics endpoint, and asserts every expected series still exists with the same label values (`kueue_cluster_queue_nominal_quota{cluster_queue=…,custom_tenant_id="tenant-1"}`, `kueue_pending_workloads{…,custom_tenant_id="tenant-1"}`), plus the operand ConfigMap still rendering the same `customLabels` block with no `CustomMetricLabels` gate. Gauges only — counters reset when the operand restarts. Optional because the config is re-rendered on every reconcile and DE2 re-tests the feature after upgrade. |

## Out of Scope

- **Runtime label-set changes without restart** — an explicit KEP-7066 non-goal. Downstream, any edit to `spec.config` changes the `configmap/kueue-manager-config` hash, which rolls the operand and drops in-memory series (`pkg/operator/target_config_reconciler.go`, `specAnnotations["configmap/"+cm.Name]`).
- **Workload dimensions on every metric family** — upstream I9 covers pending, inadmissible, LQ pending, admitted-active, admitted-total, cohort subtree and deletion; DE1 and DE2 assert one representative family each.
- **Alerts, dashboards, telemetry content** — no downstream alert or dashboard ships with this feature.
- **GA behavior (gate locked on)** — future milestone.

## Target Environments

- Disconnected
- FIPS
- ARCH: x86_64 and ARM (aarch64)
- OCP versions: 4.18, 4.19, 4.20, 4.21, 4.22 and 5.0
- Hypershift — HCP

## Test Deliverables

- Downstream PR with the API extension (types + CEL + mapping + `maxItems: 20` + regenerated CRD/deepcopy/clients) and the proposed tests DU2, DC2, DU3, DE2 and the DE1 extension
- Test report for the Docs team, if needed
- Optional: a patch to the operator-upgrade chain for DOPT1 (non-gating)

## Test Tasks

1. Coverage assessment for OCPKUEUE-966 (done)
2. API extension: `sourceKind: Workload`, `TrackedValues` with CEL rules, total limit 18→20, mapping to the operand config, regenerate manifests/clients — shared with the feature team
3. Tests: author DU2 (configmap), DC2 (CEL) and DU3 (limit contract), extend DE1 (Workload label + annotation) and add DE2 (`trackedValues` sentinel)
4. CI: confirm DU/DC/DE are green on the supported 1.6 lanes and record the execution evidence
5. Optional: DOPT1 upgrade check

## Pass/Fail Criteria

- No critical or major defects remain open for the feature (no downstream OCPBUGS open today)
- Downstream unit, CEL/envtest and e2e jobs pass consistently on the supported OCP lanes
- Upstream and downstream CI jobs pass consistently
- DOPT1 (if added) is non-gating

## Risks

| Risk | Impact |
|------|--------|
| The new required-field rule is missed — a `Workload` entry without `trackedValues` passes admission | Same CrashLoop class, and the most likely mistake when adding the rule. DC2 case (a) is the guard |
| Upstream [#14186](https://github.com/kubernetes-sigs/kueue/issues/14186) (`kueue_cohort_subtree_admitted_active_workloads` carries only ClusterQueue custom labels, so Workload and Cohort labels are absent there) becomes visible once the Workload kind ships; [#19174](https://github.com/kubernetes-sigs/kueue/issues/19174) (pending-workload double count) only matters with ConcurrentAdmission, which is alpha/default-off and cannot be enabled through the CR | Missing metric dimensions we cannot fix downstream; document as a known limitation. DE1 deliberately asserts the Workload label on `kueue_admitted_active_workloads`, not on the cohort subtree gauge |
