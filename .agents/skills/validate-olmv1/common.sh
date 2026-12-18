#!/bin/bash
# Shared helpers for the validate-olmv1 skill. Sourced by test-olmv1.sh.
# shellcheck shell=bash

log()  { printf '[%s] %s\n' "$(date +%H:%M:%S)" "$*" >&2; }
warn() { printf '[%s] WARNING: %s\n' "$(date +%H:%M:%S)" "$*" >&2; }
die()  { printf '[%s] ERROR: %s\n' "$(date +%H:%M:%S)" "$*" >&2; exit 1; }

# Facts verified on OCP 5.1 against the Red Hat catalog (2026-12). Every name the
# test plan in PR #3203 got wrong is pinned here so it is fixed in one place.
PKG="${PKG:-kueue-operator}"                       # NOT cluster-kueue-operator
NS="${NS:-openshift-kueue-operator}"
CE_NAME="${CE_NAME:-kueue-operator}"
KUEUE_CRD="kueues.kueue.openshift.io"              # NOT kueues.operator.kueue.x-k8s.io
OPERATOR_SEL="name=openshift-kueue-operator"       # NOT app=kueue-operator
OPERAND_SEL="control-plane=controller-manager"     # NOT app=kueue-controller-manager
KWL="workloads.kueue.x-k8s.io"                     # bare "workloads" = scheduling.k8s.io on K8s >= 1.37
SMOKE_NS="olmv1-smoke"

require_cmds() {
    local c missing=()
    for c in "$@"; do command -v "$c" >/dev/null 2>&1 || missing+=("$c"); done
    ((${#missing[@]} == 0)) || die "missing required command(s): ${missing[*]}"
}

require_reachable_cluster() {
    oc whoami --request-timeout=15s >/dev/null 2>&1 \
        || die "cluster not reachable (context '$(oc config current-context 2>/dev/null)') - cluster-bot clusters expire after ~2h"
}

# ---------- results ----------
record() { # id result note...
    local id=$1 res=$2; shift 2
    printf '%s\t%s\t%s\n' "$id" "$res" "$*" >>"${RESULTS}"
    case "$res" in
        PASS) log "✅ ${id} PASS ${*}";;
        FAIL) log "❌ ${id} FAIL ${*}";;
        *)    log "⚠️  ${id} ${res} ${*}";;
    esac
}

# ---------- ClusterExtension helpers ----------
# ce NAME VERSION|- NAMESPACE|- [extra catalog yaml lines]
ce_apply() {
    local name=$1 ver=$2 ns=$3 extra=${4:-}
    {
        printf 'apiVersion: olm.operatorframework.io/v1\nkind: ClusterExtension\nmetadata:\n  name: %s\nspec:\n' "$name"
        [[ $ns != "-" ]] && printf '  namespace: %s\n' "$ns"
        printf '  source:\n    sourceType: Catalog\n    catalog:\n      packageName: %s\n' "$PKG"
        [[ $ver != "-" ]] && printf '      version: "%s"\n' "$ver"
        [[ -n $extra ]] && printf '%s\n' "$extra"
        printf '  install:\n    preflight:\n      crdUpgradeSafety:\n        enforcement: %s\n' "${CRD_SAFETY:-None}"
    } | oc apply -f - >&2
}

ce_cond() { # name type -> "status|reason|message"
    oc get clusterextension "$1" -o jsonpath="{.status.conditions[?(@.type==\"$2\")].status}|{.status.conditions[?(@.type==\"$2\")].reason}|{.status.conditions[?(@.type==\"$2\")].message}" 2>/dev/null
}
ce_version() { oc get clusterextension "$1" -o jsonpath='{.status.install.bundle.version}' 2>/dev/null; }
ce_wait_installed() { oc wait clusterextension "$1" --for=condition=Installed --timeout="${2:-300s}" >/dev/null 2>&1; }

# Wait until Progressing reports Retrying (a rejected change) or timeout.
ce_wait_retrying() {
    local name=$1 i
    for i in $(seq 1 30); do
        [[ $(ce_cond "$name" Progressing | cut -d'|' -f2) == Retrying ]] && return 0
        sleep 2
    done
    return 1
}

# ---------- Kueue CR / workload helpers ----------
kueue_cr_apply() {
    cat <<'EOF' | oc apply -f - >&2
apiVersion: kueue.openshift.io/v1
kind: Kueue
metadata:
  name: cluster
spec:
  managementState: Managed
  config:
    integrations:
      frameworks:
      - BatchJob
EOF
    oc wait kueue cluster --for=condition=Available --timeout="${1:-300s}" >/dev/null 2>&1
}

smoke_setup() {
    cat <<EOF | oc apply -f - >&2
apiVersion: v1
kind: Namespace
metadata:
  name: ${SMOKE_NS}
  labels:
    kueue.openshift.io/managed: "true"
---
apiVersion: kueue.x-k8s.io/v1beta2
kind: ResourceFlavor
metadata:
  name: olmv1-rf
---
apiVersion: kueue.x-k8s.io/v1beta2
kind: ClusterQueue
metadata:
  name: olmv1-cq
spec:
  namespaceSelector: {}
  resourceGroups:
  - coveredResources: ["cpu","memory"]
    flavors:
    - name: olmv1-rf
      resources:
      - {name: cpu, nominalQuota: "2"}
      - {name: memory, nominalQuota: 2Gi}
---
apiVersion: kueue.x-k8s.io/v1beta2
kind: LocalQueue
metadata:
  name: olmv1-lq
  namespace: ${SMOKE_NS}
spec:
  clusterQueue: olmv1-cq
EOF
}

# smoke_job NAME SLEEP_SECONDS -> prints job name
smoke_job() {
    cat <<EOF | oc create -f - -o jsonpath='{.metadata.name}'
apiVersion: batch/v1
kind: Job
metadata:
  generateName: smoke-$1-
  namespace: ${SMOKE_NS}
  labels:
    kueue.x-k8s.io/queue-name: olmv1-lq
spec:
  suspend: true
  template:
    spec:
      restartPolicy: Never
      securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}
      containers:
      - name: c
        image: registry.access.redhat.com/ubi9/ubi-minimal:latest
        command: ["sh","-c","sleep $2"]
        securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
        resources: {requests: {cpu: 100m, memory: 64Mi}}
EOF
}

# wait for the workload owned by job $1 to be Admitted
wait_admitted() {
    local job=$1 i
    for i in $(seq 1 60); do
        oc get "$KWL" -n "$SMOKE_NS" -o json 2>/dev/null | jq -e --arg j "$job" \
            '.items[]|select(.metadata.ownerReferences[]?.name==$j)|.status.conditions[]?|select(.type=="Admitted" and .status=="True")' >/dev/null && return 0
        sleep 3
    done
    return 1
}

wait_job_complete() {
    oc wait job "$1" -n "$SMOKE_NS" --for=condition=Complete --timeout="${2:-300s}" >/dev/null 2>&1
}

# ---------- teardown in the ONLY safe order ----------
# workloads/queues -> Kueue CR -> ClusterExtension. Deleting the CE while a Kueue CR
# exists strands kueue.openshift.io/finalizer (operator gone), leaves the CRD
# Terminating forever and blocks reinstall with ObjectCollision.
safe_uninstall() { # ce_name
    local name=${1:-$CE_NAME}
    oc delete ns "$SMOKE_NS" --ignore-not-found --wait --timeout=180s >&2 || true
    oc delete clusterqueues.kueue.x-k8s.io,resourceflavors.kueue.x-k8s.io --all --ignore-not-found --wait --timeout=120s >&2 2>/dev/null || true
    oc delete kueue cluster --ignore-not-found --wait --timeout=180s >&2 2>/dev/null || true
    oc delete clusterextension "$name" --ignore-not-found --wait --timeout=300s >&2
    oc wait crd "$KUEUE_CRD" --for=delete --timeout=180s >/dev/null 2>&1 || true
}

# Remove what OLM does not own: operator-created kueue.x-k8s.io CRDs and the namespace.
purge_leftovers() {
    strip_kueue_finalizers_if_orphaned
    oc get crd -o name | grep 'kueue.x-k8s.io' | xargs -r oc delete --wait --timeout=180s >&2 || true
    [[ ${1:-} == keep-ns ]] || oc delete ns "$NS" --ignore-not-found --wait --timeout=300s >&2 || true
}

# Recovery for the stranded-finalizer state (documented in SKILL.md).
force_release_kueue_cr() {
    oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}' >&2 2>/dev/null || true
    oc wait crd "$KUEUE_CRD" --for=delete --timeout=180s >/dev/null 2>&1 || true
}

# When no Kueue controller is running, kueue.x-k8s.io/resource-in-use finalizers on
# queues/workloads can never clear; strip them so namespaces and CRDs can go away.
strip_kueue_finalizers_if_orphaned() {
    oc get deploy kueue-controller-manager -n "$NS" >/dev/null 2>&1 && return 0
    local r
    for r in workloads.kueue.x-k8s.io localqueues.kueue.x-k8s.io clusterqueues.kueue.x-k8s.io resourceflavors.kueue.x-k8s.io cohorts.kueue.x-k8s.io; do
        oc get "$r" -A -o jsonpath='{range .items[*]}{.metadata.namespace}{"|"}{.metadata.name}{"\n"}{end}' 2>/dev/null |
        while IFS='|' read -r n name; do
            [[ -z $name ]] && continue
            oc patch "$r" "$name" ${n:+-n "$n"} --type=merge -p '{"metadata":{"finalizers":null}}' >/dev/null 2>&1
        done
    done
}
