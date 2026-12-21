---
name: kind-e2e-test
description: Deploys kueue-operator onto a local kind cluster through upstream OLM, operator-sdk and cert-manager (plus the released JobSet and LWS operators when a registry.redhat.io pull secret is available) to build a local developer environment. Use when asked to install the operator on kind, reproduce an issue without an OpenShift cluster, or check a bundle image on vanilla Kubernetes. Only run the operator e2e suite when the user explicitly asks for it.
user-invocable: true
---

# Kueue Operator e2e on kind

Install the operator on kind with `hack/kind-olm-deploy.sh` (wrapped by `make deploy-kind` / `make undeploy-kind`) to give the user a local developer environment. Only run the Ginkgo e2e suite when the user explicitly asks; otherwise stop after the install is verified.

## Inputs (ask only if the user's request leaves them unclear)

- **Bundle image**: defaults to the newest `quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-bundle-dev-main:<sha>` built from a commit in local git history. To test a custom build, pass `BUNDLE_IMAGE=...`.
- **Test scope**: defaults to `!disruptive && !flaky && !dra && !dra-pd`. The DRA tests (labels `dra` and `dra-pd`) need a DRA driver that kind does not have.
- **Cluster name**: `KIND_CLUSTER_NAME`, default `kind`.
- **JobSet and LWS**: `INSTALL_JOBSET_LWS=auto` (the default) installs the released JobSet and LeaderWorkerSet operators from the Red Hat operator index when it finds a registry.redhat.io pull secret. It looks in `~/.config/containers/auth.json`, `$XDG_RUNTIME_DIR/containers/auth.json` and `~/.docker/config.json`, or uses `PULL_SECRET=<file>`. Without these operators, the JobSet and LWS e2e specs fail and the Kueue CR reports Degraded. If the user has no pull secret configured, tell them to download one from console.redhat.com and point `PULL_SECRET` at it. Never print the file's contents.

## Process

1. **Check prerequisites.** You need `kind`, `kubectl`, `jq`, `skopeo` (only when `BUNDLE_IMAGE` is unset), `go` and a container runtime. Run `kind get clusters` to see whether the cluster already exists. The script reuses an existing cluster.

2. **Deploy.** This takes several minutes, so run it in the background:
   ```sh
   make deploy-kind                       # or: BUNDLE_IMAGE=<img> make deploy-kind
   ```
   With a pull secret, the script first copies only the registry.redhat.io entry to each kind node's `/var/lib/kubelet/config.json`. It then installs the ServiceMonitor CRD, adds the `redhat-operators` CatalogSource in the `olm` namespace, adds a `kube-system` RoleBinding for each operator, subscribes with `hack/manifests/{jobset,lws}-operator.yaml`, and creates the operand CRs. The script prints the Kueue CR conditions at the end. If a Subscription already exists, it skips the install. Run `make undeploy-kind` first to reinstall.

3. **Check the install before testing.**
   ```sh
   kubectl -n openshift-kueue-operator get pods,csv
   kubectl get jobsetoperator,leaderworkersetoperator cluster -o custom-columns=NAME:.metadata.name,AVAILABLE:'.status.conditions[?(@.type=="Available")].status'
   kubectl get kueue cluster -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
   kubectl -n openshift-kueue-operator logs deploy/openshift-kueue-operator | grep -E '^[EW][0-9]{4}' | sort | uniq -c | sort -rn | head
   ```

4. **Run the e2e suite, but only if the user explicitly asked for it.** Otherwise stop here: the environment is ready. When asked, run it in the background. It takes up to 2 hours. Set `KUBECONFIG` explicitly, because the test clients do not fall back to `~/.kube/config` (the command below falls back to `~/.kube/config` only when `KUBECONFIG` is unset). Write output to the scratchpad. Ginkgo resolves a relative `--junit-report` path against `test/e2e`, so pass `--output-dir` with an absolute path.
   ```sh
   make ginkgo
   KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}" bin/ginkgo --keep-going --timeout=120m \
     --label-filter='!disruptive && !flaky && !dra && !dra-pd' \
     --output-dir=<scratchpad>/reports --junit-report=e2e-junit.xml \
     --no-color -v ./test/e2e/... > <scratchpad>/e2e.log 2>&1
   ```
   Leave out `--flake-attempts` so real failures are not hidden by retries. To run a subset, add `--focus='<regex>'`.

Steps 5 and 6 only apply when the e2e suite was run.

5. **Summarize the results.** Get the totals from the log tail (`Ran N of M Specs`, `FAIL!`). List each failed spec with its `[FAILED]` message and file:line. For each failure, check the operator and operand logs and the namespace events from the time it failed.

6. **Classify each failure** into one of these:
   - **kind-environment gap**: the test needs something that only OpenShift or an extra add-on provides. Examples: `config.openshift.io` / `route.openshift.io` APIs, cluster monitoring or Prometheus (metrics tests), JobSet/LeaderWorkerSet operators, DRA drivers, multiple nodes or topology labels (TAS), `oc` CLI.
   - **Probable operator or test bug**: the failure reproduces with everything the test needs in place.

   Report a table of spec, category and evidence, then suggest fixes for the probable bugs only.

7. **Clean up only if the user asks.** If you interrupt a run, delete the leftover test namespaces, ClusterQueues and ResourceFlavors, because the interrupt skips Ginkgo cleanup. Then run `make undeploy-kind`. To remove JobSet and LWS as well, run `hack/kind-olm-deploy.sh cleanup-deps`. Or run `kind delete cluster --name <name>` to remove everything.

## Known kind behaviour (expected, not failures)

- `Degraded=True MissingDependencies: JobSet, LeaderWorkerSet` when JobSet and LWS were skipped because no pull secret was found.
- The JobSet and LWS operators log that `infrastructures.config.openshift.io` is forbidden or missing. This does no harm.
- If a JobSet or LWS operator started before the ServiceMonitor CRD existed, its CR shows `TargetConfigControllerDegraded=True ... the server could not find the requested resource`. Restart that operator's deployment. The script does this once automatically.
- The operator logs `unable to get control plane topology ... infrastructures.config.openshift.io` and falls back to HA leader election.
- The Kueue operand logs `Skipping admission check controller setup: Provisioning Requests not supported`.
- cert-manager warns that `webhook-cert` has an empty Issuer DN.
