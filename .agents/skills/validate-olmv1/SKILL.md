---
name: validate-olmv1
description: Execute the Kueue operator OLMv1 lifecycle test plan (ClusterCatalog/ClusterExtension install, uninstall, namespace rules, upgrades and constraint policies, CRD upgrade safety, OLMv0→OLMv1 manual migration) on a live OpenShift 5.x cluster and produce a per-scenario pass/fail report. Use when asked to test, reproduce or re-validate OLMv1 support for kueue-operator, or to run docs/plans/features/olmv1.md (OLMV1-001..028).
---

# Validate Kueue on OLMv1

`test-olmv1.sh` runs the scenarios from the OLMv1 test plan
(`docs/plans/features/olmv1.md`, PR #3203, epic OCPKUEUE-1018) against the cluster you are
logged into. It writes a pass/fail table to `<evidence-dir>/report.md`. The plan's commands
contain wrong identifiers (see [Corrections](#corrections-baked-in)). The script uses the
values that were verified on a real cluster, and records the plan's as-written behaviour as
separate `*-PLAN` rows.

**Validated:** the `install` (with `--include-hazard`), `upgrade`, `migration` and `cleanup` phases
were run end to end on OCP 5.1.0-0.nightly-2026-12-07-065301. The results match a manual
walkthrough of the plan.

## Prerequisites

* OCP 5.x with `kube:admin`. `TechPreviewNoUpgrade` is only needed for the console checks.
  Cluster-bot works (`launch 5.1 gcp,techpreview`), but cluster-bot clusters expire after
  about 2–3h. Expect brief API DNS blips. Phases are independent, so rerun the one that was
  cut off.
* The Red Hat cert-manager operator. Without it the operand never becomes Available.
* A cluster **with no Kueue install**. Preflight refuses to run otherwise. Use
  `--phase cleanup` first.
* `oc`, `jq`, `curl`.

**Destructive:** the script installs and uninstalls Kueue repeatedly, deletes
`openshift-kueue-operator` and every `kueue.x-k8s.io` CRD.

## Usage

```bash
SK=.agents/skills/validate-olmv1
$SK/test-olmv1.sh -y                          # everything (~45 min)
$SK/test-olmv1.sh --phase install -y          # OLMV1-001..010 (~25 min measured)
$SK/test-olmv1.sh --phase upgrade -y          # OLMV1-014..020 (~4 min measured)
$SK/test-olmv1.sh --phase migration -y        # OLMV1-021..028 (~12 min measured)
$SK/test-olmv1.sh --phase install --include-hazard -y   # also reproduce the uninstall bug
$SK/test-olmv1.sh --phase console             # prints the URLs for 011-013 (manual)
$SK/test-olmv1.sh --phase cleanup             # return the cluster to a clean state
```

Options: `--version` (default 1.5.1), `--from-version` (1.4.4), `--in-graph-version`
(1.4.5, the latest 1.4; an upgrade the catalog graph allows from `--from-version`), `--no-custom-catalog`,
`--evidence-dir`.

Evidence: `run.log`, `results.tsv`, `report.md`, `catalog/{versions.txt,channels.jsonl}`,
`kueue-cr-backup.json`, `migration-collisions.txt`.

## Phases → scenarios

| Phase | Scenarios | Notes |
|---|---|---|
| `catalog` | — | Reads the package graph from catalogd (port-forward). Used for the 005 expectation. |
| `install` | 001, 002 (+002-PLAN), 003, 006, [009-HAZARD], 009, 010, 007, 008, 005, 004 | Run in an order that minimises reinstalls. Every teardown uses `safe_uninstall`. |
| `console` | 011–013 | Manual. Prints URLs and what to check. |
| `upgrade` | 015, 014, 018, 016 (+014-PLAN), 017, 020, 019 | Installs `--from-version` with a Kueue CR and an admitted long-running Job, then upgrades. |
| `migration` | 023–026 (detect CLI), 021 (+021-PLAN), 022, 027, 028 | OLMv0 Subscription install → manual migration. |

## Findings this skill reproduces (OCP 5.1, 2026-12-07)

1. **Uninstall order hazard.** If the ClusterExtension is deleted while a `Kueue` CR exists,
   OLM removes the operator before it processes `kueue.openshift.io/finalizer`. The result:
   * the CR and `kueues.kueue.openshift.io` stay in Terminating indefinitely;
   * the operand keeps running unmanaged;
   * a reinstall fails with `ObjectCollision`.

   The same thing happens one level down: deleting the Kueue CR before
   Workloads/ClusterQueues/ResourceFlavors strands `kueue.x-k8s.io/resource-in-use`. The
   **safe order** is: Kueue workloads/queues → Kueue CR → ClusterExtension (`safe_uninstall`).
   Recovery: `oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'`.
2. **Manual OLMv0→OLMv1 migration as written fails.** OLMv1's ClusterObjectSet uses
   `collisionProtection: Prevent`, so it will not adopt the objects OLMv0 leaves behind:
   * `kueues.kueue.openshift.io`
   * `kueue-batch-admin-role`
   * `kueue-batch-user-role`

   The ClusterExtension API has no adopt option. The working procedure:
   1. back up the Kueue CR and delete it while the OLMv0 operator is still running;
   2. delete the Subscription, CSV and OperatorGroup;
   3. create the ClusterExtension;
   4. delete the objects the ClusterObjectSet reports as colliding;
   5. wait for `Installed`;
   6. restore the Kueue CR.

   ClusterQueues, LocalQueues and admitted Workloads survive. Running jobs keep running.
3. **No `spec.namespace`** → the namespace is `openshift-kueue-operator` (the bundle's
   suggested namespace, not `kueue-operator`). OLM creates and owns it. The install fails if
   the namespace already exists, and **uninstall deletes the namespace**.
4. **Catalog graph:** the stable-v1.3, v1.4 and v1.5 channels are not connected. 1.4.x→1.5.x
   is rejected under `CatalogProvided` and needs `SelfCertified`, which is the accepted
   procedure for a cross-channel upgrade. 014-PLAN is scored on the `SelfCertified` jump.
5. Rejections and errors are reported on `Progressing` (reason `Retrying`), not in the
   `Installed` message. At steady state the extension shows `Progressing=True/Succeeded`.
6. `crdUpgradeSafety: Strict` (the default) **blocks 1.4.x→1.5.1**: 1.5.1 adds a CEL rule
   ("capacity is required when type is Capacity") to
   `kueues.kueue.openshift.io` `spec.config.resources.deviceClassMappings.items.sources.items`,
   a field that already exists in 1.4. So the upgrade needs `SelfCertified` **and**
   `crdUpgradeSafety: None`. From 1.3.x the field is new, the change is additive, Strict does
   not block, and 017 is INCONCLUSIVE.
7. Uninstall leaves the 11 operator-created `kueue.x-k8s.io` CRDs and a cert Secret in
   place. `purge_leftovers` removes them.
8. After any operand restart, the first new Job can take about 2 minutes to get a Workload.
9. `oc adm migrate-operators-v0-to-v1` does not exist in `oc` 5.1 (023–026 BLOCKED). Only a
   planning epic exists (OCPSTRAT-2693). The script detects the command and marks 023–026
   TODO once it ships.

## Corrections baked in

| Plan says | Actual |
|---|---|
| `packageName: cluster-kueue-operator` | `kueue-operator` |
| CRD `kueues.operator.kueue.x-k8s.io`, `apiVersion: operator.kueue.x-k8s.io/v1` | `kueues.kueue.openshift.io`, `kueue.openshift.io/v1` |
| `kind: Kueue` with no spec | needs `spec.managementState` and `spec.config.integrations.frameworks` |
| `-l app=kueue-operator`, 1/1 | `-l name=openshift-kueue-operator`, 2 replicas |
| `-l app=kueue-controller-manager` | `-l control-plane=controller-manager` |
| `oc get workloads` | `oc get workloads.kueue.x-k8s.io` (K8s 1.37 adds `scheduling.k8s.io` Workload) |
| Subscription label `operators.coreos.com/cluster-kueue-operator` | `operators.coreos.com/kueue-operator.openshift-kueue-operator` |
| LocalQueue `v1beta1`, `clusterQueue: ""` | `v1beta2`, real ClusterQueue name |

## Not covered

* Console (011–013): manual by design.
* 028 with a custom OLMv0 namespace: only the default namespace is exercised. Rerun with
  `NS=<custom> ./test-olmv1.sh --phase migration`. In theory the script handles it, but this
  is untested.
* The negative case for 017 only occurs when `--from-version` is 1.4.x (the default).
