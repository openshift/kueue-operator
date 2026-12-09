# Upgrading kueue-operator from 1.4.z to 1.5.z with OLMv1

This note covers upgrading a kueue-operator that was installed with an OLMv1
`ClusterExtension` (OpenShift 5.x).

With the default `ClusterExtension` settings:

- Upgrades within 1.4.z work.
- An upgrade from 1.4.z to 1.5.z is blocked. You must override two settings
  for that one upgrade.

## Why the default settings block the upgrade

1. **The release channels aren't connected.** The `stable-v1.3`, `stable-v1.4`
   and `stable-v1.5` channels have no upgrade edges between them. Under the
   default `upgradeConstraintPolicy: CatalogProvided`, a request for 1.5.z
   fails, and the `Progressing` condition reports `reason=Retrying` with:

   ```
   no bundles found ... matching version "1.5.1"
   ```

   The fix is `upgradeConstraintPolicy: SelfCertified`, which tells OLM to
   ignore the catalog's upgrade graph.

2. **The default CRD upgrade safety check rejects 1.5.z.** 1.5 adds a CEL
   validation rule to a field of `kueues.kueue.openshift.io` that already
   exists in 1.4:
   `spec.config.resources.deviceClassMappings[].sources[]`. The rule is
   "capacity is required when type is Capacity, and forbidden otherwise".
   OLM's default `crdUpgradeSafety` enforcement, `Strict`, treats a new rule
   on an existing field as unsafe. It rejects the upgrade even under
   `SelfCertified`. The extension stays on 1.4.z, and `Progressing` reports
   `reason=Retrying` with:

   ```
   validating upgrade for CRD "kueues.kueue.openshift.io": v1:
   ^.spec.config.resources.deviceClassMappings.items.sources.items: unhandled: unhandled changes found
   ```

   The fix is `crdUpgradeSafety.enforcement: None`.

   With enforcement off, nothing checks an existing Kueue CR against the new
   rule. A CR that breaks the rule would be rejected the next time it is
   updated. Before upgrading, check whether your Kueue CR sets
   `deviceClassMappings`. If it does, make sure every `sources` entry follows
   the rule.

Upgrades from 1.3.z to 1.5.z don't hit the CRD check, because 1.3 doesn't
have the field. They still need `SelfCertified`.

## Procedure

The examples assume a `ClusterExtension` named `kueue-operator`.

### 1. Upgrade to the latest 1.4.z

`kueue-operator.v1.4.5` skips 1.4.0–1.4.4 in `stable-v1.4`. With the default
settings, any 1.4.z install can go straight to 1.4.5:

```bash
oc patch clusterextension kueue-operator --type=merge -p \
  '{"spec":{"source":{"catalog":{"version":"1.4.5"}}}}'
```

### 2. Check the current state

```bash
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.install.bundle.version}{"\n"}'
oc get kueue cluster -o jsonpath='{.spec.config.resources.deviceClassMappings}{"\n"}'
```

### 3. Upgrade to 1.5.z

```bash
oc patch clusterextension kueue-operator --type=merge -p \
  '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"None"}}},"source":{"catalog":{"upgradeConstraintPolicy":"SelfCertified","version":"1.5.1"}}}}'
```

### 4. Verify

The `Installed` condition can report success before the upgrade has started.
Wait for the installed bundle version to change instead:

```bash
oc wait clusterextension kueue-operator --timeout=10m \
  --for=jsonpath='{.status.install.bundle.version}'=1.5.1
oc get clusterextension kueue-operator \
  -o jsonpath='{.status.conditions[?(@.type=="Progressing")]}{"\n"}'
oc get kueue cluster -o jsonpath='{.status.conditions}{"\n"}'
```

ClusterQueues, LocalQueues and admitted Workloads are kept across the
upgrade.

### 5. Restore the default safety settings

`SelfCertified` and `enforcement: None` turn off OLM's upgrade-path and
CRD-compatibility checks. Once 1.5.z is installed, set both back to their
defaults, so that later 1.5.z upgrades are checked:

```bash
oc patch clusterextension kueue-operator --type=merge -p \
  '{"spec":{"install":{"preflight":{"crdUpgradeSafety":{"enforcement":"Strict"}}},"source":{"catalog":{"upgradeConstraintPolicy":"CatalogProvided"}}}}'
```

## Notes

- You can't downgrade from 1.5.z to 1.4.z. OLM rejects the request, and the
  extension stays on 1.5.z.
- Validated on OCP 5.1.0-0.nightly-2026-12-08-031021 (TechPreviewNoUpgrade)
  with the 1.4.4 → 1.4.5 → 1.5.1 path. See the OLMv1 test plan
  ([#3203](https://github.com/openshift/kueue-operator/pull/3203)).
  Step 5 was not part of that run.
