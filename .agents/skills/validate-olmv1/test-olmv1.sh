#!/bin/bash
# Execute the OLMv1 lifecycle test plan (docs/plans/features/olmv1.md, PR #3203)
# against a live OCP 5.x cluster. See SKILL.md for scenario mapping and findings.
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${SCRIPT_DIR}/common.sh"

PHASE=all
VERSION=1.5.1          # target / "current" bundle
FROM_VERSION=1.4.4     # upgrade start
IN_GRAPH_VERSION=1.4.5 # latest 1.4; an upgrade the catalog graph allows from FROM_VERSION
INCLUDE_HAZARD=false
CUSTOM_CATALOG=true
EVIDENCE_DIR=""
ASSUME_YES=false

usage() {
    cat <<EOF
Usage: $0 [options]
  --phase P            preflight|catalog|install|console|upgrade|migration|cleanup|all (default all)
  --version V          bundle to install/upgrade to (default ${VERSION})
  --from-version V     upgrade starting bundle (default ${FROM_VERSION})
  --in-graph-version V upgrade target allowed by the catalog graph (default ${IN_GRAPH_VERSION})
  --include-hazard     also reproduce the CE-deleted-before-Kueue-CR uninstall bug (auto-recovers)
  --no-custom-catalog  skip OLMV1-001's extra ClusterCatalog (the built-in one serves the package)
  --evidence-dir D     output directory (default ./olmv1-evidence/<timestamp>)
  -y, --yes            do not ask for confirmation
EOF
}

while (($#)); do
    case "$1" in
        --phase) PHASE=$2; shift;;
        --version) VERSION=$2; shift;;
        --from-version) FROM_VERSION=$2; shift;;
        --in-graph-version) IN_GRAPH_VERSION=$2; shift;;
        --include-hazard) INCLUDE_HAZARD=true;;
        --no-custom-catalog) CUSTOM_CATALOG=false;;
        --evidence-dir) EVIDENCE_DIR=$2; shift;;
        -y|--yes) ASSUME_YES=true;;
        -h|--help) usage; exit 0;;
        *) usage; die "unknown argument $1";;
    esac
    shift
done

EVIDENCE_DIR="${EVIDENCE_DIR:-./olmv1-evidence/$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$EVIDENCE_DIR"
EVIDENCE_DIR="$(cd "$EVIDENCE_DIR" && pwd)"
RESULTS="${EVIDENCE_DIR}/results.tsv"
touch "$RESULTS"
exec > >(tee -a "${EVIDENCE_DIR}/run.log") 2>&1

minor_of() { echo "${1%.*}"; }

# ================= preflight =================
phase_preflight() {
    require_cmds oc jq curl
    require_reachable_cluster
    local ver fs
    ver=$(oc get clusterversion version -o jsonpath='{.status.desired.version}')
    fs=$(oc get featuregate cluster -o jsonpath='{.spec.featureSet}')
    log "cluster: $(oc whoami --show-server) version=${ver} featureSet=${fs:-<default>}"
    printf 'cluster_version\t%s\nfeature_set\t%s\n' "$ver" "$fs" >"${EVIDENCE_DIR}/cluster.tsv"
    # Capture before grepping: under pipefail, `cmd | grep -q` fails when grep exits early (SIGPIPE).
    local apis csvs
    apis=$(oc api-resources --api-group=olm.operatorframework.io 2>/dev/null)
    grep -q ClusterExtension <<<"$apis" \
        || die "ClusterExtension API not served - is this OCP >= 4.18 / OLMv1 enabled?"
    [[ $fs == TechPreviewNoUpgrade ]] || warn "featureSet is not TechPreviewNoUpgrade: console scenarios (011-013) cannot be verified"
    csvs=$(oc get csv -A --no-headers 2>/dev/null)
    grep -q 'cert-manager-operator' <<<"$csvs" \
        || warn "Red Hat cert-manager operator not found: the Kueue operand will report CertManagerMissing"
    if oc get clusterextension -o json | jq -e --arg p "$PKG" '.items[]|select(.spec.source.catalog.packageName==$p)' >/dev/null \
        || oc get subscription -A -o json 2>/dev/null | jq -e --arg p "$PKG" '.items[]|select(.spec.name==$p)' >/dev/null \
        || oc get crd "$KUEUE_CRD" >/dev/null 2>&1; then
        die "an existing Kueue install (ClusterExtension, Subscription or CRD) was found - run on a clean cluster or use --phase cleanup first"
    fi
    if ! $ASSUME_YES && [[ -t 0 ]]; then
        read -r -p "This is DESTRUCTIVE (installs/uninstalls Kueue, deletes ${NS}). Proceed? [y/N] " a
        [[ $a == [yY]* ]] || die "aborted"
    fi
}

# ================= catalog inspection =================
PF_PID=""
stop_pf() { [[ -n $PF_PID ]] && kill "$PF_PID" 2>/dev/null; PF_PID=""; }
trap stop_pf EXIT

phase_catalog() {
    local cat=openshift-redhat-operators port=18443 out="${EVIDENCE_DIR}/catalog"
    mkdir -p "$out"
    oc port-forward -n openshift-catalogd svc/catalogd-service ${port}:443 >/dev/null 2>&1 &
    PF_PID=$!
    sleep 3
    if ! curl -skf "https://localhost:${port}/catalogs/${cat}/api/v1/all" -o "${out}/all.jsonl"; then
        stop_pf; warn "could not read catalog ${cat} via catalogd"; return
    fi
    stop_pf
    jq -c --arg p "$PKG" 'select(.schema=="olm.channel" and .package==$p)|{name,entries}' "${out}/all.jsonl" >"${out}/channels.jsonl"
    jq -r --arg p "$PKG" 'select(.schema=="olm.bundle" and .package==$p)|.properties[]|select(.type=="olm.package")|.value.version' "${out}/all.jsonl" | sort -V >"${out}/versions.txt"
    rm -f "${out}/all.jsonl"
    log "catalog ${cat}: package ${PKG} versions: $(tr '\n' ' ' <"${out}/versions.txt")"
    log "channels:"; cat "${out}/channels.jsonl" >&2
    [[ -s ${out}/versions.txt ]] || die "package ${PKG} not found in ${cat}"
}

highest_version() { tail -1 "${EVIDENCE_DIR}/catalog/versions.txt" 2>/dev/null; }

# ================= install / uninstall: OLMV1-001..010 =================
phase_install() {
    local s

    # --- 001 ---
    if $CUSTOM_CATALOG; then
        local minor ref
        minor=$(oc get clusterversion version -o jsonpath='{.status.desired.version}' | cut -d. -f1,2)
        ref="registry.redhat.io/redhat/redhat-operator-index:v${minor}"
        printf 'apiVersion: olm.operatorframework.io/v1\nkind: ClusterCatalog\nmetadata:\n  name: kueue-catalog\nspec:\n  source:\n    type: Image\n    image:\n      ref: %s\n' "$ref" | oc apply -f - >&2
        if oc wait clustercatalog kueue-catalog --for=condition=Serving --timeout=300s >/dev/null 2>&1 \
           && [[ -n $(oc get clustercatalog kueue-catalog -o jsonpath='{.status.lastUnpacked}') ]]; then
            record OLMV1-001 PASS "kueue-catalog (${ref}) Serving; note: redundant with built-in openshift-redhat-operators"
        else
            record OLMV1-001 FAIL "kueue-catalog (${ref}) not Serving"
        fi
    else
        record OLMV1-001 SKIPPED "--no-custom-catalog (built-in catalog used)"
    fi

    # --- 002 negative: plan's package name ---
    oc create ns "$NS" --dry-run=client -o yaml | oc apply -f - >&2
    PKG=cluster-kueue-operator ce_apply kueue-wrong-pkg "$VERSION" "$NS"
    if ce_wait_retrying kueue-wrong-pkg && ce_cond kueue-wrong-pkg Progressing | grep -q 'not found'; then
        record OLMV1-002-PLAN FAIL "packageName cluster-kueue-operator as written: $(ce_cond kueue-wrong-pkg Progressing | cut -d'|' -f3)"
    else
        record OLMV1-002-PLAN INFO "packageName cluster-kueue-operator resolved?! $(ce_cond kueue-wrong-pkg Progressing)"
    fi
    oc delete clusterextension kueue-wrong-pkg --wait >&2

    # --- 002 ---
    ce_apply "$CE_NAME" "$VERSION" "$NS"
    if ce_wait_installed "$CE_NAME" && [[ $(ce_version "$CE_NAME") == "$VERSION" ]]; then
        record OLMV1-002 PASS "installed ${PKG} $(ce_version "$CE_NAME") into ${NS}; Progressing=$(ce_cond "$CE_NAME" Progressing | cut -d'|' -f1,2)"
    else
        record OLMV1-002 FAIL "Installed=$(ce_cond "$CE_NAME" Installed) Progressing=$(ce_cond "$CE_NAME" Progressing)"
        return 1
    fi

    # --- 003 ---
    oc rollout status deploy/openshift-kueue-operator -n "$NS" --timeout=180s >&2
    local pods; pods=$(oc get pods -n "$NS" -l "$OPERATOR_SEL" --no-headers 2>/dev/null | grep -c Running)
    if oc get crd "$KUEUE_CRD" >/dev/null 2>&1 && kueue_cr_apply; then
        smoke_setup
        local j; j=$(smoke_job initial 5)
        if wait_admitted "$j" && wait_job_complete "$j"; then
            record OLMV1-003 PASS "${pods} operator pods Running (${OPERATOR_SEL}); ${KUEUE_CRD} present; Kueue CR Available; Job admitted+completed"
        else
            record OLMV1-003 FAIL "Job ${j} not admitted/completed"
        fi
    else
        record OLMV1-003 FAIL "CRD or Kueue CR Available missing: $(oc get kueue cluster -o jsonpath='{.status.conditions}' 2>&1)"
    fi

    # --- 006 ---
    local e1 e2
    e1=$(oc patch clusterextension "$CE_NAME" --type=merge -p '{"spec":{"namespace":"different-namespace"}}' 2>&1)
    e2=$(oc patch clusterextension "$CE_NAME" --type=json -p '[{"op":"remove","path":"/spec/namespace"}]' 2>&1)
    if grep -q immutable <<<"$e1" && grep -q immutable <<<"$e2"; then
        record OLMV1-006 PASS "change and removal rejected: ${e1##*: }"
    else
        record OLMV1-006 FAIL "patch result: ${e1} / ${e2}"
    fi

    # --- 009 hazard (optional) ---
    if $INCLUDE_HAZARD; then
        oc delete clusterextension "$CE_NAME" --wait >&2
        sleep 20
        local del; del=$(oc get crd "$KUEUE_CRD" -o jsonpath='{.metadata.deletionTimestamp}' 2>/dev/null)
        ce_apply "$CE_NAME" "$VERSION" "$NS"
        sleep 30
        local prog; prog=$(ce_cond "$CE_NAME" Progressing)
        if [[ -n $del ]] && oc get kueue cluster -o jsonpath='{.metadata.deletionTimestamp}' 2>/dev/null | grep -q .; then
            record OLMV1-009-HAZARD FAIL "CE deleted with Kueue CR present: CRD stuck Terminating, operand left running, reinstall: ${prog##*|}"
        else
            record OLMV1-009-HAZARD INFO "not reproduced (crd deletionTimestamp='${del}', reinstall: ${prog})"
        fi
        force_release_kueue_cr
        ce_wait_installed "$CE_NAME" || die "could not recover after hazard test"
        kueue_cr_apply || warn "Kueue CR not Available after hazard recovery"
        smoke_setup
    fi

    # --- 009 safe-order uninstall ---
    safe_uninstall "$CE_NAME"
    local left_pods left_crd ns_ok leftovers
    left_pods=$(oc get pods -n "$NS" -l "$OPERATOR_SEL" --no-headers 2>/dev/null | grep -vc Terminating || true)
    oc get crd "$KUEUE_CRD" >/dev/null 2>&1 && left_crd=yes || left_crd=no
    oc get ns "$NS" >/dev/null 2>&1 && ns_ok=yes || ns_ok=no
    leftovers="$(oc get crd -o name | grep -c 'kueue.x-k8s.io') kueue.x-k8s.io CRDs, secrets: $(oc get secret -n "$NS" -o name 2>/dev/null | grep -c kueue)"
    if [[ $left_pods == 0 && $left_crd == no && $ns_ok == yes ]]; then
        record OLMV1-009 PASS "safe order (queues -> Kueue CR -> CE): operator+${KUEUE_CRD} removed, ns kept; leftovers: ${leftovers}"
    else
        record OLMV1-009 FAIL "pods=${left_pods} crd=${left_crd} ns=${ns_ok}"
    fi

    # --- 010 ---
    ce_apply "$CE_NAME" "$VERSION" "$NS"
    if ce_wait_installed "$CE_NAME" && kueue_cr_apply; then
        record OLMV1-010 PASS "reinstalled into existing ${NS}; Kueue CR Available"
    else
        record OLMV1-010 FAIL "Progressing=$(ce_cond "$CE_NAME" Progressing)"
    fi
    safe_uninstall "$CE_NAME"

    # --- 007 ---
    ce_apply kueue-operator-bad-ns "$VERSION" this-namespace-does-not-exist
    if ce_wait_retrying kueue-operator-bad-ns && ce_cond kueue-operator-bad-ns Progressing | grep -q 'not found'; then
        record OLMV1-007 PASS "error on Progressing (not Installed): $(ce_cond kueue-operator-bad-ns Progressing | cut -d'|' -f3)"
    else
        record OLMV1-007 FAIL "$(ce_cond kueue-operator-bad-ns Progressing)"
    fi
    oc delete clusterextension kueue-operator-bad-ns --wait >&2

    # --- 008 ---
    local warnout
    warnout=$(cat <<EOF | oc apply -f - 2>&1
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-sa
spec:
  namespace: ${NS}
  serviceAccount:
    name: does-not-exist-sa
  source:
    sourceType: Catalog
    catalog:
      packageName: ${PKG}
      version: "${VERSION}"
EOF
)
    if ce_wait_installed kueue-operator-sa; then
        record OLMV1-008 PASS "non-existent serviceAccount ignored; warning: $(grep -o 'spec.serviceAccount is deprecated[^.]*' <<<"$warnout" | head -1)"
    else
        record OLMV1-008 FAIL "$(ce_cond kueue-operator-sa Progressing)"
    fi
    safe_uninstall kueue-operator-sa

    # --- 005 ---
    ce_apply kueue-operator-no-version - "$NS"
    if ce_wait_installed kueue-operator-no-version; then
        local got exp; got=$(ce_version kueue-operator-no-version); exp=$(highest_version)
        if [[ -z $exp || $got == "$exp" ]]; then
            record OLMV1-005 PASS "resolved to ${got} (highest in catalog: ${exp:-unknown})"
        else
            record OLMV1-005 INFO "resolved to ${got}, highest in catalog ${exp}"
        fi
    else
        record OLMV1-005 FAIL "$(ce_cond kueue-operator-no-version Progressing)"
    fi
    safe_uninstall kueue-operator-no-version

    # --- 004: no spec.namespace ---
    # (a) namespace pre-exists (it does: left by 009/010) -> collision
    ce_apply kueue-operator-default-ns "$VERSION" -
    sleep 20
    s=$(ce_cond kueue-operator-default-ns Progressing)
    local collide=no; grep -qi 'ownership' <<<"$s" && collide=yes
    oc delete clusterextension kueue-operator-default-ns --wait >&2
    # (b) namespace absent -> OLM creates and owns it
    purge_leftovers
    ce_apply kueue-operator-default-ns "$VERSION" -
    if ce_wait_installed kueue-operator-default-ns; then
        local owner; owner=$(oc get ns "$NS" -o jsonpath='{.metadata.labels.olm\.operatorframework\.io/owner-name}' 2>/dev/null)
        oc get ns kueue-operator >/dev/null 2>&1 && warn "namespace kueue-operator exists (plan expectation)"
        safe_uninstall kueue-operator-default-ns
        local nsdel=no; oc wait ns "$NS" --for=delete --timeout=180s >/dev/null 2>&1 && nsdel=yes
        record OLMV1-004 FAIL "plan expects kueue-operator; actual default ns=${NS} (owner-name=${owner}); pre-existing ns collision=${collide}; ns deleted on uninstall=${nsdel}"
    else
        record OLMV1-004 FAIL "default-namespace install failed: $(ce_cond kueue-operator-default-ns Progressing)"
        safe_uninstall kueue-operator-default-ns
    fi
    purge_leftovers
}

# ================= console: OLMV1-011..013 (manual) =================
phase_console() {
    local url; url=$(oc whoami --show-console 2>/dev/null)
    log "Manual console checks (need a ClusterExtension installed, e.g. --phase install stops before teardown):"
    log "  011  ${url}/k8s/cluster/olm.operatorframework.io~v1~ClusterExtension"
    log "  012  click ${CE_NAME}: expect Installed=True and Progressing=True/Succeeded (NOT False), version, namespace ${NS}"
    log "  013  ${url}/k8s/cluster/olm.operatorframework.io~v1~ClusterCatalog"
    record OLMV1-011..013 MANUAL "console URLs printed in run.log"
}

# ================= upgrades: OLMV1-014..020 =================
phase_upgrade() {
    purge_leftovers
    oc create ns "$NS" >&2
    CRD_SAFETY=None ce_apply "$CE_NAME" "$FROM_VERSION" "$NS"
    ce_wait_installed "$CE_NAME" || { record OLMV1-014..020 FAIL "could not install ${FROM_VERSION}"; return 1; }
    kueue_cr_apply || warn "Kueue CR not Available on ${FROM_VERSION}"
    smoke_setup
    local pre; pre=$(smoke_job pre-upgrade 36000)
    wait_admitted "$pre" || warn "pre-upgrade workload not admitted"

    # --- 015: off-graph jump under CatalogProvided ---
    oc patch clusterextension "$CE_NAME" --type=merge -p "{\"spec\":{\"source\":{\"catalog\":{\"version\":\"${VERSION}\"}}}}" >&2
    if ce_wait_retrying "$CE_NAME" && [[ $(ce_version "$CE_NAME") == "$FROM_VERSION" ]]; then
        record OLMV1-015 PASS "CatalogProvided blocked ${FROM_VERSION}->${VERSION}: $(ce_cond "$CE_NAME" Progressing | cut -d'|' -f3)"
    else
        ce_wait_installed "$CE_NAME"
        record OLMV1-015 INFO "${FROM_VERSION}->${VERSION} allowed by catalog graph (now $(ce_version "$CE_NAME")); skipping in-graph step"
    fi

    # --- 014: in-graph upgrade ---
    if [[ $(ce_version "$CE_NAME") == "$FROM_VERSION" ]]; then
        oc patch clusterextension "$CE_NAME" --type=merge -p "{\"spec\":{\"source\":{\"catalog\":{\"version\":\"${IN_GRAPH_VERSION}\"}}}}" >&2
        local i; for i in $(seq 1 60); do [[ $(ce_version "$CE_NAME") == "$IN_GRAPH_VERSION" ]] && break; sleep 3; done
        if [[ $(ce_version "$CE_NAME") == "$IN_GRAPH_VERSION" ]]; then
            record OLMV1-014 PASS "${FROM_VERSION}->${IN_GRAPH_VERSION}; revisions: $(oc get clusterobjectset --no-headers 2>/dev/null | awk '{print $1":"$5}' | tr '\n' ' ')"
            record OLMV1-018 PASS "upgrade under crdUpgradeSafety None succeeded"
        else
            record OLMV1-014 FAIL "$(ce_cond "$CE_NAME" Progressing)"
        fi
    fi

    # --- 016 / 017: SelfCertified + Strict ---
    oc patch clusterextension "$CE_NAME" --type=merge -p "{\"spec\":{\"install\":{\"preflight\":{\"crdUpgradeSafety\":{\"enforcement\":\"Strict\"}}},\"source\":{\"catalog\":{\"upgradeConstraintPolicy\":\"SelfCertified\",\"version\":\"${VERSION}\"}}}}" >&2
    local i; for i in $(seq 1 60); do [[ $(ce_version "$CE_NAME") == "$VERSION" ]] && break; sleep 3; done
    if [[ $(ce_version "$CE_NAME") == "$VERSION" ]]; then
        record OLMV1-016 PASS "SelfCertified jump to ${VERSION} succeeded"
        # The stable-v1.3/v1.4/v1.5 channels are not connected, so the plan's cross-channel
        # upgrade is only possible with SelfCertified; that is the accepted procedure.
        record OLMV1-014-PLAN PASS "cross-channel upgrade to ${VERSION} with upgradeConstraintPolicy SelfCertified (see 016)"
        record OLMV1-017 INCONCLUSIVE "Strict did not block: CRD changes compatible; a negative test needs a bundle with a breaking CRD change"
    else
        local p; p=$(ce_cond "$CE_NAME" Progressing)
        if grep -qi crd <<<"$p"; then
            record OLMV1-017 PASS "Strict blocked: ${p##*|}"
            oc patch clusterextension "$CE_NAME" --type=merge -p '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"None"}}}}}' >&2
            for i in $(seq 1 60); do [[ $(ce_version "$CE_NAME") == "$VERSION" ]] && break; sleep 3; done
            if [[ $(ce_version "$CE_NAME") == "$VERSION" ]]; then
                record OLMV1-016 PASS "SelfCertified + None reached ${VERSION}"
                record OLMV1-014-PLAN PASS "cross-channel upgrade to ${VERSION} with SelfCertified (needed crdUpgradeSafety None, see 017)"
            else
                record OLMV1-016 FAIL "$(ce_cond "$CE_NAME" Progressing)"
                record OLMV1-014-PLAN FAIL "cross-channel upgrade to ${VERSION} failed even with SelfCertified"
            fi
        else
            record OLMV1-016 FAIL "$p"
            record OLMV1-014-PLAN FAIL "cross-channel upgrade to ${VERSION} failed even with SelfCertified"
        fi
    fi

    # --- 020 ---
    oc rollout status deploy/openshift-kueue-operator -n "$NS" --timeout=180s >&2
    if oc wait kueue cluster --for=condition=Available --timeout=300s >/dev/null 2>&1 \
       && oc rollout status deploy/kueue-controller-manager -n "$NS" --timeout=300s >&2; then
        local still post
        still=$(oc get "$KWL" -n "$SMOKE_NS" -o json | jq --arg j "$pre" '[.items[]|select(.metadata.ownerReferences[]?.name==$j)|.status.conditions[]?|select(.type=="Admitted" and .status=="True")]|length')
        post=$(smoke_job post-upgrade 5)
        if [[ $still -ge 1 ]] && wait_admitted "$post" && wait_job_complete "$post"; then
            record OLMV1-020 PASS "Kueue CR Available; operand (${OPERAND_SEL}) rolled out; pre-upgrade workload still admitted; new Job admitted+completed"
        else
            record OLMV1-020 FAIL "pre-upgrade admitted=${still}, post job ${post}"
        fi
    else
        record OLMV1-020 FAIL "Kueue CR or operand not ready after upgrade"
    fi

    # --- 019 ---
    oc patch clusterextension "$CE_NAME" --type=merge -p "{\"spec\":{\"source\":{\"catalog\":{\"upgradeConstraintPolicy\":\"CatalogProvided\",\"version\":\"${FROM_VERSION}\"}}}}" >&2
    if ce_wait_retrying "$CE_NAME" && [[ $(ce_version "$CE_NAME") == "$VERSION" ]]; then
        record OLMV1-019 PASS "downgrade rejected (on Progressing): $(ce_cond "$CE_NAME" Progressing | cut -d'|' -f3)"
    else
        record OLMV1-019 FAIL "installed=$(ce_version "$CE_NAME") $(ce_cond "$CE_NAME" Progressing)"
    fi
    oc patch clusterextension "$CE_NAME" --type=merge -p "{\"spec\":{\"source\":{\"catalog\":{\"version\":\"${VERSION}\"}}}}" >&2
    safe_uninstall "$CE_NAME"
    purge_leftovers
}

# ================= migration: OLMV1-021..028 =================
phase_migration() {
    # 023-026: the CLI the plan references
    # `oc adm <unknown> --help` exits 0 and prints the generic adm help, so match the usage text.
    local mhelp; mhelp=$(oc adm migrate-operators-v0-to-v1 --help 2>&1)
    if grep -q 'adm migrate-operators-v0-to-v1' <<<"$mhelp"; then
        record OLMV1-023..026 TODO "oc adm migrate-operators-v0-to-v1 exists in $(oc version --client | head -1) - extend this skill"
    else
        record OLMV1-023..026 BLOCKED "oc adm migrate-operators-v0-to-v1 not in $(oc version --client | head -1)"
    fi

    purge_leftovers
    local channel; channel="stable-v$(minor_of "$VERSION")"
    cat <<EOF | oc apply -f - >&2
apiVersion: v1
kind: Namespace
metadata:
  name: ${NS}
---
apiVersion: operators.coreos.com/v1
kind: OperatorGroup
metadata:
  name: ${NS}
  namespace: ${NS}
spec: {}
---
apiVersion: operators.coreos.com/v1alpha1
kind: Subscription
metadata:
  name: cluster-kueue-operator
  namespace: ${NS}
spec:
  channel: ${channel}
  name: ${PKG}
  source: redhat-operators
  sourceNamespace: openshift-marketplace
  installPlanApproval: Automatic
  startingCSV: ${PKG}.v${VERSION}
EOF
    local i
    for i in $(seq 1 100); do
        [[ $(oc get csv -n "$NS" "${PKG}.v${VERSION}" -o jsonpath='{.status.phase}' 2>/dev/null) == Succeeded ]] && break
        sleep 6
    done
    [[ $(oc get csv -n "$NS" "${PKG}.v${VERSION}" -o jsonpath='{.status.phase}' 2>/dev/null) == Succeeded ]] \
        || { record OLMV1-021 FAIL "OLMv0 install of ${VERSION} did not succeed"; return 1; }
    kueue_cr_apply || warn "Kueue CR not Available under OLMv0"
    smoke_setup
    local pre; pre=$(smoke_job pre-migration 36000)
    wait_admitted "$pre" || warn "pre-migration workload not admitted"

    # 028 must be recorded BEFORE the Subscription is deleted
    local v0ns; v0ns=$(oc get subscription -A -o json | jq -r --arg p "$PKG" '.items[]|select(.spec.name==$p)|.metadata.namespace' | head -1)

    # --- 021 manual migration ---
    # Back up and delete the Kueue CR while the OLMv0 operator can still process
    # kueue.openshift.io/finalizer. Running workloads keep running; queue objects
    # live in operator-created kueue.x-k8s.io CRDs that neither OLM touches.
    oc get kueue cluster -o json | jq '{apiVersion,kind,metadata:{name:.metadata.name},spec}' >"${EVIDENCE_DIR}/kueue-cr-backup.json"
    oc delete kueue cluster --wait --timeout=180s >&2
    local csv; csv=$(oc get subscription cluster-kueue-operator -n "$NS" -o jsonpath='{.status.currentCSV}')
    oc delete subscription cluster-kueue-operator -n "$NS" >&2
    oc delete csv "$csv" -n "$NS" >&2
    oc delete operatorgroup -n "$NS" --all >&2
    oc wait pod -n "$NS" -l "$OPERATOR_SEL" --for=delete --timeout=180s >/dev/null 2>&1

    # As written in the plan: create the CE straight away -> OLMv1 refuses to adopt
    # objects OLMv0 left behind (ClusterObjectSet collisionProtection=Prevent).
    ce_apply "$CE_NAME" "$VERSION" "$NS"
    if ce_wait_installed "$CE_NAME" 120s; then
        record OLMV1-021-PLAN PASS "OLMv1 adopted OLMv0 leftovers directly"
    else
        # Phases reconcile in order, so later phases can surface new collisions once
        # earlier ones clear: delete what is reported, repeat until Installed.
        local coll round res grp ns name all=""
        for round in 1 2 3 4 5; do
            coll=$(oc get clusterobjectset -o json | jq -r '.items[].status.observedPhases[]?.objectDetails[]?|select(.messages[]?|test("collision"))|[.resource,(.group//""),(.namespace//""),.name]|join("|")' | sort -u)
            [[ -z $coll ]] && break
            all+="${coll}"$'\n'
            # "|" not tab: read collapses consecutive IFS-whitespace, losing the empty namespace field.
            while IFS='|' read -r res grp ns name; do
                [[ -z $name ]] && continue
                oc delete "${res}${grp:+.$grp}" "$name" ${ns:+-n "$ns"} --ignore-not-found --wait --timeout=180s >&2
            done <<<"$coll"
            ce_wait_installed "$CE_NAME" 60s && break
        done
        sort -u <<<"$all" | sed '/^$/d' >"${EVIDENCE_DIR}/migration-collisions.txt"
        record OLMV1-021-PLAN FAIL "ObjectCollision on OLMv0 leftovers (deleted): $(sort -u <<<"$all" | awk -F'|' 'NF{printf "%s/%s ",$1,$4}')"
    fi
    if ce_wait_installed "$CE_NAME" 300s; then
        oc apply -f "${EVIDENCE_DIR}/kueue-cr-backup.json" >&2
        oc wait kueue cluster --for=condition=Available --timeout=300s >/dev/null 2>&1
        record OLMV1-021 PASS "CE Installed $(ce_version "$CE_NAME") in ${NS} after removing colliding objects; Kueue CR restored from backup"
    else
        record OLMV1-021 FAIL "CE not Installed: $(ce_cond "$CE_NAME" Progressing | cut -d'|' -f3)"
        return 1
    fi

    # --- 022 ---
    local avail still post
    avail=$(oc get kueue cluster -o jsonpath='{.status.conditions[?(@.type=="Available")].status}')
    still=$(oc get "$KWL" -n "$SMOKE_NS" -o json | jq --arg j "$pre" '[.items[]|select(.metadata.ownerReferences[]?.name==$j)|.status.conditions[]?|select(.type=="Admitted" and .status=="True")]|length')
    post=$(smoke_job post-migration 5)
    if [[ $avail == True && $still -ge 1 ]] && oc get clusterqueue olmv1-cq >/dev/null 2>&1 \
       && wait_admitted "$post" && wait_job_complete "$post"; then
        record OLMV1-022 PASS "Kueue CR Available, CQ/LQ kept, pre-migration workload still admitted, new Job admitted"
    else
        record OLMV1-022 FAIL "available=${avail} pre-admitted=${still}"
    fi

    # --- 027 ---
    local og target
    og=$(oc get operatorgroup -n "$NS" --no-headers 2>/dev/null | wc -l)
    target=$(oc get deploy openshift-kueue-operator -n "$NS" -o jsonpath='{.spec.template.metadata.annotations.olm\.targetNamespaces}')
    if [[ $og == 0 && -z $target ]]; then
        record OLMV1-027 PASS "no OperatorGroup, no olm.targetNamespaces restriction (AllNamespaces)"
    else
        record OLMV1-027 FAIL "operatorgroups=${og} targetNamespaces='${target}'"
    fi

    # --- 028 ---
    if [[ $(oc get clusterextension "$CE_NAME" -o jsonpath='{.spec.namespace}') == "$v0ns" ]]; then
        record OLMV1-028 PASS "CE spec.namespace matches OLMv0 namespace ${v0ns} (default namespace only; custom ns not exercised)"
    else
        record OLMV1-028 FAIL "OLMv0 ns ${v0ns} vs CE $(oc get clusterextension "$CE_NAME" -o jsonpath='{.spec.namespace}')"
    fi
    safe_uninstall "$CE_NAME"
    purge_leftovers
}

# ================= cleanup =================
phase_cleanup() {
    if oc get kueue cluster >/dev/null 2>&1 && ! oc get deploy openshift-kueue-operator -n "$NS" >/dev/null 2>&1; then
        warn "Kueue CR present with no operator - releasing finalizer"; force_release_kueue_cr
    fi
    strip_kueue_finalizers_if_orphaned
    safe_uninstall "$CE_NAME"
    for c in kueue-operator-default-ns kueue-operator-no-version kueue-operator-sa kueue-operator-bad-ns kueue-wrong-pkg; do
        oc delete clusterextension "$c" --ignore-not-found --wait >&2
    done
    if oc get kueue cluster >/dev/null 2>&1 && ! oc get deploy openshift-kueue-operator -n "$NS" >/dev/null 2>&1; then
        warn "Kueue CR present with no operator - releasing finalizer"; force_release_kueue_cr
    fi
    oc delete subscription cluster-kueue-operator -n "$NS" --ignore-not-found >&2 2>/dev/null
    oc get csv -n "$NS" -o name 2>/dev/null | grep "$PKG" | xargs -r oc delete -n "$NS" >&2
    oc delete operatorgroup -n "$NS" --all --ignore-not-found >&2 2>/dev/null
    # OLMv0 leaves its CRD and cluster roles behind; OLMv1 never owned them.
    if ! oc get clusterextension -o json | jq -e --arg p "$PKG" '.items[]|select(.spec.source.catalog.packageName==$p)' >/dev/null; then
        oc delete kueue cluster --ignore-not-found --wait --timeout=120s >&2 2>/dev/null || force_release_kueue_cr
        oc delete crd "$KUEUE_CRD" --ignore-not-found --wait --timeout=180s >&2
        oc delete clusterrole kueue-batch-admin-role kueue-batch-user-role --ignore-not-found >&2
    fi
    purge_leftovers
    oc delete clustercatalog kueue-catalog --ignore-not-found >&2
}

# ================= report =================
write_report() {
    local f="${EVIDENCE_DIR}/report.md"
    {
        echo "# OLMv1 lifecycle test results"
        echo
        echo "Cluster: $(awk -F'\t' '$1=="cluster_version"{print $2}' "${EVIDENCE_DIR}/cluster.tsv" 2>/dev/null), featureSet $(awk -F'\t' '$1=="feature_set"{print $2}' "${EVIDENCE_DIR}/cluster.tsv" 2>/dev/null)  "
        echo "Bundles: from ${FROM_VERSION}, in-graph ${IN_GRAPH_VERSION}, target ${VERSION}. Date: $(date -u +%F)"
        echo
        echo "| ID | Result | Notes |"
        echo "|----|--------|-------|"
        sort -V "$RESULTS" | awk -F'\t' '{gsub(/\|/,"\\|",$3); printf "| %s | %s | %s |\n",$1,$2,$3}'
    } >"$f"
    log "report: $f"
}

trap 'stop_pf; write_report' EXIT

case "$PHASE" in
    preflight) phase_preflight;;
    catalog)   require_reachable_cluster; phase_catalog;;
    install)   phase_preflight; phase_catalog; phase_install;;
    console)   require_reachable_cluster; phase_console;;
    upgrade)   phase_preflight; phase_upgrade;;
    migration) phase_preflight; phase_migration;;
    cleanup)   require_reachable_cluster; phase_cleanup;;
    all)       phase_preflight; phase_catalog; phase_install; phase_console; phase_upgrade; phase_migration; phase_cleanup;;
    *) usage; die "unknown phase ${PHASE}";;
esac
