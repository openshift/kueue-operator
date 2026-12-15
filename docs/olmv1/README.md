# OLMv1 Lifecycle Management Walkthrough

Step-by-step procedures for the OLMv1 lifecycle test scenarios defined in
[docs/plans/features/olmv1.md](../plans/features/olmv1.md). Each section
maps to a scenario ID in the test plan. Apply the numbered YAML manifests
from this directory where referenced; inline YAML is used only for
scenario-specific variations.

| Manifest | Resource |
|----------|----------|
| `00-clustercatalog.yaml` | Custom `ClusterCatalog` pointing to the FBC image |
| `01-clusterextension.yaml` | `ClusterExtension` with explicit namespace and version 1.5.1 |
| `02-cert-manager-extension.yaml` | cert-manager `ClusterExtension` prerequisite |
| `03-kueue-cr.yaml` | `Kueue` CR (`metadata.name: cluster`) |
| `04-clusterextension-upgrade.yaml` | `ClusterExtension` pinned to 1.4.4 for upgrade testing |

## Prerequisites

```bash
# Verify OpenShift 5.x nightly with TechPreviewNoUpgrade
oc get clusterversion -o jsonpath='{.items[0].status.desired.version}'
oc get featuregate cluster -o jsonpath='{.spec.featureSet}' | grep -qx TechPreviewNoUpgrade

# Install the Red Hat cert-manager operator (stable-v1 channel).
# OLMv1 does not resolve operator dependencies automatically — unlike OLMv0,
# which pulled in cert-manager via the CSV's `required` field.
oc create namespace cert-manager-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 02-cert-manager-extension.yaml

oc wait clusterextension openshift-cert-manager-operator \
  --for=condition=Installed --timeout=300s

# Assert cert-manager CRDs are established
oc wait crd certificates.cert-manager.io --for=condition=Established --timeout=60s
oc wait crd issuers.cert-manager.io --for=condition=Established --timeout=60s
```

## 1. Install / Uninstall

### OLMV1-001: Create ClusterCatalog

> **Note:** The built-in `openshift-redhat-operators` ClusterCatalog already serves the
> `kueue-operator` package. Creating a custom catalog is optional and only needed to test
> catalog creation itself. If both catalogs exist, pin resolution in ClusterExtensions
> using `spec.source.catalog.selector.matchLabels: {olm.operatorframework.io/metadata.name: kueue-catalog}`.

```bash
oc apply -f 00-clustercatalog.yaml

# Assert the catalog reaches Serving condition
oc wait clustercatalog kueue-catalog --for=condition=Serving --timeout=60s

# Assert Serving status is True
oc get clustercatalog kueue-catalog \
  -o jsonpath='{.status.conditions[?(@.type=="Serving")].status}' | grep -qx True

# Assert lastUnpacked timestamp is populated
test -n "$(oc get clustercatalog kueue-catalog -o jsonpath='{.status.lastUnpacked}')"

# Clean up the custom catalog to avoid resolution ambiguity in subsequent tests
# (subsequent tests use the built-in openshift-redhat-operators catalog)
oc delete clustercatalog kueue-catalog
```

### OLMV1-001b: Verify bundle CSV compatibility with OLMv1

> **Purpose:** The kueue-operator bundle must declare only `AllNamespaces` install mode
> and contain no `dependencies`, `apiservicedefinitions`, `webhookdefinitions`, or
> `OperatorConditions` in its CSV. OLMv1 validates install mode, dependencies, API services,
> and webhooks at install time (OperatorConditions are never checked). These grep assertions
> catch future bundle changes that could break OLMv1 compatibility.

```bash
# Render the kueue-operator bundle metadata from the catalog
CATALOG_URL=$(oc get clustercatalog openshift-redhat-operators \
  -o jsonpath='{.status.urls.base}')

# Extract the latest kueue-operator bundle's CSV properties
BUNDLE_CSV=$(curl -sk "${CATALOG_URL}/api/v1/all" | \
  jq -r '[.[] | select(.schema == "olm.bundle" and .package == "kueue-operator")] | last | .properties[] | select(.type == "olm.csv.metadata") | .value')

# Assert AllNamespaces is a supported install mode
echo "$BUNDLE_CSV" | jq -e '.installModes[] | select(.supported == true and .type == "AllNamespaces")' > /dev/null

# Assert only AllNamespaces is supported (count == 1)
test "$(echo "$BUNDLE_CSV" | jq '[.installModes[] | select(.supported == true)] | length')" -eq 1

# Assert no API service definitions
echo "$BUNDLE_CSV" | jq -e '.apiservicedefinitions == {} or .apiservicedefinitions == null' > /dev/null

# Assert no package dependencies
BUNDLE_JSON=$(curl -sk "${CATALOG_URL}/api/v1/all" | \
  jq -r '[.[] | select(.schema == "olm.bundle" and .package == "kueue-operator")] | last')
test "$(echo "$BUNDLE_JSON" | grep -c '"olm.package.required"')" -eq 0

# Assert no webhook definitions
test "$(echo "$BUNDLE_JSON" | grep -c '"olm.webhookdefinitions"')" -eq 0

# Assert no OperatorConditions (OLMv1 never checks these)
oc get operatorcondition -n openshift-kueue-operator 2>&1 | grep -q "not found\|No resources"
```

### OLMV1-002: Create namespace and install with explicit version

```bash
# Create the target namespace (must pre-exist)
oc create namespace openshift-kueue-operator

# Install with explicit namespace and version
oc apply -f 01-clusterextension.yaml

# Assert the operator reaches Installed condition
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Assert the installed version is exactly 1.5.1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.5\.1'
```

### OLMV1-002b: Install WITHOUT cert-manager — dependency failure (negative test)

> **Purpose:** OLMv1 does not resolve operator dependencies automatically. Under OLMv0,
> cert-manager was pulled in via the CSV's `required` field. With OLMv1, if a user forgets
> to install cert-manager before Kueue, the ClusterExtension still reports `Installed`
> (OLMv1 does not validate runtime dependencies), but the Kueue CR will fail to reconcile
> because cert-manager CRDs are missing.

```bash
# Precondition: cert-manager is NOT installed
oc delete clusterextension openshift-cert-manager-operator --ignore-not-found
oc delete clusterextension kueue-operator --ignore-not-found

# Wait for cert-manager CRDs to be removed
sleep 15
! oc get crd certificates.cert-manager.io 2>/dev/null

# Create namespace and install Kueue WITHOUT cert-manager
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 01-clusterextension.yaml

# Assert OLMv1 reports Installed even without cert-manager
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Create the Kueue CR — this is where the dependency failure surfaces
oc apply -f 03-kueue-cr.yaml

# Assert the Kueue CR is NOT Available — cert-manager CRDs are missing
sleep 30
AVAILABLE=$(oc get kueue cluster \
  -o jsonpath='{.status.conditions[?(@.type=="Available")].status}' 2>/dev/null)
test "$AVAILABLE" != "True"

# Assert Degraded condition references missing cert-manager resources
oc get kueue cluster \
  -o jsonpath='{.status.conditions[?(@.type=="Degraded")].message}' | grep -qi "cert-manager\|certificate\|issuer"

# Clean up
oc delete kueue cluster --ignore-not-found --timeout=30s || \
  oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'
oc delete clusterextension kueue-operator --ignore-not-found

# Re-install cert-manager for subsequent tests (see Prerequisites)
oc create namespace cert-manager-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 02-cert-manager-extension.yaml
oc wait clusterextension openshift-cert-manager-operator \
  --for=condition=Installed --timeout=300s
```

### OLMV1-003: Verify operator deployment and CRDs

```bash
# Assert operator pods are Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s

# Assert CRD is Established
oc wait crd kueues.kueue.openshift.io --for=condition=Established --timeout=60s

# Create the Kueue CR
oc apply -f 03-kueue-cr.yaml

# Assert the Kueue CR reaches Available
oc wait kueue cluster --for=condition=Available --timeout=120s

# Assert Available status is True
oc get kueue cluster \
  -o jsonpath='{.status.conditions[?(@.type=="Available")].status}' | grep -qx True
```

### OLMV1-004: Install without explicit namespace (OLM-managed namespace)

```bash
# Precondition: namespace and extension must NOT exist
oc delete namespace openshift-kueue-operator --ignore-not-found
oc delete clusterextension kueue-operator --ignore-not-found

# Create ClusterExtension without spec.namespace
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-default-ns
spec:
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-default-ns \
  --for=condition=Installed --timeout=300s

# Assert OLM created the namespace from bundle metadata
oc get namespace openshift-kueue-operator -o jsonpath='{.status.phase}' | grep -qx Active

# Assert the OLM-managed owner label is present
oc get namespace openshift-kueue-operator \
  -o jsonpath='{.metadata.labels.olm\.operatorframework\.io/owner-name}' \
  | grep -qx kueue-operator-default-ns

# Assert operator pods are Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s

# Assert namespace is DELETED on uninstall (OLM-managed)
oc delete clusterextension kueue-operator-default-ns
oc wait namespace openshift-kueue-operator --for=delete --timeout=60s
```

**Negative case: Pre-existing namespace causes ObjectCollision**

```bash
# Create the namespace before the ClusterExtension
oc create namespace openshift-kueue-operator

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-collision
spec:
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Assert Progressing condition shows Retrying with ObjectCollision
sleep 30
oc get clusterextension kueue-operator-collision \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].reason}' | grep -qx Retrying
oc get clusterextension kueue-operator-collision \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].message}' | grep -qi collision

# Clean up
oc delete clusterextension kueue-operator-collision --ignore-not-found
oc delete namespace openshift-kueue-operator --ignore-not-found
```

### OLMV1-005: Install without explicit version

```bash
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-no-version
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-no-version \
  --for=condition=Installed --timeout=300s

# Assert a version was resolved (non-empty)
RESOLVED=$(oc get clusterextension kueue-operator-no-version \
  -o jsonpath='{.status.install.bundle.version}')
test -n "$RESOLVED"
echo "Resolved version: $RESOLVED"

# Clean up
oc delete clusterextension kueue-operator-no-version
```

### OLMV1-006: Namespace immutability

```bash
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-immutable
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-immutable \
  --for=condition=Installed --timeout=300s

# Assert patching the namespace is rejected (non-zero exit)
! oc patch clusterextension kueue-operator-immutable \
  --type=merge -p '{"spec":{"namespace":"different-namespace"}}' 2>/dev/null

# Clean up
oc delete clusterextension kueue-operator-immutable
```

### OLMV1-007: Non-existent namespace

```bash
oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-bad-ns
spec:
  namespace: this-namespace-does-not-exist
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

# Assert Progressing condition shows Retrying with namespace error
sleep 30
oc get clusterextension kueue-operator-bad-ns \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].reason}' | grep -qx Retrying
oc get clusterextension kueue-operator-bad-ns \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].message}' | grep -qi namespace

# Clean up
oc delete clusterextension kueue-operator-bad-ns
```

### OLMV1-008: serviceAccount deprecation

```bash
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -

oc apply -f - <<EOF
apiVersion: olm.operatorframework.io/v1
kind: ClusterExtension
metadata:
  name: kueue-operator-no-sa
spec:
  namespace: openshift-kueue-operator
  source:
    sourceType: Catalog
    catalog:
      packageName: kueue-operator
      version: "1.5.1"
  install:
    preflight:
      crdUpgradeSafety:
        enforcement: None
EOF

oc wait clusterextension kueue-operator-no-sa \
  --for=condition=Installed --timeout=300s

# Assert operator pods are Ready without serviceAccount
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s

# Clean up
oc delete clusterextension kueue-operator-no-sa
```

### OLMV1-009: Uninstall (proper ordering)

```bash
# Install the operator
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 01-clusterextension.yaml

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Create and verify Kueue CR
oc apply -f 03-kueue-cr.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s

# Step 1: Delete workloads and queues first
oc delete workloads.kueue.x-k8s.io --all --all-namespaces --ignore-not-found
oc delete localqueues --all --all-namespaces --ignore-not-found
oc delete clusterqueues --all --ignore-not-found

# Step 2: Delete the Kueue CR
oc delete kueue cluster
oc wait kueue cluster --for=delete --timeout=180s

# Step 3: Delete the ClusterExtension
oc delete clusterextension kueue-operator
oc wait clusterextension kueue-operator --for=delete --timeout=120s

# Assert operator pods are gone
! oc get pods -n openshift-kueue-operator -l name=openshift-kueue-operator \
  -o name 2>/dev/null | grep -q .

# Assert kueues.kueue.openshift.io CRD is removed (OLM-owned)
! oc get crd kueues.kueue.openshift.io 2>/dev/null

# Assert operand-created kueue.x-k8s.io CRDs REMAIN
oc wait crd clusterqueues.kueue.x-k8s.io --for=condition=Established --timeout=10s

# Assert namespace is preserved (explicitly created with spec.namespace)
oc get namespace openshift-kueue-operator -o jsonpath='{.status.phase}' | grep -qx Active
```

### OLMV1-009b: Delete ClusterExtension with CR present — stranded finalizer

> **Finding:** When the ClusterExtension is deleted before the Kueue CR, the extension
> resource itself is removed immediately — OLM does not block on the CR. However, the
> operator is now gone, so nothing can process the `kueue.openshift.io/finalizer` on the
> Kueue CR. The CR enters `Terminating` state and stays there.
>
> **Recovery:** Patch the finalizer away:
> `oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'`

```bash
# Install the operator
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 01-clusterextension.yaml

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Create the Kueue CR
oc apply -f 03-kueue-cr.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s

# Delete ClusterExtension WITHOUT deleting the CR first (incorrect order)
oc delete clusterextension kueue-operator

# Assert ClusterExtension is gone
! oc get clusterextension kueue-operator 2>/dev/null

# Assert the Kueue CR has a stranded finalizer
oc get kueue cluster -o jsonpath='{.metadata.finalizers}' | grep -q 'kueue.openshift.io/finalizer'

# Attempt to delete the CR — it enters Terminating but stays stuck
oc delete kueue cluster --timeout=30s || true

# Assert deletionTimestamp is set (CR is Terminating)
test -n "$(oc get kueue cluster -o jsonpath='{.metadata.deletionTimestamp}')"

# Assert kueues.kueue.openshift.io CRD stays (owned by Terminating CR)
oc get crd kueues.kueue.openshift.io -o jsonpath='{.metadata.name}' | grep -q kueues

# Recovery: patch the finalizer away
oc patch kueue cluster --type=merge -p '{"metadata":{"finalizers":null}}'
sleep 5

# Assert CR deletion completed
! oc get kueue cluster 2>/dev/null

# Assert CRD is removed now that the owning CR is gone
! oc get crd kueues.kueue.openshift.io 2>/dev/null
```

### OLMV1-010: Reinstall after uninstall

> **Note:** Depends on a clean OLMV1-009 uninstall. If the previous uninstall left
> residual objects, reinstall may fail with `ObjectCollision`. Delete colliding objects
> from the ClusterObjectSet status before retrying.

```bash
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 01-clusterextension.yaml

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Assert clean reinstall — pods Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s

# Assert CRD is re-registered
oc wait crd kueues.kueue.openshift.io --for=condition=Established --timeout=60s

# If ObjectCollision occurs, check ClusterObjectSet for colliding objects:
# oc get clusterobjectset -l olm.operatorframework.io/owner-name=kueue-operator -o yaml
# Delete the listed colliding objects, then wait for Installed condition

# Clean up
oc delete clusterextension kueue-operator
```

## 2. Console Verification (Manual — TechPreview)

### Prerequisites

```bash
# Assert TechPreviewNoUpgrade is enabled (required for console UI)
oc get featuregate cluster -o jsonpath='{.spec.featureSet}' | grep -qx TechPreviewNoUpgrade

# Install the operator via OLMv1 (use steps from OLMV1-001 and OLMV1-002)
# Obtain the console URL
CONSOLE_URL=$(oc whoami --show-console)
echo "Console URL: $CONSOLE_URL"
```

### OLMV1-011: Cluster extensions tab visibility

1. Open the OpenShift console URL in a browser
2. Navigate to the "Cluster extensions" section or directly visit:
   `<console-url>/k8s/cluster/olm.operatorframework.io~v1~ClusterExtension`
3. **Assert**: The page renders without errors and lists the installed `kueue-operator` ClusterExtension
4. **Assert**: The table shows the extension name, installed version, and status

### OLMV1-012: ClusterExtension details page

1. From the Cluster extensions list, click on `kueue-operator`
2. **Assert**: The details page shows:
   - Conditions: `Installed` = True, `Progressing` = False
   - Installed version matching the pinned `spec.source.catalog.version`
   - Resolved source catalog reference
   - Target namespace (`openshift-kueue-operator`)
3. **Assert**: All status fields are populated and consistent with:
   ```bash
   oc get clusterextension kueue-operator -o jsonpath='{.status.conditions}' | jq .
   ```

### OLMV1-013: ClusterCatalog visibility

1. Navigate to the catalog list page in the console (if available under TechPreview)
2. **Assert**: The `openshift-redhat-operators` ClusterCatalog (built-in) is listed with:
   - `Serving` status = True
   - Image reference matching `spec.source.image.ref`
3. **Assert**: Status matches:
   ```bash
   oc get clustercatalog openshift-redhat-operators \
     -o jsonpath='{.status.conditions[?(@.type=="Serving")].status}' | grep -qx True
   ```

## 3. Upgrades (OLMv1-to-OLMv1)

> **Note:** All upgrades in this section are within the OLMv1 framework — both the starting
> and target versions are OLMv1 installations. The 1.4.4 and 1.4.5 versions are installed
> via OLMv1 `ClusterExtension`, not via OLMv0 `Subscription`. For OLMv0-to-OLMv1
> migration (which changes the management framework itself), see
> [4. OLMv0 to OLMv1 Migration](#4-olmv0-to-olmv1-migration).

### Prerequisites

```bash
# Install an older version of the operator to test OLMv1-to-OLMv1 upgrades
oc create namespace openshift-kueue-operator --dry-run=client -o yaml | oc apply -f -
oc apply -f 04-clusterextension-upgrade.yaml

oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Assert starting version is 1.4.4
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.4\.4'
```

### OLMV1-014: In-graph upgrade by patching version (1.4.4 -> 1.4.5)

```bash
# Patch the version to trigger an in-graph upgrade (same channel)
# kueue-operator.v1.4.5 skips 1.4.0-1.4.4 in stable-v1.4
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.4.5"}}}}'

# Assert the upgrade completes
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Assert the new version is 1.4.5
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.4\.5'
```

### OLMV1-015: Cross-channel upgrade rejected under CatalogProvided (1.4.5 -> 1.5.1)

```bash
# After OLMV1-014, the operator is at 1.4.5
# Attempt cross-channel upgrade to 1.5.1 with CatalogProvided (default)
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.5.1","upgradeConstraintPolicy":"CatalogProvided"}}}}'

# Assert upgrade is rejected — Progressing=True with reason=Retrying
sleep 30
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].status}' | grep -qx True
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].reason}' | grep -qx Retrying

# Assert the operator remains at the previous version
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.4\.5'

# Reset version back to 1.4.5 to clear the error state
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"version":"1.4.5"}}}}'
```

### OLMV1-017: CRD upgrade safety — Strict blocks 1.4.5 -> 1.5.1

> **Finding:** From 1.4.5, Strict enforcement blocks the upgrade to 1.5.1. The v1.5.1
> bundle adds a CEL validation rule to `spec.config.resources.deviceClassMappings` — a
> field that already exists in the 1.4 CRD. OLM treats adding a CEL rule to an existing
> field as an unsafe CRD change.
>
> **Customer impact:** `Strict` is the default when `spec.install.preflight` is omitted.
> A customer on 1.4.x needs **both** `upgradeConstraintPolicy: SelfCertified` **and**
> `crdUpgradeSafety.enforcement: None` to reach 1.5.1.

```bash
# After OLMV1-015, the operator is at 1.4.5 with CatalogProvided
# Apply SelfCertified (bypass channel constraints) + Strict + version 1.5.1
oc patch clusterextension kueue-operator --type=merge -p \
  '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"Strict"}}},"source":{"catalog":{"upgradeConstraintPolicy":"SelfCertified","version":"1.5.1"}}}}'

# Assert upgrade is blocked by Strict CRD safety enforcement
sleep 30
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].status}' | grep -qx True
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].reason}' | grep -qx Retrying

# Assert message contains the deviceClassMappings CEL rule error
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].message}' \
  | grep -q 'deviceClassMappings'

# Assert version is unchanged
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.4\.5'
```

### OLMV1-016: Upgrade with SelfCertified + enforcement: None (1.4.5 -> 1.5.1)

> **Note:** Follows OLMV1-017. The extension already has `SelfCertified` and
> `version: "1.5.1"` from the 017 patch. Only enforcement needs to change.
> This validates both cross-channel upgrade and enforcement: None.

```bash
# Switch enforcement from Strict to None
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"None"}}}}}'

# Assert upgrade completes
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Assert version is now 1.5.1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.5\.1'
```

### OLMV1-019: Downgrade attempt is rejected

```bash
# Attempt downgrade from 1.5.1 to 1.4.4 with CatalogProvided
oc patch clusterextension kueue-operator \
  --type=merge \
  -p '{"spec":{"source":{"catalog":{"upgradeConstraintPolicy":"CatalogProvided","version":"1.4.4"}}}}'

# Assert Progressing=True with reason=Retrying
sleep 30
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].status}' | grep -qx True
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")].reason}' | grep -qx Retrying

# Assert the operator remains at 1.5.1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -qx '1\.5\.1'
```

### OLMV1-020: Post-upgrade operator functionality

```bash
# After a successful version upgrade (from OLMV1-014 or OLMV1-016), verify functionality

# Assert operator pods are Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s

# Create/verify Kueue CR
oc apply -f 03-kueue-cr.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s

# Assert Available status is True
oc get kueue cluster \
  -o jsonpath='{.status.conditions[?(@.type=="Available")].status}' | grep -qx True

# Assert kueue-controller-manager is Ready
oc wait pod -n openshift-kueue-operator \
  -l control-plane=controller-manager \
  --for=condition=Ready --timeout=120s

# Submit a concrete Job and verify Workload resource is created
oc create namespace test-post-upgrade --dry-run=client -o yaml | oc apply -f -
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ResourceFlavor
metadata:
  name: test-flavor
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ClusterQueue
metadata:
  name: test-cq
spec:
  resourceGroups:
  - coveredResources: ["cpu", "memory"]
    flavors:
    - name: test-flavor
      resources:
      - name: cpu
        nominalQuota: 1
      - name: memory
        nominalQuota: 1Gi
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: LocalQueue
metadata:
  name: test-lq
  namespace: test-post-upgrade
spec:
  clusterQueue: test-cq
EOF
oc apply -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: test-post-upgrade-job
  namespace: test-post-upgrade
  labels:
    kueue.x-k8s.io/queue-name: test-lq
spec:
  template:
    spec:
      containers:
      - name: test
        image: registry.access.redhat.com/ubi9/ubi-minimal:latest
        command: ["sleep", "5"]
        resources:
          requests:
            cpu: 100m
            memory: 128Mi
      restartPolicy: Never
EOF

# Assert a Workload resource was created for the Job
sleep 10
WORKLOAD_COUNT=$(oc get workloads.kueue.x-k8s.io -n test-post-upgrade -o name | wc -l)
test "$WORKLOAD_COUNT" -ge 1

# Clean up test resources
oc delete job test-post-upgrade-job -n test-post-upgrade --ignore-not-found
oc delete localqueue test-lq -n test-post-upgrade --ignore-not-found
oc delete clusterqueue test-cq --ignore-not-found
oc delete resourceflavor test-flavor --ignore-not-found
oc delete namespace test-post-upgrade --ignore-not-found
```

## 4. OLMv0 to OLMv1 Migration

### Prerequisites

```bash
# Start with an OLMv0-installed Kueue operator
# Assert OLMv0 resources exist
oc get subscription -n openshift-kueue-operator kueue-operator -o name | grep -q subscription
oc get csv -n openshift-kueue-operator -o name | grep -q clusterserviceversion
oc get operatorgroup -n openshift-kueue-operator -o name | grep -q operatorgroup

# Create a Kueue CR and test workloads to verify preservation
oc apply -f 03-kueue-cr.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s
```

### OLMV1-M1: Manual migration

> **Important:** Do NOT delete the `redhat-operators` CatalogSource. The built-in
> `openshift-redhat-operators` ClusterCatalog already serves the package for OLMv1.
>
> **Warning:** The backup in Step 1 is **mandatory**, not optional. Step 5 may require
> deleting `kueues.kueue.openshift.io` CRD to resolve collisions, which cascade-deletes
> any remaining Kueue CR.

```bash
# Step 1: Back up and delete the Kueue CR while the OLMv0 operator is still running
oc get kueue cluster -o yaml > /tmp/kueue-cr-backup.yaml
oc delete kueue cluster --wait --timeout=180s
# --wait confirms the finalizer was processed while the OLMv0 operator was still running

# Step 2: Record the current CSV and delete OLMv0 resources
CURRENT_CSV=$(oc get subscription kueue-operator \
  -n openshift-kueue-operator \
  -o jsonpath='{.status.currentCSV}')
echo "Current CSV: $CURRENT_CSV"

oc delete subscription kueue-operator -n openshift-kueue-operator
oc delete csv "$CURRENT_CSV" -n openshift-kueue-operator
oc delete operatorgroup -n openshift-kueue-operator --all

# Step 3: Wait for OLMv0 operator pods to terminate
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=delete --timeout=120s

# Step 4: Create OLMv1 ClusterExtension
oc apply -f 01-clusterextension.yaml

# Step 5: Resolve ObjectCollisions in a loop
# Collisions appear one phase at a time — fixing one reveals the next.
# Known colliding objects on 1.5.1:
#   - customresourcedefinitions/kueues.kueue.openshift.io
#   - clusterroles/kueue-batch-admin-role
#   - clusterroles/kueue-batch-user-role
# WARNING: Deleting kueues.kueue.openshift.io CRD cascade-deletes any remaining Kueue CR.

# List colliding objects:
oc get clusterobjectset -o json | jq -r '.items[].status.observedPhases[]?.objectDetails[]?
  | select(.messages[]? | test("collision")) | [.resource, .name] | join("/")' | sort -u

# Delete each colliding object, then recheck:
# oc delete <resource>/<name>
# Re-run the jq command above after each round until no collisions remain.

# Step 6: Assert Installed condition
oc wait clusterextension kueue-operator \
  --for=condition=Installed --timeout=300s

# Step 7: Restore the Kueue CR from backup
oc apply -f /tmp/kueue-cr-backup.yaml
oc wait kueue cluster --for=condition=Available --timeout=120s

# Step 8: Assert operator is running under OLMv1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}' | grep -q '1\.'

oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```

### OLMV1-M2: Manual migration preserves data

```bash
# After completing OLMV1-M1, assert data is preserved

# Assert Kueue CR is Available (restored from backup)
oc wait kueue cluster --for=condition=Available --timeout=120s
oc get kueue cluster \
  -o jsonpath='{.status.conditions[?(@.type=="Available")].status}' | grep -qx True

# Assert the restored CR has the correct spec
oc get kueue cluster -o jsonpath='{.spec.managementState}' | grep -qx Managed
oc get kueue cluster -o jsonpath='{.spec.config.integrations.frameworks}' | grep -q BatchJob

# Assert ClusterQueues survive untouched
CQ_COUNT=$(oc get clusterqueues -o name 2>/dev/null | wc -l)
echo "ClusterQueues: $CQ_COUNT"

# Assert LocalQueues survive untouched
LQ_COUNT=$(oc get localqueues --all-namespaces -o name 2>/dev/null | wc -l)
echo "LocalQueues: $LQ_COUNT"
```

### OLMV1-M3: CLI tool — convert (OLMv0 -> OLMv1)

> **Note:** The `migrate-operators-v0-to-v1` CLI binary is built from the `library-olm`
> main branch. The official release via [OCPSTRAT-2693](https://redhat.atlassian.net/browse/OCPSTRAT-2693)
> is still pending.

```bash
# Precondition: OLMv0-installed Kueue operator is running
oc get subscription -n openshift-kueue-operator kueue-operator -o name | grep -q subscription

# Run the CLI convert command (~25 seconds)
migrate-operators-v0-to-v1 convert kueue-operator \
  -n openshift-kueue-operator

# Assert the ClusterExtension reaches Installed (~20s after convert)
oc wait clusterextension kueue-operator-migrate \
  --for=condition=Installed --timeout=120s

# Assert installed version is populated
INSTALLED_VERSION=$(oc get clusterextension kueue-operator-migrate \
  -o jsonpath='{.status.install.bundle.version}')
test -n "$INSTALLED_VERSION"
echo "Installed version: $INSTALLED_VERSION"

# Assert OLMv0 Subscription is removed
! oc get subscription -n openshift-kueue-operator kueue-operator 2>/dev/null

# Assert operator pods are Ready under OLMv1
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```

### OLMV1-M4: CLI tool — rollback (OLMv1 -> OLMv0)

> **Note:** The rollback command takes the **ClusterExtension name** (`kueue-operator-migrate`),
> NOT the operator name. The `--acknowledge-installed` flag is required.

```bash
# Precondition: OLMV1-M3 convert has been completed
oc get clusterextension kueue-operator-migrate -o name | grep -q clusterextension

# Run the CLI rollback command (~12 seconds)
migrate-operators-v0-to-v1 rollback kueue-operator-migrate \
  -n openshift-kueue-operator \
  --acknowledge-installed

# Assert OLMv0 resources are restored
oc get subscription -n openshift-kueue-operator kueue-operator \
  -o name | grep -q subscription

# Assert the ClusterExtension is removed
! oc get clusterextension kueue-operator-migrate 2>/dev/null

# Assert operator pods are Ready under OLMv0
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```

### OLMV1-M5: CLI tool — re-convert after rollback

> **Note:** Verifies the CLI tool is idempotent after a rollback.

```bash
# Precondition: OLMV1-M4 rollback has been completed
oc get subscription -n openshift-kueue-operator kueue-operator \
  -o name | grep -q subscription

# Re-run the same convert command as OLMV1-M3
migrate-operators-v0-to-v1 convert kueue-operator \
  -n openshift-kueue-operator

# Assert the ClusterExtension reaches Installed again
oc wait clusterextension kueue-operator-migrate \
  --for=condition=Installed --timeout=120s

# Assert OLMv0 Subscription is removed again
! oc get subscription -n openshift-kueue-operator kueue-operator 2>/dev/null

# Assert operator pods are Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```

### OLMV1-M6: CLI tool — cleanup

> **Note:** Removes the MigrationTarget CR. Final step after a successful convert when
> rollback is no longer needed.

```bash
# Precondition: OLMV1-M3 or OLMV1-M5 convert has been completed
oc get clusterextension kueue-operator-migrate -o name | grep -q clusterextension

# Run the CLI cleanup command (~15 seconds)
migrate-operators-v0-to-v1 cleanup kueue-operator-migrate \
  -n openshift-kueue-operator

# Assert ClusterExtension still exists (cleanup only removes MigrationTarget)
oc get clusterextension kueue-operator-migrate -o name | grep -q clusterextension

# Assert operator pods are still Ready
oc wait pod -n openshift-kueue-operator \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```

### OLMV1-M7: AllNamespaces install mode preservation and OperatorGroup behavior

> **Note:** After CLI `convert` (OLMV1-M3), the OperatorGroup **remains** by default.
> Pass `--delete-operatorgroup` to remove it. After manual migration (OLMV1-M1), no
> OperatorGroup exists (explicitly deleted).

```bash
# After migration (OLMV1-M1 or OLMV1-M3), verify install mode

# Check OperatorGroup status:
# - After manual migration (OLMV1-M1): No OperatorGroup expected
# - After CLI convert (OLMV1-M3): OperatorGroup may remain (harmless)

# Assert no olm.targetNamespaces annotation (confirms cluster-wide scope)
! oc get deployment -n openshift-kueue-operator -o yaml 2>/dev/null | grep -q olm.targetNamespaces

# Assert operator watches all namespaces: create resources in a different namespace
oc create namespace test-olmv1-ns --dry-run=client -o yaml | oc apply -f -
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: ClusterQueue
metadata:
  name: test-cq-allns
spec:
  resourceGroups:
  - coveredResources: ["cpu", "memory"]
    flavors:
    - name: default-flavor
      resources:
      - name: cpu
        nominalQuota: 1
      - name: memory
        nominalQuota: 1Gi
EOF
oc apply -f - <<EOF
apiVersion: kueue.x-k8s.io/v1beta2
kind: LocalQueue
metadata:
  name: test-queue
  namespace: test-olmv1-ns
spec:
  clusterQueue: test-cq-allns
EOF

# Assert LocalQueue is created and reconciled (operator watches all namespaces)
sleep 10
test -n "$(oc get localqueue test-queue -n test-olmv1-ns -o jsonpath='{.status}')"

# Clean up
oc delete localqueue test-queue -n test-olmv1-ns
oc delete clusterqueue test-cq-allns
oc delete namespace test-olmv1-ns
```

### OLMV1-M8: Migration with custom namespace

```bash
# If the OLMv0 install used a custom namespace, verify migration maps it correctly

# IMPORTANT: Record the OLMv0 namespace BEFORE deleting the Subscription
OLMV0_NS=$(oc get subscription -A \
  -o jsonpath='{range .items[?(@.spec.name=="kueue-operator")]}{.metadata.namespace}{end}')
test -n "$OLMV0_NS"
echo "OLMv0 namespace: $OLMV0_NS"

# Assert the OLMv0 label exists on the namespace
oc get namespace "$OLMV0_NS" --show-labels | grep -q "operators.coreos.com/kueue-operator"

# Perform migration using OLMV1-M1 procedure with the recorded namespace
# (back up CR, delete OLMv0 resources, create ClusterExtension, resolve collisions)

# Assert post-migration ClusterExtension namespace matches the original
oc get clusterextension kueue-operator \
  -o jsonpath='{.spec.namespace}' | grep -qx "$OLMV0_NS"

# Assert operator is running in the original namespace
oc wait pod -n "$OLMV0_NS" \
  -l name=openshift-kueue-operator \
  --for=condition=Ready --timeout=120s
```
