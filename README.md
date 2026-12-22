**Note:** This project is under active development. During development, we use container images hosted on [Quay.io](https://quay.io):
- Operator: `quay.io/repository/redhat-user-workloads/kueue-operator-tenant/kueue-operator`
- Operand: `quay.io/repository/redhat-user-workloads/kueue-operator-tenant/kueue-0-11`
# Kueue Operator

[![Go Report Card](https://goreportcard.com/badge/github.com/openshift/kueue-operator)](https://goreportcard.com/report/github.com/openshift/kueue-operator)
[![License](https://img.shields.io/badge/license-Apache--2.0-green)](https://opensource.org/licenses/Apache-2.0)

Kueue Operator provides the ability to deploy kueue using different configurations

## Reporting Issues and Requesting Features

This project tracks bugs and feature requests through Red Hat Jira. GitHub Issues on this repository are not actively monitored.

- **Bug reports:** File bugs in the [OCPBUGS](https://issues.redhat.com/projects/OCPBUGS) project with the component set to **Kueue**.
- **Feature requests / enhancements:** File RFEs in the [RFE](https://issues.redhat.com/projects/RFE) project.

## Dependencies

The Kueue Operator needs CertManager installed to operate correctly

## Releases

| ko version   | ocp version         |kueue version  | k8s version | golang |
| ------------ | ------------------- |---------------| ----------- | ------ |
| 1.0.0        | 4.19 - 4.20         |0.11.z         | 1.32        | 1.23   |

Kueue releases around 6 times a year.
For the latest Openshift version, we will take the latest version that was build with that underlying
Kubernetes version.

See [Kueue Release](https://github.com/kubernetes-sigs/kueue/blob/main/RELEASE.md) for more details
on the Kueue release policy.

## Deploy the Operator

### Quick Development Operator

1. Login into podman and have a repository created.

1. Set OPERATOR_IMAGE to point to your repostory ie export OPERATOR_IMAGE=quay.io/testrepo/kueue-operator:test

1. Build operator image: `make operator-build`

1. Push operator image to repository: `make operator-push`

1. Set $KUEUE_IMAGE to point to kueue operand image

1. Run `make deploy-cert-manager` to deploy OperatorGroup and Subscription in cert-manager-operator namespace.

1. Run `make deploy-ocp` to deploy the operator using the $OPERATOR_IMAGE and $KUEUE_IMAGE for operator and operand, respectively.

1. Run `make undeploy-ocp` to remove operator from ocp cluster

### Operator Bundle Development

For development, use the developer bundle, `bundle.developer.Dockerfile`. It
works like the release `bundle.Dockerfile`, but it takes the operator, operand
and must-gather images from `related_images.developer.json` instead of
`related_images.json`. While the bundle builds, it rewrites the
`registry.redhat.io` image references in the CSV to the images listed in that
file.

1. Log in to your registry with podman and create repositories for the
   operator, operand, must-gather and bundle images.

1. Build and push the images you want to test:

   ```sh
   export OPERATOR_IMAGE=quay.io/<user>/kueue-operator:dev
   export KUEUE_IMAGE=quay.io/<user>/kueue:dev
   export MUST_GATHER_IMAGE=quay.io/<user>/kueue-must-gather:dev

   make operator-build operator-push
   podman build -f Dockerfile.kueue -t ${KUEUE_IMAGE} . && podman push ${KUEUE_IMAGE}
   make build-must push-must
   ```

   You don't have to rebuild every image. Wherever you leave an entry
   unchanged, the bundle uses the existing image (by default, the latest
   Konflux build from `main`).

1. Point `related_images.developer.json` at your images:

   ```json
   [
     { "name": "operator",    "image": "quay.io/<user>/kueue-operator:dev" },
     { "name": "must-gather", "image": "quay.io/<user>/kueue-must-gather:dev" },
     { "name": "operand",     "image": "quay.io/<user>/kueue:dev" }
   ]
   ```

   Don't commit your personal images. Konflux builds the dev bundle from this
   file on `main`.

1. If you changed the API or the manifests, regenerate the bundle with
   `make bundle-generate`. Leave the `registry.redhat.io` image references in
   the CSV as they are, because the developer bundle build looks for those
   exact strings when it replaces them.

1. Build and push the developer bundle:

   ```sh
   export BUNDLE_IMAGE=quay.io/<user>/kueue-operator-bundle:dev
   make bundle-build-dev bundle-push
   ```

   Don't use `make bundle-build` here. It builds the release
   `bundle.Dockerfile`, which points at the `registry.redhat.io` images.

1. Run `make deploy-cert-manager` to deploy the cert-manager OperatorGroup and
   Subscription in the cert-manager-operator namespace.

1. Create a namespace and install the bundle with `operator-sdk`:

   ```sh
   export OPERATOR_NAMESPACE=kueue-operator
   oc new-project ${OPERATOR_NAMESPACE}
   operator-sdk run bundle --namespace ${OPERATOR_NAMESPACE} ${BUNDLE_IMAGE}
   ```

   Make sure the cluster can pull all of the images (make the repositories
   public or add a pull secret). To remove the operator, run
   `operator-sdk cleanup kueue-operator --namespace ${OPERATOR_NAMESPACE}`.

### Local Development

1. make

1. `oc apply -f deploy/`

1. `oc apply -f deploy/crd`

1. hack/run-locally.sh

1. Optionally run `oc apply -f deploy/examples/job.yaml`

## Sample CR

```yaml
apiVersion: kueue.openshift.io/v1
kind: Kueue
metadata:
  labels:
    app.kubernetes.io/name: kueue-operator
    app.kubernetes.io/managed-by: kustomize
  name: cluster
  namespace: openshift-kueue-operator
spec:
  config:
    integrations:
      frameworks:
      - "batch/job" 
```

### E2E Test

1. Set kubeconfig to point to a OCP cluster
1. Set OPERATOR_IMAGE to point to your operator image
1. Set KUEUE_IMAGE to point to your kueue image you want to test
1. make deploy-cert-manager test-e2e

### E2E Test on kind (upstream OLM)

You can install the operator on a local [kind](https://kind.sigs.k8s.io/) cluster through
upstream OLM, without an OpenShift cluster. `hack/kind-olm-deploy.sh` does the setup:

1. Creates the kind cluster if it does not exist (`KIND_CLUSTER_NAME`, default `kind`).
1. Downloads `operator-sdk` into `bin/` and installs upstream OLM with `operator-sdk olm install`.
1. Installs upstream cert-manager (`CERT_MANAGER_VERSION`, default `v1.17.0`).
1. If it finds a registry.redhat.io pull secret, installs the released JobSet and LeaderWorkerSet
   operators and their operands (see below).
1. Installs the operator bundle with `operator-sdk run bundle` into `openshift-kueue-operator`
   (AllNamespaces install mode).
1. Applies the Kueue CR from `test/e2e/bindata/assets/08_kueue_default.yaml` and waits for
   `kueue-controller-manager`.

```sh
make deploy-kind
make ginkgo
KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}" bin/ginkgo --keep-going --timeout=120m \
  --label-filter='!disruptive && !flaky && !dra && !dra-pd' -v ./test/e2e/...
make undeploy-kind
```

If you don't set `BUNDLE_IMAGE`, the script uses the newest
`quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-bundle-dev-main:<commit-sha>` image built
from a commit in your local git history. This needs `skopeo`. To test your own build, set
`BUNDLE_IMAGE=<your-bundle-image>`. Set `KUEUE_CR=none` to skip creating the Kueue CR.

#### JobSet and LeaderWorkerSet

The default Kueue CR enables the JobSet and LeaderWorkerSet integrations, so the Kueue operator needs
the OpenShift JobSet and LWS operators. The script installs the released versions from the Red Hat
operator index (`RH_OPERATOR_INDEX`, default `registry.redhat.io/redhat/redhat-operator-index:v4.22`),
using the Subscriptions in `hack/manifests/`. This needs registry.redhat.io credentials:

1. Download your pull secret from [console.redhat.com](https://console.redhat.com/openshift/install/pull-secret).
1. Either set `PULL_SECRET=<path-to-pull-secret>`, or put the `registry.redhat.io` entry in
   `~/.config/containers/auth.json` (for example with `podman login registry.redhat.io`).

`INSTALL_JOBSET_LWS` controls this step: `auto` (default) installs when it finds a pull secret,
`true` fails without one, and `false` skips it. Only the `registry.redhat.io` entry is merged into
the kind nodes' `/var/lib/kubelet/config.json`; existing entries for other registries are preserved.

kind needs a few things that OpenShift provides, which the script adds:

- the ServiceMonitor CRD from prometheus-operator (the operators create a ServiceMonitor)
- a `kube-system` RoleBinding for each operator's service account, so it can read the
  `extension-apiserver-authentication` ConfigMap

To remove JobSet and LWS, run `hack/kind-olm-deploy.sh cleanup-deps`.

#### Cleanup

`make undeploy-kind` removes the operator, the `openshift-kueue-operator` namespace and the
`kueue.x-k8s.io` CRDs. It keeps the cluster, OLM, cert-manager, JobSet and LWS. To remove
everything, run `kind delete cluster --name "${KIND_CLUSTER_NAME:-kind}"`, using the same
`KIND_CLUSTER_NAME` you deployed with.

Known differences from OpenShift:

- `KUBECONFIG` must be set explicitly for the e2e suite. It does not fall back to `~/.kube/config`.
- The `Kueue` CR reports `Degraded=True` (`MissingDependencies`) when the JobSet and LWS operators
  were skipped because no pull secret was found.
- The operator logs that `infrastructures.config.openshift.io` is missing and falls back to HA
  leader-election settings.
- DRA tests (`dra` and `dra-pd` labels) need a DRA driver, which kind does not have by default.


### Enable Webhooks on Opt-In Namespaces

The Kueue Operator implements an opt-in webhook mechanism to ensure targeted enforcement of Kueue policies. To enable the validating and mutating webhooks for a specific namespace, use the following label:

```sh
oc label namespace <namespace> kueue.openshift.io/managed=true
```

This label instructs the Kueue Operator that the namespace should be managed by its webhook admission controllers. As a result, any Kueue resources within that namespace will be properly validated and mutated.

## Git Submodule Management

This project uses a git submodule to track the upstream Kueue repository. The submodule is located in the `upstream/kueue` directory and is used to synchronize manifests and configurations.

### Updating the Git Submodule

To update the git submodule to the latest commit:

```sh
# Update the submodule to the latest commit on its tracked branch
git submodule update --remote upstream/kueue/src

# Commit the submodule update
git add upstream/kueue/src
git commit -m "Update upstream/kueue submodule"
```

### Changing the Submodule Branch

To change which branch the submodule tracks:

```sh
# Navigate to the submodule directory
cd upstream/kueue/src

# Switch to the desired branch
git checkout <branch-name>

# Return to the main repository root
cd ../..

# Update the submodule configuration to track the new branch
git config -f .gitmodules submodule.upstream/kueue.branch <branch-name>

# Update the submodule to the latest commit on the new branch
git submodule update --remote upstream/kueue

# Commit the changes
git add .gitmodules upstream/kueue
git commit -m "Update submodule to track <branch-name> branch"
```

### Tracking Main Branch

To configure the submodule to track the main branch:

```sh
# Set the submodule to track the main branch
git config -f .gitmodules submodule.upstream/kueue.branch main

# Update to the latest commit on main
git submodule update --remote upstream/kueue

# Commit the configuration change
git add .gitmodules upstream/kueue/src
git commit -m "Configure submodule to track main branch"
```

### Synchronizing Manifests from Submodule

After updating the git submodule, you should synchronize the manifests using:

```sh
hack/sync_manifests.py --src-dir upstream/kueue/src/config/default/
```

This command processes the manifests from the submodule and prepares them for use by the operator.

## RPM Lockfile Management

The project uses RPM lockfiles in the `konflux/` directory to ensure reproducible hermetic builds. These lockfiles specify exact RPM versions and checksums for all dependencies across multiple architectures.

### Updating RPM Lockfiles

To regenerate the RPM lockfile after modifying `konflux/rpms.in.yaml`:

```sh
podman run --rm \
  -v $HOME/.docker:/root/.docker \
  -v "$(pwd):/source:Z" \
  registry.ci.openshift.org/ocp/builder:rhel-9-enterprise-base-multi-openshift-4.19 bash -c "
cd /source && \
dnf install -y pip skopeo jq && \
pip install --user 'https://github.com/konflux-ci/rpm-lockfile-prototype/archive/refs/tags/\$(curl -s https://api.github.com/repos/konflux-ci/rpm-lockfile-prototype/releases/latest | jq -r .tag_name).tar.gz' && \
/root/.local/bin/rpm-lockfile-prototype -f Dockerfile.ci.kueue konflux/rpms.in.yaml
"
```

This command:
- Uses the OpenShift enterprise base image with multi-architecture support
- Downloads the latest `rpm-lockfile-prototype` tool
- Generates `konflux/rpms.lock.yaml` with exact versions and checksums for all architectures (x86_64, aarch64, ppc64le, s390x)
- Uses `Dockerfile.ci.kueue` as the base to determine available RPM repositories

After regenerating, commit both `konflux/rpms.in.yaml` and `konflux/rpms.lock.yaml`.

## Manifest Synchronization

The `hack/sync_manifests.py` script is used to synchronize Kueue manifests from upstream releases or local development builds into the operator's bindata directory. This script handles the downloading, processing, and organization of Kueue manifests for operator deployment.

### Usage

```sh
# Sync latest Kueue release
./hack/sync_manifests.py

# Sync specific version
./hack/sync_manifests.py 0.7.1

# Use local kustomize build
./hack/sync_manifests.py --src-dir path/to/kustomize/source

# Specify custom bindata directory
./hack/sync_manifests.py --bindata-dir custom/path
```

### Features

- **Automatic Latest Version**: Fetches the latest Kueue release from GitHub if no version is specified
- **Local Development**: Supports building manifests from local kustomize sources using `--src-dir`
- **OpenShift Integration**: Automatically updates namespaces from `kueue-system` to `openshift-kueue-operator`
- **Webhook Configuration**: Updates webhook configurations for OpenShift namespace conventions
- **Image Parameterization**: Replaces deployment images with `${IMAGE}` placeholder for operator templating
- **Network Policy Labels**: Adds required OpenShift labels for network policies
- **Organized Output**: Separates manifests into appropriate files (CRDs, ClusterRoles, etc.) in the bindata directory

The script processes the following Kubernetes resources:
- Custom Resource Definitions (CRDs)
- ClusterRoles and ClusterRoleBindings
- Roles and RoleBindings
- Services and ServiceAccounts
- Deployments
- Webhook Configurations (Validating/Mutating)
- API Services
