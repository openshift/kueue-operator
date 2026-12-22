#!/bin/bash
# Deploy the kueue-operator onto a kind cluster through upstream OLM (v0).
#
# Steps:
#   1. Create the kind cluster if it does not exist.
#   2. Install upstream OLM with operator-sdk (skipped if already installed).
#   3. Install upstream cert-manager (required by the operator for webhook certs).
#   4. Optionally install the released JobSet and LeaderWorkerSet operators from the
#      Red Hat operator index (needs a registry.redhat.io pull secret, see below).
#   5. Install the operator bundle with `operator-sdk run bundle`.
#   6. Create the Kueue CR and wait for kueue-controller-manager.
#
# Environment variables:
#   KIND_CLUSTER_NAME     kind cluster name                       (default: kind)
#   OPERATOR_SDK          path to operator-sdk binary              (default: ./bin/operator-sdk)
#   CERT_MANAGER_VERSION  upstream cert-manager release            (default: v1.17.0)
#   NAMESPACE             operator install namespace               (default: openshift-kueue-operator)
#   BUNDLE_IMAGE          bundle image to install. If unset, the newest
#                         kueue-bundle-dev-main image built from a commit in
#                         the local git history is used (needs skopeo).
#   BUNDLE_SEARCH_DEPTH   how many commits to search for BUNDLE_IMAGE (default: 30)
#   KUEUE_CR              Kueue CR manifest to apply, or "none" to skip
#                         (default: test/e2e/bindata/assets/08_kueue_default.yaml)
#
#   INSTALL_JOBSET_LWS    auto|true|false (default: auto). auto installs the JobSet and
#                         LWS operators when a registry.redhat.io pull secret is found.
#   PULL_SECRET           auth file holding registry.redhat.io credentials. Default: the
#                         first of ~/.config/containers/auth.json,
#                         $XDG_RUNTIME_DIR/containers/auth.json, ~/.docker/config.json
#                         that has a registry.redhat.io entry with inline credentials.
#                         An OpenShift pull secret from console.redhat.com works too. Only
#                         the registry.redhat.io entry is merged into the kind nodes' kubelet
#                         config; existing entries for other registries are preserved.
#   RH_OPERATOR_INDEX     Red Hat operator index image
#                         (default: registry.redhat.io/redhat/redhat-operator-index:v4.22)
#   PROMETHEUS_OPERATOR_VERSION  release the ServiceMonitor CRD is taken from (default: v0.80.0)
#
# Usage:
#   hack/kind-olm-deploy.sh                # deploy
#   hack/kind-olm-deploy.sh cleanup        # remove the Kueue operator, its namespace and the
#                                          # kueue.x-k8s.io CRDs (keeps cluster, OLM, cert-manager,
#                                          # JobSet and LWS)
#   hack/kind-olm-deploy.sh cleanup-deps   # remove the JobSet and LWS operators
set -euo pipefail

REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
KIND_CLUSTER_NAME=${KIND_CLUSTER_NAME:-kind}
OPERATOR_SDK=${OPERATOR_SDK:-${REPO_ROOT}/bin/operator-sdk}
# Make relative paths such as ./bin/operator-sdk absolute before any caller changes
# directories, so they stay valid inside temporary work directories. (Not `realpath -m`:
# BSD realpath on macOS has no -m, and the file may not exist yet.)
if [[ "${OPERATOR_SDK}" == */* && "${OPERATOR_SDK}" != /* ]]; then
  OPERATOR_SDK="${PWD}/${OPERATOR_SDK#./}"
fi
CERT_MANAGER_VERSION=${CERT_MANAGER_VERSION:-v1.17.0}
NAMESPACE=${NAMESPACE:-openshift-kueue-operator}
BUNDLE_REPO=quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-bundle-dev-main
BUNDLE_SEARCH_DEPTH=${BUNDLE_SEARCH_DEPTH:-30}
KUEUE_CR=${KUEUE_CR:-${REPO_ROOT}/test/e2e/bindata/assets/08_kueue_default.yaml}
PACKAGE_NAME=kueue-operator

INSTALL_JOBSET_LWS=${INSTALL_JOBSET_LWS:-auto}
PULL_SECRET=${PULL_SECRET:-}
RH_OPERATOR_INDEX=${RH_OPERATOR_INDEX:-registry.redhat.io/redhat/redhat-operator-index:v4.22}
RH_CATALOG_NAME=redhat-operators
OLM_NAMESPACE=olm
PROMETHEUS_OPERATOR_VERSION=${PROMETHEUS_OPERATOR_VERSION:-v0.80.0}
NODE_RUNTIME=${KIND_EXPERIMENTAL_PROVIDER:-docker}

# namespace|operator service account|operator deployment|operand deployment|operator manifest|operand manifest
DEPS=(
  "openshift-jobset-operator|jobset-operator|jobset-operator|jobset-controller-manager|hack/manifests/jobset-operator.yaml|hack/manifests/jobset-operand.yaml"
  "openshift-lws-operator|openshift-lws-operator|openshift-lws-operator|lws-controller-manager|hack/manifests/lws-operator.yaml|hack/manifests/lws-operand.yaml"
)

log() { echo "==> $*"; }

# Retry a command every <interval> seconds until it succeeds or <seconds> pass.
# Used instead of GNU `timeout`, which stock macOS does not ship.
wait_for() {
  local limit=$1 interval=$2 deadline
  shift 2
  deadline=$((SECONDS + limit))
  until "$@"; do
    if (( SECONDS >= deadline )); then
      echo "timed out after ${limit}s waiting for: $*" >&2
      return 1
    fi
    sleep "${interval}"
  done
}

deploy_exists() { kc -n "$1" get deploy "$2" >/dev/null 2>&1; }

KCTX="kind-${KIND_CLUSTER_NAME}"
kc() { kubectl --context "${KCTX}" "$@"; }

ensure_cluster() {
  if kind get clusters 2>/dev/null | grep -qx "${KIND_CLUSTER_NAME}"; then
    log "kind cluster '${KIND_CLUSTER_NAME}' already exists"
  else
    log "Creating kind cluster '${KIND_CLUSTER_NAME}'"
    kind create cluster --name "${KIND_CLUSTER_NAME}"
  fi
  # operator-sdk has no --context flag, so make the kind cluster current.
  kubectl config use-context "${KCTX}" >/dev/null
}

ensure_operator_sdk() {
  if [[ ! -x "${OPERATOR_SDK}" ]]; then
    log "Installing operator-sdk"
    make -C "${REPO_ROOT}" operator-sdk OPERATOR_SDK="${OPERATOR_SDK}"
  fi
}

ensure_olm() {
  if kc get crd subscriptions.operators.coreos.com >/dev/null 2>&1; then
    log "OLM already installed"
  else
    log "Installing OLM"
    "${OPERATOR_SDK}" olm install --timeout 5m
  fi
}

ensure_cert_manager() {
  log "Installing cert-manager ${CERT_MANAGER_VERSION}"
  kc apply -f "https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml" >/dev/null
  kc -n cert-manager wait --for=condition=Available deploy --all --timeout=300s
}

# --- JobSet and LeaderWorkerSet operators ------------------------------------

# A kind node cannot use host credential-store references, so only entries with usable
# inline credentials (an `auth` token or a username/password pair) qualify.
has_rh_auth() {
  [[ -f "$1" ]] && jq -e '.auths["registry.redhat.io"] | ((.auth // "") != "") or (((.username // "") != "") and ((.password // "") != ""))' "$1" >/dev/null 2>&1
}

find_pull_secret() {
  command -v jq >/dev/null || { echo "jq is required to read registry.redhat.io pull secrets" >&2; exit 1; }
  if [[ -n "${PULL_SECRET}" ]]; then
    has_rh_auth "${PULL_SECRET}" || { echo "PULL_SECRET ${PULL_SECRET} has no registry.redhat.io entry" >&2; exit 1; }
    return
  fi
  local f
  for f in "${HOME}/.config/containers/auth.json" "${XDG_RUNTIME_DIR:-/nonexistent}/containers/auth.json" "${HOME}/.docker/config.json"; do
    if has_rh_auth "${f}"; then
      PULL_SECRET="${f}"
      return
    fi
  done
}

# Give every kind node's kubelet registry.redhat.io credentials, as kind documents for
# private registries.
configure_node_pull_secret() {
  log "Copying registry.redhat.io credentials from ${PULL_SECRET} to the kind nodes"
  local tmp merged node existing
  tmp=$(mktemp)
  merged=$(mktemp)
  chmod 600 "${tmp}" "${merged}"
  # Remove the credential copies on success and on failure (e.g. during a node copy or
  # kubelet restart). The cluster itself is intentionally kept.
  trap 'rm -f "${tmp}" "${merged}"' EXIT
  jq '{auths: {"registry.redhat.io": .auths["registry.redhat.io"]}}' "${PULL_SECRET}" > "${tmp}"
  for node in $(kind get nodes --name "${KIND_CLUSTER_NAME}"); do
    # Merge the Red Hat entry into any existing node config so credentials for other
    # registries are preserved; fresh nodes get a new config as before.
    if existing=$("${NODE_RUNTIME}" exec "${node}" cat /var/lib/kubelet/config.json 2>/dev/null) && jq -e . >/dev/null 2>&1 <<<"${existing}"; then
      jq --argjson rh "$(jq -c '.auths["registry.redhat.io"]' "${PULL_SECRET}")" '.auths["registry.redhat.io"] = $rh' <<<"${existing}" > "${merged}"
    else
      cp "${tmp}" "${merged}"
    fi
    "${NODE_RUNTIME}" cp "${merged}" "${node}:/var/lib/kubelet/config.json"
    "${NODE_RUNTIME}" exec "${node}" chmod 600 /var/lib/kubelet/config.json
    "${NODE_RUNTIME}" exec "${node}" systemctl restart kubelet
  done
  rm -f "${tmp}" "${merged}"
  trap - EXIT
  kc wait --for=condition=Ready node --all --timeout=120s
}

ensure_rh_catalog() {
  log "Creating CatalogSource ${RH_CATALOG_NAME} (${RH_OPERATOR_INDEX})"
  kc apply -f - >/dev/null <<EOF
apiVersion: operators.coreos.com/v1alpha1
kind: CatalogSource
metadata:
  name: ${RH_CATALOG_NAME}
  namespace: ${OLM_NAMESPACE}
spec:
  sourceType: grpc
  image: ${RH_OPERATOR_INDEX}
  displayName: Red Hat Operators
  grpcPodConfig:
    securityContextConfig: restricted
EOF
  wait_for 600 10 catalog_ready
}

catalog_ready() {
  [[ "$(kc -n "${OLM_NAMESPACE}" get catalogsource "${RH_CATALOG_NAME}" -o jsonpath='{.status.connectionState.lastObservedState}' 2>/dev/null)" == READY ]]
}

csv_installed() {
  [[ -n "$(kc -n "$1" get subscriptions.operators.coreos.com -o jsonpath='{.items[0].status.installedCSV}' 2>/dev/null)" ]]
}

install_jobset_lws() {
  case "${INSTALL_JOBSET_LWS}" in
    false) return ;;
    true|auto) ;;
    *) echo "INSTALL_JOBSET_LWS must be auto, true or false" >&2; exit 1 ;;
  esac
  find_pull_secret
  if [[ -z "${PULL_SECRET}" ]]; then
    if [[ "${INSTALL_JOBSET_LWS}" == "true" ]]; then
      echo "No registry.redhat.io pull secret found; set PULL_SECRET" >&2
      exit 1
    fi
    log "No registry.redhat.io pull secret found; skipping JobSet and LWS (the Kueue CR will report Degraded)"
    return
  fi

  configure_node_pull_secret

  # The operators create a ServiceMonitor before deploying their operand. Install the CRD
  # before the operators start: they do not notice an API added after startup.
  log "Installing ServiceMonitor CRD (prometheus-operator ${PROMETHEUS_OPERATOR_VERSION})"
  kc apply --server-side -f "https://raw.githubusercontent.com/prometheus-operator/prometheus-operator/${PROMETHEUS_OPERATOR_VERSION}/example/prometheus-operator-crd/monitoring.coreos.com_servicemonitors.yaml" >/dev/null
  kc wait --for=condition=Established crd/servicemonitors.monitoring.coreos.com --timeout=60s

  ensure_rh_catalog

  local dep ns sa op_deploy operand_deploy op_manifest operand_manifest csv
  for dep in "${DEPS[@]}"; do
    IFS='|' read -r ns sa op_deploy operand_deploy op_manifest operand_manifest <<<"${dep}"
    log "Installing $(basename "${op_manifest}" .yaml) into ${ns}"
    # OpenShift lets every service account read this ConfigMap; kind does not, and the
    # operators exit on startup without it.
    kc -n kube-system create rolebinding "${sa}-auth-reader" \
      --role=extension-apiserver-authentication-reader \
      --serviceaccount="${ns}:${sa}" --dry-run=client -o yaml | kc apply -f - >/dev/null
    sed "s/sourceNamespace: openshift-marketplace/sourceNamespace: ${OLM_NAMESPACE}/; s/source: redhat-operators/source: ${RH_CATALOG_NAME}/" \
      "${REPO_ROOT}/${op_manifest}" | kc apply -f - >/dev/null
  done

  for dep in "${DEPS[@]}"; do
    IFS='|' read -r ns sa op_deploy operand_deploy op_manifest operand_manifest <<<"${dep}"
    log "Waiting for the CSV in ${ns}"
    wait_for 600 5 csv_installed "${ns}"
    csv=$(kc -n "${ns}" get subscriptions.operators.coreos.com -o jsonpath='{.items[0].status.installedCSV}')
    kc -n "${ns}" wait --for=jsonpath='{.status.phase}'=Succeeded "csv/${csv}" --timeout=600s
    kc apply -f "${REPO_ROOT}/${operand_manifest}" >/dev/null
  done

  for dep in "${DEPS[@]}"; do
    IFS='|' read -r ns sa op_deploy operand_deploy op_manifest operand_manifest <<<"${dep}"
    log "Waiting for ${operand_deploy}"
    if ! wait_for 300 5 deploy_exists "${ns}" "${operand_deploy}"; then
      # An operator that started before an API it needs existed keeps failing; restart it once.
      log "${operand_deploy} not created yet; restarting ${op_deploy}"
      kc -n "${ns}" rollout restart "deploy/${op_deploy}"
      wait_for 300 5 deploy_exists "${ns}" "${operand_deploy}"
    fi
    kc -n "${ns}" rollout status "deploy/${operand_deploy}" --timeout=300s
  done
}

cleanup_jobset_lws() {
  kubectl config use-context "${KCTX}" >/dev/null
  local dep ns sa op_deploy operand_deploy op_manifest operand_manifest
  for dep in "${DEPS[@]}"; do
    IFS='|' read -r ns sa op_deploy operand_deploy op_manifest operand_manifest <<<"${dep}"
    log "Removing ${ns}"
    kc delete -f "${REPO_ROOT}/${operand_manifest}" --ignore-not-found --timeout=120s || true
    kc -n "${ns}" delete subscriptions.operators.coreos.com --all --ignore-not-found
    kc -n "${ns}" delete csv --all --ignore-not-found
    kc delete namespace "${ns}" --ignore-not-found --timeout=300s
    kc -n kube-system delete rolebinding "${sa}-auth-reader" --ignore-not-found
  done
  kc -n "${OLM_NAMESPACE}" delete catalogsource "${RH_CATALOG_NAME}" --ignore-not-found
}

# --- Kueue operator ----------------------------------------------------------

resolve_bundle_image() {
  if [[ -n "${BUNDLE_IMAGE:-}" ]]; then
    return
  fi
  command -v skopeo >/dev/null || { echo "skopeo is required to find a bundle image; set BUNDLE_IMAGE instead" >&2; exit 1; }
  log "Finding newest ${BUNDLE_REPO} image in the last ${BUNDLE_SEARCH_DEPTH} commits"
  local sha
  for sha in $(git -C "${REPO_ROOT}" log --format=%H -"${BUNDLE_SEARCH_DEPTH}"); do
    if skopeo inspect --no-tags "docker://${BUNDLE_REPO}:${sha}" >/dev/null 2>&1; then
      BUNDLE_IMAGE="${BUNDLE_REPO}:${sha}"
      return
    fi
  done
  echo "No published bundle image found for the last ${BUNDLE_SEARCH_DEPTH} commits; set BUNDLE_IMAGE" >&2
  exit 1
}

install_bundle() {
  resolve_bundle_image
  if kc -n "${NAMESPACE}" get subscriptions.operators.coreos.com -o name 2>/dev/null | grep -q .; then
    log "A Subscription already exists in ${NAMESPACE}; run '$0 cleanup' first to reinstall"
    return
  fi
  log "Installing bundle ${BUNDLE_IMAGE}"
  kc create namespace "${NAMESPACE}" --dry-run=client -o yaml | kc apply -f - >/dev/null
  # operator-sdk writes an image-pull cache into the working directory; keep it out of the repo.
  local workdir
  workdir=$(mktemp -d)
  (cd "${workdir}" && "${OPERATOR_SDK}" run bundle "${BUNDLE_IMAGE}" \
    --namespace "${NAMESPACE}" \
    --install-mode AllNamespaces \
    --timeout 10m)
  rm -rf "${workdir}"
}

apply_kueue_cr() {
  if [[ "${KUEUE_CR}" == "none" ]]; then
    return
  fi
  log "Applying Kueue CR ${KUEUE_CR}"
  kc apply -f "${KUEUE_CR}"
  log "Waiting for kueue-controller-manager"
  wait_for 300 5 deploy_exists "${NAMESPACE}" kueue-controller-manager
  kc -n "${NAMESPACE}" rollout status deploy/kueue-controller-manager --timeout=300s
  kc wait kueue/cluster --for=jsonpath='{.status.conditions[?(@.type=="Available")].status}'=True --timeout=300s \
    || log "Kueue CR did not report Available=True"
  kc get kueue cluster -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
}

cleanup() {
  kubectl config use-context "${KCTX}" >/dev/null
  log "Deleting Kueue CR"
  kc delete kueue cluster --ignore-not-found --timeout=120s || true
  log "Removing operator"
  ensure_operator_sdk
  "${OPERATOR_SDK}" cleanup "${PACKAGE_NAME}" --namespace "${NAMESPACE}" --timeout 5m \
    || log "operator-sdk cleanup failed (operator not installed?); continuing"
  log "Deleting namespace ${NAMESPACE} and operand (kueue.x-k8s.io) CRDs"
  kc delete namespace "${NAMESPACE}" --ignore-not-found --timeout=300s
  # With the Kueue controller gone, nothing removes the finalizers on leftover Kueue objects
  # (for example from an interrupted e2e run), and deleting their CRDs would hang.
  local crd obj crd_list crd_names
  # Listing failures must abort cleanup; an empty kueue.x-k8s.io selection is a valid
  # state (operand never installed) and must not fail the pipeline.
  crd_list=$(kc get crd -o name)
  crd_names=$(grep '\.kueue\.x-k8s\.io$' <<<"${crd_list}" || true)
  for crd in $(sed 's|.*/||' <<<"${crd_names}"); do
    for obj in $(kc get "${crd}" -A -o jsonpath='{range .items[?(@.metadata.finalizers)]}{.metadata.namespace}{"/"}{.metadata.name}{"\n"}{end}'); do
      if [[ "${obj}" == /* ]]; then
        kc patch "${crd}" "${obj#/}" --type=merge -p '{"metadata":{"finalizers":null}}' >/dev/null
      else
        kc -n "${obj%%/*}" patch "${crd}" "${obj#*/}" --type=merge -p '{"metadata":{"finalizers":null}}' >/dev/null
      fi
    done
  done
  if [[ -n "${crd_names}" ]]; then
    # shellcheck disable=SC2086 # one CRD name per word
    kc delete --timeout=300s ${crd_names}
  fi
}

case "${1:-deploy}" in
  deploy)
    ensure_cluster
    ensure_operator_sdk
    ensure_olm
    ensure_cert_manager
    install_jobset_lws
    install_bundle
    apply_kueue_cr
    log "Done. Run e2e tests with: KUBECONFIG=\"\${KUBECONFIG:-\$HOME/.kube/config}\" bin/ginkgo --keep-going --timeout=120m --label-filter='!disruptive && !flaky && !dra && !dra-pd' -v ./test/e2e/..."
    ;;
  cleanup)
    cleanup
    ;;
  cleanup-deps)
    cleanup_jobset_lws
    ;;
  *)
    echo "usage: $0 [deploy|cleanup|cleanup-deps]" >&2
    exit 1
    ;;
esac
