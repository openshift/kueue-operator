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
| Resolved upstream bug | [#14811](https://github.com/kubernetes-sigs/kueue/issues/14811) — recovery eviction left quota unreleased; fixed by [#17147](https://github.com/kubernetes-sigs/kueue/pull/17147) in the pinned upstream revision |

## Introduction

The cluster-wide `waitForPodsReady` feature gives workloads a single, operator-managed timeout to reach `PodsReady=true` before they are evicted and requeued (see the [cluster-wide plan](./wait-for-pods-ready.md)). A single global timeout is hard to tune: it is either too tight for large jobs — which pull big images or start many pods and are evicted prematurely — or too loose for small jobs, which then recover slowly when they get stuck. **Workload-level waitForPodsReady** (upstream KEP-4803) lets a job carry its own timeout so each workload adapts the deadline to its own initialization characteristics instead of inheriting one cluster-wide value.

The feature is driven by the `kueue.x-k8s.io/wait-for-pods-ready` annotation on any Kueue-managed resource. The annotation value is a JSON object `{"timeoutSeconds": <int>, "recoveryTimeoutSeconds": <int>}` in which both fields are optional but at least one must be set; the admission webhook validates it (and enforces the cap, which is configured at `WaitForPodsReady.MaxTimeoutOnWorkload`), while the job controller propagates the parsed value onto the created `Workload` object's `spec.waitForPodsReady` during reconciliation. When present, the per-workload values **take precedence** over the cluster-wide `WaitForPodsReady.Timeout`/`RecoveryTimeout`. The whole surface is gated by the `WorkloadLevelWaitForPodsReady` feature gate (Alpha, default off), and enabling it together with `DisableWaitForPodsReady` is rejected.

To enable **Workload-level waitForPodsReady** in the operator, **the `WorkloadLevelWaitForPodsReady` feature gate** must be enabled at`kueue-manager-config` ConfigMap according to the gang-scheduling policy configured, which resolves to **three** distinct states (see [`buildFeatureGates`](../../../pkg/configmap/configmap.go)):

- **Enabled** (`WorkloadLevelWaitForPodsReady: true`) when and only when `policy: ByWorkload` — the one policy that honors per-workload annotation overrides.
- **Explicitly disabled** (`WorkloadLevelWaitForPodsReady: false`) when `policy: None`. The operator writes `false` rather than leaving the gate unset so that, after an upgrade in which a workload already carries the annotation, the effectively-disabled wait-for-pods-ready policy is not silently overridden by that leftover annotation.
- **Absent** (gate not emitted → upstream Alpha default **off**) for every other policy: an omitted `gangScheduling`, an empty `policy: ""`, and `policy: ByWorkloadDefaults`.

Second, it must **expose and render `MaxTimeoutOnWorkload`** so administrators can set the per-workload cap. The new `maxTimeoutOnWorkloadSeconds` field (bounds `30`–`86400`, operand default 2h when unset) is proposed at `spec.config.gangScheduling.byWorkload`, rendered into `waitForPodsReady.maxTimeoutOnWorkload` only under `policy: ByWorkload`. This operator wiring (policy-driven feature-gate activation, `MaxTimeoutOnWorkload` CR field, CR → ConfigMap rendering) is pending in [PR #3209](https://github.com/openshift/kueue-operator/pull/3209). This plan covers that wiring and end-to-end verification that an annotated job is honored and capped through the operator-managed path.

## Test Strategy

As with the cluster-wide `waitForPodsReady` feature, downstream does not re-run upstream tests and relies on them for controller- and webhook-owned behavior:

- **Upstream:** KEP-4803 is covered in `kubernetes-sigs/kueue` by unit tests (annotation JSON parsing in `pkg/util/waitforpodsready`, webhook validation in `pkg/controller/jobframework/validation_test.go`), and integration tests (annotation → Workload propagation on create/update, per-workload timeout/recoveryTimeout eviction, and `blockAdmission` unblocking). These validate the semantics once and are not enabled downstream — they bypass the operator-managed CR → ConfigMap path, use sub-second timeouts that the downstream CR's bounds reject, and set the feature gate directly rather than through the operator.
- **Downstream:** Operator-specific tests in the `kueue-operator` repo, targeting the Kueue Operator + Operand on OCP. They cover what upstream cannot: the policy-driven feature-gate activation logic (the full `gangScheduling.policy` → gate mapping: enabled for `ByWorkload`, explicitly disabled for `None`, absent otherwise), the `MaxTimeoutOnWorkload` CR field, CR → ConfigMap rendering, and end-to-end verification that an annotated job is honored and that the operator-rendered cap is enforced through the real admission webhook.

## Test Scope

Downstream testing covers two levels: unit tests (feature-gate activation + CR → ConfigMap generation) and e2e tests (end-to-end operator-managed behavior).

This feature adds **no new CEL (`XValidation`) rule**, so there is no CEL validation suite to extend. The only new API-surface validation on `maxTimeoutOnWorkloadSeconds` is a declarative `kubebuilder:validation:Minimum`/`Maximum` pair, consistent with its siblings `timeoutSeconds` and `recoveryTimeoutSeconds` (`pkg/apis/kueueoperator/v1/types.go`); these compile to OpenAPI structural-schema bounds enforced by kube-apiserver, not CEL. Field containment — the field is reachable only under `gangScheduling.byWorkload`, i.e. `policy: ByWorkload` — is already guaranteed by the pre-existing `byWorkload` union rule on `GangScheduling` and is covered by the existing envtest suite. Neither warrants a new test; see [Out of Scope](#out-of-scope).

### Upstream Tests

Owned and run in `kubernetes-sigs/kueue`; listed here for traceability (downstream relies on them, does not re-run them).

| ID | Scenario | What It Validates | Test Type | Where It Was Added |
|----|----------|-------------------|-----------|--------------------|
| U1 | Annotation JSON parsing | `ParseAnnotation` accepts a valid JSON object with `timeoutSeconds` and/or `recoveryTimeoutSeconds` (both fields optional, at least one must be set) and rejects malformed JSON | Unit | [`TestParseAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/util/waitforpodsready/waitforpodsready_test.go#L163) and [`TestParseWaitForPodsReady`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/util/waitforpodsready/waitforpodsready_test.go#L265) |
| U2 | Webhook accepts valid annotation | Job with a positive `timeoutSeconds` and/or `recoveryTimeoutSeconds` (either field may be omitted, but at least one must be set) is admitted | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L993) |
| U3 | Webhook rejects invalid annotation | Zero timeout, both fields unset, or malformed JSON is rejected at admission | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L993) |
| U4 | Webhook enforces `MaxTimeoutOnWorkload` | Annotation whose timeout/recoveryTimeout exceeds the cap is rejected | Unit | [`TestValidateJobOnCreateWaitForPodsReadyAnnotation`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L1043) (create) and [`TestValidateJobOnUpdate`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/validation_test.go#L745) (re-validated when the job gains a queue) |
| U5 | Annotation propagation (per managed type) | Annotation is propagated to `Workload.spec.waitForPodsReady` on create and update, verified per managed integration — not just Job | Integration | Job [create & update](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L113) and [elastic update](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L8258); [StatefulSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/statefulset/statefulset_controller_test.go#L1053); [LeaderWorkerSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/leaderworkerset/leaderworkerset_controller_test.go#L335); [Pod](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/pod/pod_controller_test.go#L3918); [DisaggregatedSet](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/disaggregatedset/disaggregatedset_controller_test.go#L329) |
| U6 | Shorter per-workload timeout precedence | A per-workload timeout shorter than the cluster-wide timeout causes eviction while pods remain unready (backs **E1**); a shorter per-workload recoveryTimeout causes eviction after readiness is lost | Integration | [Per-workload timeout eviction](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L4558) and [per-workload recoveryTimeout eviction](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/controller/jobs/job/job_controller_test.go#L4623) in `job_controller_test.go` |
| U7 | `blockAdmission` blocks and then unblocks a workload in the same queue | With `blockAdmission: true`, both workloads use the same ClusterQueue. The second has no quota reservation while the first remains not ready and unevicted under a one-hour per-workload timeout. Shortening the first workload's timeout to one second evicts it, after which the second receives a quota reservation | Integration | [Per-workload WaitForPodsReady timeout test](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/test/integration/singlecluster/scheduler/podsready/scheduler_test.go#L133) in `scheduler_test.go` |
| U8 | Gate-off Job annotation propagation | With `WorkloadLevelWaitForPodsReady` disabled, an annotated Job does not propagate its wait-for-pods-ready annotation to a new or existing Workload | Unit | [New Workload](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/reconciler_test.go#L556-L568) and [existing Workload](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/jobframework/reconciler_test.go#L588-L601) in `reconciler_test.go` |
| U9 | Longer per-workload timeout precedence | With a one-minute cluster timeout and a five-minute `Workload.spec.waitForPodsReady` timeout, an admitted Workload whose Pods are still unready one minute after admission has four minutes until recheck. This verifies the controller selects the longer per-workload deadline | Unit | [`TestAdmittedNotReadyWorkload`](https://github.com/kubernetes-sigs/kueue/blob/329cf8961a7ac46283b0753afeb8864c408c9848/pkg/controller/core/workload_controller_test.go#L968-L995) in `workload_controller_test.go` |

### Downstream Tests

#### Unit Tests

Feature-gate activation and CR → ConfigMap generation logic. The feature gate is derived entirely from the gang-scheduling **policy**, so the unit suite's job is to pin the full policy → gate mapping across its three states (enabled / explicitly disabled / absent), plus cap rendering. Table-driven in `TestBuildConfigMapWorkloadLevelWaitForPodsReady`, location `pkg/configmap/configmap_test.go`; each row asserts the rendered `featureGates["WorkloadLevelWaitForPodsReady"]` value (present-true, present-false, or absent) and, where applicable, `waitForPodsReady.maxTimeoutOnWorkload`. D1–D6 are pending merge in [PR #3209](https://github.com/openshift/kueue-operator/pull/3209).

| ID | Scenario (`gangScheduling.policy`) | FG `WorkloadLevelWaitForPodsReady` | `maxTimeoutOnWorkload` | What It Validates | Status |
|----|----------|-------------------|-------------------|-------------------|--------|
| D1 | `ByWorkload`, `maxTimeoutOnWorkloadSeconds` set | present, `true` | rendered as matching duration | Gate is enabled and the cap flows CR → ConfigMap | Pending merge |
| D2 | `ByWorkload`, cap unset | present, `true` | not rendered | Gate is enabled independent of the cap; operand default (2h) applies | Pending merge |
| D3 | `None` | present, `false` | n/a | Gate is **explicitly disabled** (not merely absent) so a leftover annotation cannot re-enable the feature across an upgrade | Pending merge |
| D4 | omitted `gangScheduling` / empty `policy: ""` | absent | n/a | Operator emits no gate, so the upstream Alpha default (off) governs | Pending merge |
| D5 | `ByWorkloadDefaults` | absent | n/a | A gang policy other than `ByWorkload`/`None` neither enables nor explicitly disables the gate — upstream default (off) governs | Pending merge |
| D6 | No conflicting gate | — | — | Rendered `featureGates` never include `DisableWaitForPodsReady`; the mutual-exclusion rule is verified upstream in Kueue | Implemented |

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
| E1 | Per-workload timeout shorter than cluster-wide → evicted at per-workload deadline | A Job annotated with a short `timeoutSeconds` whose pods never become Ready is evicted at its own (shorter) deadline, not the cluster-wide one. As a precondition, the test asserts the annotation propagated to the generated `Workload.spec.waitForPodsReady`. Eviction emits `kueue_evicted_workloads_once_total{reason="PodsReadyTimeout"}` and returns ClusterQueue usage to 0. After the first eviction, assert `Workload.status.requeueState.count == 1` and `requeueAt` is set to a future time; verify the Workload is not re-admitted before that time. This checks that the rendered or default requeuing strategy reaches the eviction path. |
| E2 | Operator-rendered `MaxTimeoutOnWorkload` enforced by the live webhook | With `policy: ByWorkload` and `maxTimeoutOnWorkloadSeconds: 3600`, an otherwise valid Job annotated with `{"timeoutSeconds":3601}` is rejected at creation with an error identifying the 3600-second limit. Because 3601 seconds is below the operand's 7200-second default cap, rejection confirms the operator-rendered cap reached the live webhook. |

## Out of Scope

- Per-workload annotation parsing, propagation, and webhook validation logic — owned and covered upstream (U1–U5, U8); the operator exposes no user-facing field for the annotation.
- Cluster-wide `waitForPodsReady` timeout, recoveryTimeout, and requeuing strategy — covered by the [cluster-wide plan](./wait-for-pods-ready.md).
- Backoff / requeue math — remains cluster-wide only (KEP non-goal) and is verified upstream.
- Timeout selection and eviction timing — verified upstream by unit and integration tests (U6, U9).
- MultiKueue interaction with `MaxTimeoutOnWorkload` — the cap is intentionally enforced only on the Job (not the Workload) so MultiKueue workers are not broken; not an operator concern.

### Scenarios considered and excluded

| Scenario | Reason |
|----------|--------|
| Operator CR field for the per-workload annotation value | The annotation is job-author-set per workload; a cluster-singleton CR field cannot express per-job values, and upstream owns the annotation surface |
| CEL enforcement of the `MaxTimeoutOnWorkload` cap against annotation values | The cap is enforced by the admission webhook at Job creation, not by the `Kueue` CR; covered by E2 |
| E2E gate-off → annotation ignored (`policy: None`) | D3 checks that the operator renders `WorkloadLevelWaitForPodsReady: false`; U8 checks that Kueue does not propagate the Job annotation while the gate is off. A separate e2e would add no new operator wiring coverage |
| E2E longer per-workload timeout past the cluster-wide deadline | U5 checks Job annotation propagation, and U9 checks that the controller selects the longer per-workload deadline when the cluster timeout has elapsed. The longer override uses the same operator wiring as E1, so a separate downstream e2e is not planned. U9 is a unit test; it does not observe a live Workload past that deadline |
| CEL/envtest for `maxTimeoutOnWorkloadSeconds` bounds and `byWorkload` containment | No new CEL rule is added. Bounds are declarative OpenAPI `Minimum`/`Maximum` markers (kube-apiserver enforced, like the sibling `timeoutSeconds`/`recoveryTimeoutSeconds`); containment under `policy: ByWorkload` is already guaranteed and tested by the existing `byWorkload` union rule |
| E2E per-workload `recoveryTimeoutSeconds` eviction | Upstream U6 covers recovery eviction. E1 checks the shared operator gate and configuration path using `timeoutSeconds`; the operator has no separate recovery-timeout wiring. E1 does not test recovery eviction |
| E2E per-type annotation propagation | Propagation is covered per managed integration upstream (U5 — Job, StatefulSet, LeaderWorkerSet, Pod, DisaggregatedSet); E1 covers Job end-to-end through the operator. Re-running it per type at e2e cost adds no operator-specific coverage |
| E2E Sequential admission (`blockAdmission: true`) across different ClusterQueues with longer and shorter per-workload timeouts | A proposed E4 would check that a long override keeps the second ClusterQueue blocked past the cluster-wide deadline and a short override unblocks it early. This is upstream scheduler behavior rather than additional operator wiring. U7 covers blocking only within one ClusterQueue; this plan does not claim cross-ClusterQueue coverage |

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
- E1 confirms the shorter per-workload timeout evicts early, releases quota, and defers re-admission until `requeueAt`
- E2 confirms the operator-rendered `MaxTimeoutOnWorkload` cap is enforced by the live admission webhook
- Supporting documentation material for the Docs team is created

## Risks

| Risk | Impact |
|------|--------|
| `WorkloadLevelWaitForPodsReady` is Alpha and default-off upstream | The operator must explicitly enable the gate; e2e requires an operand carrying Kueue 0.20+. Gate behavior and the API may change before Beta — keep e2e gated on the operand version |
| Operator wiring is pending | [PR #3209](https://github.com/openshift/kueue-operator/pull/3209) is pending for the policy-to-gate mapping, `maxTimeoutOnWorkloadSeconds` field, and D1–D6 tests; the reviewed operator revision does not contain them. Run E1 and E2 only after that PR is merged, D1–D6 pass, and an operator build containing the change is deployed |
| Existing invalid annotations can block reconciliation when the gate is enabled | [Upstream issue #19937](https://github.com/kubernetes-sigs/kueue/issues/19937) describes a Job created while the gate is off with a well-formed but invalid annotation (for example, `{}`). After the gate is enabled, Workload creation or updates can fail repeatedly, preventing Job completion and eviction from being processed. A fix is proposed for the issue |
| `MaxTimeoutOnWorkload` can be bypassed when the gate is enabled after Job creation | [Upstream issue #21240](https://github.com/kubernetes-sigs/kueue/issues/21240) describes a Job created with a wait-for-pods-ready annotation while the gate is off. When the gate is later enabled, reconciliation can apply an annotation value above `MaxTimeoutOnWorkload` to the Workload without enforcing the cap. E2 checks the live webhook for newly created Jobs, so it does not cover this gate transition |
| Feature gate is policy-derived, not user-settable | The gate tracks `gangScheduling.policy` (enabled for `ByWorkload`, explicit `false` for `None`, absent otherwise) rather than a dedicated toggle. A future policy value would need the mapping (and D4/D5 coverage) extended; a mis-mapping silently enables/disables the operand feature |
| Enabling `WorkloadLevelWaitForPodsReady` with `DisableWaitForPodsReady` is rejected upstream | D6 checks that the operator never renders `DisableWaitForPodsReady`; upstream Kueue tests verify the mutual-exclusion rule. A regression that enables both gates would fail operand startup |
| `MaxTimeoutOnWorkload` enforced only on the Job, not the Workload | A trusted actor with Workload write access can exceed the cap (accepted upstream risk); out of scope downstream but noted so test failures here are not misread as operator defects |
