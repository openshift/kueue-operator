#!/bin/bash
# Deploy the kueue-operator onto a kind cluster through upstream OLM (v0).
#
# Steps:
#   1. Create the kind cluster if it does not exist.
#   2. Install upstream OLM with operator-sdk (skipped if already installed).
#   3. Install upstream cert-manager (required by the operator for webhook certs).
#   4. Install the operator bundle with `operator-sdk run bundle`.
#   5. Create the Kueue CR and wait for kueue-controller-manager.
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
# Usage:
#   hack/kind-olm-deploy.sh            # deploy
#   hack/kind-olm-deploy.sh cleanup    # remove the operator, its namespace and the
#                                      # kueue.x-k8s.io CRDs (keeps cluster, OLM, cert-manager)
set -euo pipefail

REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
KIND_CLUSTER_NAME=${KIND_CLUSTER_NAME:-kind}
OPERATOR_SDK=${OPERATOR_SDK:-${REPO_ROOT}/bin/operator-sdk}
CERT_MANAGER_VERSION=${CERT_MANAGER_VERSION:-v1.17.0}
NAMESPACE=${NAMESPACE:-openshift-kueue-operator}
BUNDLE_REPO=quay.io/redhat-user-workloads/kueue-operator-tenant/kueue-bundle-dev-main
BUNDLE_SEARCH_DEPTH=${BUNDLE_SEARCH_DEPTH:-30}
KUEUE_CR=${KUEUE_CR:-${REPO_ROOT}/test/e2e/bindata/assets/08_kueue_default.yaml}
PACKAGE_NAME=kueue-operator

log() { echo "==> $*"; }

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
  timeout 300s bash -c "until kubectl --context ${KCTX} -n ${NAMESPACE} get deploy kueue-controller-manager >/dev/null 2>&1; do sleep 5; done"
  kc -n "${NAMESPACE}" rollout status deploy/kueue-controller-manager --timeout=300s
  kc get kueue cluster -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
}

cleanup() {
  kubectl config use-context "${KCTX}" >/dev/null
  log "Deleting Kueue CR"
  kc delete kueue cluster --ignore-not-found --timeout=120s || true
  log "Removing operator"
  ensure_operator_sdk
  "${OPERATOR_SDK}" cleanup "${PACKAGE_NAME}" --namespace "${NAMESPACE}" --timeout 5m
  log "Deleting namespace ${NAMESPACE} and operand (kueue.x-k8s.io) CRDs"
  kc delete namespace "${NAMESPACE}" --ignore-not-found --timeout=300s
  kc get crd -o name | grep '\.kueue\.x-k8s\.io$' | xargs -r kubectl --context "${KCTX}" delete --timeout=300s
}

case "${1:-deploy}" in
  deploy)
    ensure_cluster
    ensure_operator_sdk
    ensure_olm
    ensure_cert_manager
    install_bundle
    apply_kueue_cr
    log "Done. Run e2e tests with: KUBECONFIG=\${HOME}/.kube/config make test-e2e"
    ;;
  cleanup)
    cleanup
    ;;
  *)
    echo "usage: $0 [deploy|cleanup]" >&2
    exit 1
    ;;
esac
