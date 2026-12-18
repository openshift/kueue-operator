---
name: kind-e2e-test
description: Deploys kueue-operator onto a local kind cluster through upstream OLM, operator-sdk and cert-manager, runs the operator e2e suite against it, and sorts failures into kind-environment gaps or real operator bugs. Use when asked to install or test the operator on kind, reproduce e2e failures without an OpenShift cluster, or check a bundle image on vanilla Kubernetes.
user-invocable: true
---

# Kueue Operator e2e on kind

Install the operator on kind with `hack/kind-olm-deploy.sh` (wrapped by `make deploy-kind` / `make undeploy-kind`), then run the Ginkgo e2e suite and report the failures.

## Inputs (ask only if the user's request leaves them unclear)

- **Bundle image**: defaults to the newest `quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-bundle-dev-main:<sha>` built from a commit in local git history. To test a custom build, pass `BUNDLE_IMAGE=...`.
- **Test scope**: defaults to `!disruptive && !flaky && !dra`. The DRA tests need a DRA driver that kind does not have.
- **Cluster name**: `KIND_CLUSTER_NAME`, default `kind`.

## Process

1. **Check prerequisites.** You need `kind`, `kubectl`, `skopeo` (only when `BUNDLE_IMAGE` is unset), `go` and a container runtime. Run `kind get clusters` to see whether the cluster already exists. The script reuses an existing cluster.

2. **Deploy.** This takes several minutes, so run it in the background:
   ```sh
   make deploy-kind                       # or: BUNDLE_IMAGE=<img> make deploy-kind
   ```
   The script prints the Kueue CR conditions at the end. If a Subscription already exists, it skips the install. Run `make undeploy-kind` first to reinstall.

3. **Check the install before testing.**
   ```sh
   kubectl -n openshift-kueue-operator get pods,csv
   kubectl get kueue cluster -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
   kubectl -n openshift-kueue-operator logs deploy/openshift-kueue-operator | grep -E '^[EW][0-9]{4}' | sort | uniq -c | sort -rn | head
   ```

4. **Run the e2e suite.** Run it in the background. It takes up to 2 hours. Set `KUBECONFIG` explicitly, because the test clients do not fall back to `~/.kube/config`. Write output to the scratchpad. Ginkgo resolves a relative `--junit-report` path against `test/e2e`, so pass `--output-dir` with an absolute path.
   ```sh
   make ginkgo
   KUBECONFIG=$HOME/.kube/config bin/ginkgo --keep-going --timeout=120m \
     --label-filter='!disruptive && !flaky && !dra' \
     --output-dir=<scratchpad>/reports --junit-report=e2e-junit.xml \
     --no-color -v ./test/e2e/... > <scratchpad>/e2e.log 2>&1
   ```
   Leave out `--flake-attempts` so real failures are not hidden by retries. To run a subset, add `--focus='<regex>'`.

5. **Summarize the results.** Get the totals from the log tail (`Ran N of M Specs`, `FAIL!`). List each failed spec with its `[FAILED]` message and file:line. For each failure, check the operator and operand logs and the namespace events from the time it failed.

6. **Classify each failure** into one of these:
   - **kind-environment gap**: the test needs something that only OpenShift or an extra add-on provides. Examples: `config.openshift.io` / `route.openshift.io` APIs, cluster monitoring or Prometheus (metrics tests), JobSet/LeaderWorkerSet operators, DRA drivers, multiple nodes or topology labels (TAS), `oc` CLI.
   - **Probable operator or test bug**: the failure reproduces with everything the test needs in place.

   Report a table of spec, category and evidence, then suggest fixes for the probable bugs only.

7. **Clean up only if the user asks.** If you interrupt a run, delete the leftover test namespaces, ClusterQueues and ResourceFlavors, because the interrupt skips Ginkgo cleanup. Then run `make undeploy-kind`, or `kind delete cluster --name <name>` to remove everything.

## Known kind behaviour (expected, not failures)

- `Degraded=True MissingDependencies: JobSet, LeaderWorkerSet` when those frameworks are enabled in the CR.
- The operator logs `unable to get control plane topology ... infrastructures.config.openshift.io` and falls back to HA leader election.
- The Kueue operand logs `Skipping admission check controller setup: Provisioning Requests not supported`.
- cert-manager warns that `webhook-cert` has an empty Issuer DN.
