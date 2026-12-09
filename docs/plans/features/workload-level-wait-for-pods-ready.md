# Test Plan for Workload-level waitForPodsReady (per-workload timeout)

**Plan Status:** Draft
**Feature:** [OCPSTRAT-3594](https://redhat.atlassian.net/browse/OCPSTRAT-3594) — Per-workload waitForPodsReady timeout
**Testing Epic:** [OCPKUEUE-940](https://redhat.atlassian.net/browse/OCPKUEUE-940)
**Test Plan Story:** [OCPKUEUE-1010](https://redhat.atlassian.net/browse/OCPKUEUE-1010)

## Overview

- [References](#references) — KEPs, JIRA tickets, docs, and known bugs
- [Introduction](#introduction) — What the feature is and what changed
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
| Testing Epic | [OCPKUEUE-940](https://redhat.atlassian.net/browse/OCPKUEUE-940) — Testing per-workload waitForPodsReady in the Kueue Operator |
| Test Plan Story | [OCPKUEUE-1010](https://redhat.atlassian.net/browse/OCPKUEUE-1010) — Create per-workload waitForPodsReady test plan |
| Implementation Story | [OCPKUEUE-701](https://redhat.atlassian.net/browse/OCPKUEUE-701) — Per-workload timeout config in the kueue-operator |
| KEP-4803 | [Workload-level WaitForPodsReady](https://github.com/kubernetes-sigs/kueue/tree/main/keps/4803-workload-level-wait-for-pods-ready) |
| KEP-349 (base) | [All-or-nothing semantics for job resource assignment](https://github.com/kubernetes-sigs/kueue/tree/main/keps/349-all-or-nothing) |
| Related plan | [waitForPodsReady timeout configuration](./wait-for-pods-ready.md) — cluster-wide timeout (OCPKUEUE-722) |
| Upstream tests | `test/integration/singlecluster/scheduler/podsready/scheduler_test.go`, `pkg/controller/jobframework/validation_test.go` (annotation webhook), `pkg/util/waitforpodsready/*_test.go` (annotation parsing) |
| Upstream docs | [Setup All-or-nothing with ready Pods](https://kueue.sigs.k8s.io/docs/tasks/manage/setup_wait_for_pods_ready/) |
| Upstream API (v1beta2) | [WaitForPodsReady config](https://kueue.sigs.k8s.io/docs/reference/kueue-config.v1beta2/#config-kueue-x-k8s-io-v1beta2-WaitForPodsReady) (`maxTimeoutOnWorkload`); `Workload.spec.waitForPodsReady` |
| Feature gate | `WorkloadLevelWaitForPodsReady` — Alpha, default **off**, since Kueue 0.20 |
| Bugs | [#14811](https://github.com/kubernetes-sigs/kueue/issues/14811) — recovery eviction leaves quota unreleased (shared with cluster-wide WFPR) |

## Introduction

The cluster-wide `waitForPodsReady` feature gives workloads a single, operator-managed timeout to reach `PodsReady=true` before they are evicted and requeued (see the [cluster-wide plan](./wait-for-pods-ready.md)). A single global timeout is hard to tune: it is either too tight for large jobs — which pull big images or start many pods and are evicted prematurely — or too loose for small jobs, which then recover slowly when they get stuck. **Workload-level waitForPodsReady** (upstream KEP-4803) lets a job carry its own timeout so each workload adapts the deadline to its own initialization characteristics instead of inheriting one cluster-wide value.

Upstream the feature is driven by the `kueue.x-k8s.io/wait-for-pods-ready` annotation on any Kueue-managed resource. The annotation value is a JSON object `{"timeoutSeconds": <int>, "recoveryTimeoutSeconds": <int>}` in which both fields are optional but at least one must be set; the admission webhook validates it (and enforces the cap, which is configured at `WaitForPodsReady.MaxTimeoutOnWorkload`), while the job controller propagates the parsed value onto the created `Workload` object's `spec.waitForPodsReady` during reconciliation. When present, the per-workload values **take precedence** over the cluster-wide `WaitForPodsReady.Timeout`/`RecoveryTimeout`. The whole surface is gated by the `WorkloadLevelWaitForPodsReady` feature gate (Alpha, default off), and enabling it together with `DisableWaitForPodsReady` is rejected.

To enable **Workload-level waitForPodsReady** in the operator, **the `WorkloadLevelWaitForPodsReady` feature gate** must be enabled at`kueue-manager-config` ConfigMap according to the gang-scheduling policy configured, which resolves to **three** distinct states (see [`buildFeatureGates`](../../../pkg/configmap/configmap.go)):

- **Enabled** (`WorkloadLevelWaitForPodsReady: true`) when and only when `policy: ByWorkload` — the one policy that honors per-workload annotation overrides.
- **Explicitly disabled** (`WorkloadLevelWaitForPodsReady: false`) when `policy: None`. The operator writes `false` rather than leaving the gate unset so that, after an upgrade in which a workload already carries the annotation, the effectively-disabled wait-for-pods-ready policy is not silently overridden by that leftover annotation.
- **Absent** (gate not emitted → upstream Alpha default **off**) for every other policy: an omitted `gangScheduling`, an empty `policy: ""`, and `policy: ByWorkloadDefaults`.

Second, it must **expose and render `MaxTimeoutOnWorkload`** so administrators can set the per-workload cap. The new `maxTimeoutOnWorkloadSeconds` field (bounds `1`–`86400`, operand default 2h when unset) is added at `spec.config.gangScheduling.byWorkload`, rendered into `waitForPodsReady.maxTimeoutOnWorkload` only under `policy: ByWorkload`. This operator wiring (policy-driven feature-gate activation, `MaxTimeoutOnWorkload` CR field, CR → ConfigMap rendering) is implemented in [PR #3209](https://github.com/openshift/kueue-operator/pull/3209). This plan covers that wiring and end-to-end verification that an annotated job is honored and capped through the operator-managed path.

## Test Strategy

As with the cluster-wide `waitForPodsReady` feature, downstream does not re-run upstream tests and relies on them for controller- and webhook-owned behavior:

- **Upstream:** KEP-4803 is covered in `kubernetes-sigs/kueue` by unit tests (annotation JSON parsing in `pkg/util/waitforpodsready`, webhook validation in `pkg/controller/jobframework/validation_test.go`), and integration tests (annotation → Workload propagation on create/update, per-workload timeout/recoveryTimeout eviction, and `blockAdmission` unblocking). These validate the semantics once and are not enabled downstream — they bypass the operator-managed CR → ConfigMap path, use sub-second timeouts that the downstream CR's bounds reject, and set the feature gate directly rather than through the operator.
- **Downstream:** Operator-specific tests in the `kueue-operator` repo, targeting the Kueue Operator + Operand on OCP. They cover what upstream cannot: the policy-driven feature-gate activation logic (the full `gangScheduling.policy` → gate mapping: enabled for `ByWorkload`, explicitly disabled for `None`, absent otherwise), the `MaxTimeoutOnWorkload` CR field, CR → ConfigMap rendering, and end-to-end verification that an annotated job is honored and that the operator-rendered cap is enforced through the real admission webhook. Where possible, these reuse the existing cluster-wide WFPR e2e scaffolding (ClusterQueue/LocalQueue setup, eviction metric assertions, `TestResourceBuilder`).

## Test Scope

Downstream testing covers two levels: unit tests (feature-gate activation + CR → ConfigMap generation) and e2e tests (end-to-end operator-managed behavior).

This feature adds **no new CEL (`XValidation`) rule**, so there is no CEL validation suite to extend. The only new API-surface validation on `maxTimeoutOnWorkloadSeconds` is a declarative `kubebuilder:validation:Minimum`/`Maximum` pair, consistent with its siblings `timeoutSeconds` and `recoveryTimeoutSeconds` (`pkg/apis/kueueoperator/v1/types.go`); these compile to OpenAPI structural-schema bounds enforced by kube-apiserver, not CEL. Field containment — the field is reachable only under `gangScheduling.byWorkload`, i.e. `policy: ByWorkload` — is already guaranteed by the pre-existing `byWorkload` union rule on `GangScheduling` and is covered by the existing envtest suite. Neither warrants a new test; see [Out of Scope](#out-of-scope).

### Upstream Tests

Owned and run in `kubernetes-sigs/kueue`; listed here for traceability (downstream relies on them, does not re-run them).

| ID | Scenario | What It Validates | Test Type | Where It Was Added |
|----|----------|-------------------|-----------|--------------------|
| U1 | Annotation JSON parsing | `ParseAnnotation` accepts a valid JSON object with `timeoutSeconds` and/or `recoveryTimeoutSeconds` (both fields optional, at least one must be set) and rejects malformed JSON | Unit | [`TestParseAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/util/waitforpodsready/waitforpodsready_test.go#L163) and [`TestParseWaitForPodsReady`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/util/waitforpodsready/waitforpodsready_test.go#L265) |
| U2 | Webhook accepts valid annotation | Job with a positive `timeoutSeconds` and/or `recoveryTimeoutSeconds` (either field may be omitted, but at least one must be set) is admitted | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L993) |
| U3 | Webhook rejects invalid annotation | Zero/negative timeout, both fields unset, or malformed JSON is rejected at admission | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L993) |
| U4 | Webhook enforces `MaxTimeoutOnWorkload` | Annotation whose timeout/recoveryTimeout exceeds the cap is rejected | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L1043) (create) and [`TestValidateJobOnUpdate`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L745) (re-validated when the job gains a queue) |
| U5 | Annotation propagation (per managed type) | Annotation is propagated to `Workload.spec.waitForPodsReady` on create and update, verified per managed integration — not just Job | Integration | Job [create & update](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L113) and [elastic update](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L8258); [StatefulSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/statefulset/statefulset_controller_test.go#L1053); [LeaderWorkerSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/leaderworkerset/leaderworkerset_controller_test.go#L335); [Pod](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/pod/pod_controller_test.go#L3918); [DisaggregatedSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/disaggregatedset/disaggregatedset_controller_test.go#L329) |
| U6 | Per-workload timeout precedence (both directions) | A per-workload timeout *shorter* than the cluster-wide timeout evicts at the per-workload deadline (backs **E1**); a *larger* per-workload timeout keeps the workload admitted and not evicted while that timeout applies (backs **E2**); the recoveryTimeout override behaves the same | Integration | shorter → evict: [per-workload timeout eviction](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L4558) and [per-workload recoveryTimeout eviction](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L4623) in `job_controller_test.go`; larger → not evicted: [Per-workload WaitForPodsReady timeout context](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/scheduler/podsready/scheduler_test.go#L123) in `scheduler_test.go` |
| U7 | `blockAdmission` unblocking | With `blockAdmission: true`, a short per-workload timeout that expires unblocks other ClusterQueues sooner than the cluster-wide timeout | Integration | [Per-workload WaitForPodsReady timeout context](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/scheduler/podsready/scheduler_test.go#L133) in `scheduler_test.go` |

### Downstream Tests

#### Unit Tests

Feature-gate activation and CR → ConfigMap generation logic. The feature gate is derived entirely from the gang-scheduling **policy**, so the unit suite's job is to pin the full policy → gate mapping across its three states (enabled / explicitly disabled / absent), plus cap rendering. Table-driven in `TestBuildConfigMapWorkloadLevelWaitForPodsReady`, location `pkg/configmap/configmap_test.go`; each row asserts the rendered `featureGates["WorkloadLevelWaitForPodsReady"]` value (present-true, present-false, or absent) and, where applicable, `waitForPodsReady.maxTimeoutOnWorkload`. Implemented in [PR #3209](https://github.com/openshift/kueue-operator/pull/3209).

| ID | Scenario (`gangScheduling.policy`) | FG `WorkloadLevelWaitForPodsReady` | `maxTimeoutOnWorkload` | What It Validates | Status |
|----|----------|-------------------|-------------------|-------------------|--------|
| D1 | `ByWorkload`, `maxTimeoutOnWorkloadSeconds` set | present, `true` | rendered as matching duration | Gate is enabled and the cap flows CR → ConfigMap | Implemented |
| D2 | `ByWorkload`, cap unset | present, `true` | not rendered | Gate is enabled independent of the cap; operand default (2h) applies | Implemented |
| D3 | `None` | present, `false` | n/a | Gate is **explicitly disabled** (not merely absent) so a leftover annotation cannot re-enable the feature across an upgrade | Implemented |
| D4 | omitted `gangScheduling` / empty `policy: ""` | absent | n/a | Operator emits no gate, so the upstream Alpha default (off) governs | Implemented |
| D5 | `ByWorkloadDefaults` | absent | n/a | A gang policy other than `ByWorkload`/`None` neither enables nor explicitly disables the gate — upstream default (off) governs | Implemented |
| D6 | No conflicting gate | — | — | The operator never sets `DisableWaitForPodsReady`, so it is never emitted alongside `WorkloadLevelWaitForPodsReady` (guards the upstream mutual-exclusion rule) | Implemented |

Policy → feature-gate summary:

| `gangScheduling.policy` | Gate emitted? | Value |
|-------------------------|---------------|-------|
| `ByWorkload` | yes | `true` |
| `None` | yes | `false` (explicit, upgrade-safe) |
| omitted / `""` / `ByWorkloadDefaults` | no | — (upstream default off) |

#### E2E Tests

Full path: annotated workload → operator-managed admission webhook → ConfigMap → controller behavior. Location: `test/e2e/e2e_workloadlevelwaitforpodsready_test.go`.

| ID | Scenario | What It Validates |
|----|----------|-------------------|
| E1 | Per-workload timeout shorter than cluster-wide → evicted at per-workload deadline | A Job annotated with a short `timeoutSeconds` whose pods never become Ready is evicted at its own (shorter) deadline, not the cluster-wide one. As a precondition, the test asserts the annotation propagated to the generated `Workload.spec.waitForPodsReady`. Eviction emits `kueue_evicted_workloads_once_total{reason="PodsReadyTimeout"}` and returns ClusterQueue usage to 0. |
| E2 | Per-workload timeout longer than cluster-wide → survives cluster-wide deadline | A Job annotated with a longer `timeoutSeconds` (≤ `MaxTimeoutOnWorkload`) whose pods are slow to become Ready is **not** evicted at the cluster-wide deadline; it becomes Ready and stays admitted. Confirms per-workload precedence. |
| E3 | Annotation exceeding `MaxTimeoutOnWorkload` rejected | With the operator rendering a cap, a Job annotated with a `timeoutSeconds`/`recoveryTimeoutSeconds` above the cap is rejected by the admission webhook at creation. Confirms the operator-rendered cap reaches the live webhook. |

## Out of Scope

- Per-workload annotation parsing, propagation, and webhook validation logic — owned and covered upstream (U1–U5); the operator exposes no user-facing field for the annotation.
- Cluster-wide `waitForPodsReady` timeout, recoveryTimeout, and requeuing strategy — covered by the [cluster-wide plan](./wait-for-pods-ready.md).
- Backoff / requeue math — remains cluster-wide only (KEP non-goal) and is verified upstream.
- Timeout math and eviction timing precision — verified by upstream integration/e2e tests.
- MultiKueue interaction with `MaxTimeoutOnWorkload` — the cap is intentionally enforced only on the Job (not the Workload) so MultiKueue workers are not broken; not an operator concern.

### Scenarios considered and excluded

| Scenario | Reason |
|----------|--------|
| Operator CR field for the per-workload annotation value | The annotation is job-author-set per workload; a cluster-singleton CR field cannot express per-job values, and upstream owns the annotation surface |
| CEL enforcement of the `MaxTimeoutOnWorkload` cap against annotation values | The cap is enforced by the admission webhook at Job creation, not by the `Kueue` CR; covered by E3 |
| E2E gate-off → annotation ignored (`policy: None`) | The operator rendering `WorkloadLevelWaitForPodsReady: false` (including the upgrade-safety path where a leftover annotation must not re-enable the feature) is a CR → ConfigMap rendering concern, fully covered by the unit test D3; an e2e adds no operator-specific coverage beyond it |
| CEL/envtest for `maxTimeoutOnWorkloadSeconds` bounds and `byWorkload` containment | No new CEL rule is added. Bounds are declarative OpenAPI `Minimum`/`Maximum` markers (kube-apiserver enforced, like the sibling `timeoutSeconds`/`recoveryTimeoutSeconds`); containment under `policy: ByWorkload` is already guaranteed and tested by the existing `byWorkload` union rule |
| E2E per-workload `recoveryTimeoutSeconds` eviction | Recovery-timeout eviction is Workload-level operand semantics owned upstream (U6, plus the [Pod recovery case](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/pod/pod_controller_test.go#L3918)); it adds no operator wiring beyond E1 and is entangled with upstream bug [#14811](https://github.com/kubernetes-sigs/kueue/issues/14811). Can be revisited as a manual check if needed |
| E2E per-type annotation propagation | Propagation is covered per managed integration upstream (U5 — Job, StatefulSet, LeaderWorkerSet, Pod, DisaggregatedSet); E1 covers Job end-to-end through the operator. Re-running it per type at e2e cost adds no operator-specific coverage |

## Target Environments

- Disconnected
- FIPS
- ARCH (x86_64, ARM)
- OCP versions: 4.18, 4.19, 4.20, 4.21, 4.22, 4.23, 5.0 (operand must carry Kueue 0.20+ for the feature gate)
- Hypershift — HCP

## Test Deliverables

- Downstream PRs with unit tests in `kueue-operator` (Prow CI)
- Downstream PRs with e2e tests in `kueue-operator` (Prow CI)
- Test report with information for the Docs team (annotation format, `MaxTimeoutOnWorkload` default and precedence rules)

## Test Tasks

- Test plan creation and review
- Implement downstream unit test suite (feature-gate activation + ConfigMap rendering)
- Automate downstream e2e tests (each e2e test will have a JIRA story)
- Remediate testing defects
- Automate and validate recurring Prow CI executions
- Write technical documentation and code examples (annotation usage, cap behavior)

## Pass/Fail Criteria

- No critical or major defects remain open
- All implemented unit and e2e tests pass consistently on Prow
- E1/E2 confirm per-workload precedence (short timeout evicts early; long timeout survives the cluster-wide deadline), and E1 confirms eviction releases quota
- E3 confirms the operator-rendered `MaxTimeoutOnWorkload` cap is enforced by the live admission webhook
- Supporting documentation material for the Docs team is created

## Risks

| Risk | Impact |
|------|--------|
| `WorkloadLevelWaitForPodsReady` is Alpha and default-off upstream | The operator must explicitly enable the gate; e2e requires an operand carrying Kueue 0.20+. Gate behavior and the API may change before Beta — keep e2e gated on the operand version |
| Feature gate is policy-derived, not user-settable | The gate tracks `gangScheduling.policy` (enabled for `ByWorkload`, explicit `false` for `None`, absent otherwise) rather than a dedicated toggle. A future policy value would need the mapping (and D4/D5 coverage) extended; a mis-mapping silently enables/disables the operand feature. Landed in [PR #3209](https://github.com/openshift/kueue-operator/pull/3209) with unit coverage D1–D6 |
| Enabling `WorkloadLevelWaitForPodsReady` with `DisableWaitForPodsReady` is rejected upstream | The operator must never emit both; guarded by D6. A regression would fail operand startup |
| `MaxTimeoutOnWorkload` enforced only on the Job, not the Workload | A trusted actor with Workload write access can exceed the cap (accepted upstream risk); out of scope downstream but noted so test failures here are not misread as operator defects |
