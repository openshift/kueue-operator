# ACM hub installation and console diagnostics

Use `oc --context="$CTX"` for every cluster command. Keep the approved context/API server pinned. All commands here are read-only; do not copy credentials or dump Secret resources.

## Installation stalls

```sh
oc --context="$CTX" get subscriptions.operators.coreos.com -A
oc --context="$CTX" get installplans.operators.coreos.com -A
oc --context="$CTX" get clusterserviceversions.operators.coreos.com -n "$NS"
oc --context="$CTX" get multiclusterhub -n "$NS" -o yaml
oc --context="$CTX" get multiclusterengines.multicluster.openshift.io -o yaml
oc --context="$CTX" get deployments,pods,pvc -n "$NS"
oc --context="$CTX" get events -n "$NS" --field-selector type=Warning --sort-by=.lastTimestamp
oc --context="$CTX" logs -n "$NS" deployment/multiclusterhub-operator --all-pods=true --tail=80
```

Find the engine target namespace from its resource/Subscription and collect equivalent deployment, pod, event, and operator log output there. Keep logs bounded and redact any sensitive values before sharing.

Common causes:

- **RequiresApproval:** Review only the InstallPlan referenced by the relevant fully qualified Subscription. Manual approval on the ACM Subscription is normally inherited by the generated engine Subscription, so both initial plans can need approval.
- **CSV NotFound during `oc wait`:** The plan has not created it yet. Poll for existence with a bounded deadline, then wait for Succeeded. Failures other than NotFound need investigation, not blind retries.
- **`subscriptions.apps.open-cluster-management.io ... not found`:** Wrong resource selected by an ambiguous short name. Use `subscriptions.operators.coreos.com`.
- **Transient service account not found or no conditions available:** Often initial creation ordering. Recheck current pods and conditions before treating an old event as an active failure.
- **Pending pods/PVCs:** Check scheduling events, worker requests/capacity, taints, storage classes, and PVC provisioning. Do not alter worker sizing or storage without authorization.
- **Image pull failures:** Inspect pod events and registry connectivity. Do not print pull secrets or bypass authentication.
- **Bundle resolution failures:** Inspect Subscription conditions, catalogs, selected channels, and existing installed operators. Never approve unrelated plans to try to unstick it.

On timeout, leave the installation in place, explain what succeeded and what remains, and propose the smallest fix. This skill does not authorize upgrades, removals, detachment, or rollback.

## Console plugin diagnostics

First check the installed configuration instead of assuming a navigation label:

```sh
oc --context="$CTX" get console.operator.openshift.io cluster -o jsonpath='{.spec.plugins}{"\n"}'
oc --context="$CTX" get consoleplugins.console.openshift.io acm mce -o yaml
oc --context="$CTX" get clusteroperator console
oc --context="$CTX" get pods -n openshift-console
oc --context="$CTX" logs -n openshift-console deployment/console --all-pods=true --since=10m --tail=80
```

For each plugin, get its backend coordinates:

```sh
PLUGIN='mce' # Repeat for acm.
SVC=$(oc --context="$CTX" get consoleplugin "$PLUGIN" -o jsonpath='{.spec.backend.service.name}')
PLUGIN_NS=$(oc --context="$CTX" get consoleplugin "$PLUGIN" -o jsonpath='{.spec.backend.service.namespace}')
PORT=$(oc --context="$CTX" get consoleplugin "$PLUGIN" -o jsonpath='{.spec.backend.service.port}')
BASE=$(oc --context="$CTX" get consoleplugin "$PLUGIN" -o jsonpath='{.spec.backend.service.basePath}')
```

If the OpenShift console container has curl and the service CA bundle at the path below, fetch the manifest **from that container**. This checks the console-to-plugin connection and TLS trust without disabling verification:

```sh
oc --context="$CTX" exec -n openshift-console deployment/console -- \
  curl --fail --silent --show-error --max-time 20 \
  --cacert /var/run/secrets/kubernetes.io/serviceaccount/service-ca.crt \
  "https://${SVC}.${PLUGIN_NS}.svc:${PORT}${BASE%/}/plugin-manifest.json" \
  | python3 -c 'import json,sys; p=json.load(sys.stdin); print(json.dumps({"name":p["name"],"version":p["version"],"dependencies":p.get("dependencies"),"navigation":[e for e in p["extensions"] if e["type"] in ("console.perspective","console.page/route")]},indent=2))'
```

If curl or that bundle path is unavailable, inspect the container's actual CA mounts and choose an equivalent verified request. Do not modify the console image or use `curl -k`. Also inspect backend endpoints, deployment logs, and network policies if unreachable.

The MCE manifest commonly defines the shared perspective. Its `console.perspective` extension's `properties.name` is the installed navigation label (possibly wrapped in translation syntax). Newer releases call it **Fleet management**; older ones can use **All Clusters**. The ACM manifest lists supported overview/welcome routes. Give users only verified labels and routes.

A 401 fetching `/api/plugins/...` from the public console without a browser session is expected authentication behavior, not proof that the plugin is broken. A successful internal backend check does not prove the user's browser has loaded the plugin. For remaining issues, ask for the precise error or screenshot, then check hard refresh, browser cache/session, frontend dependency errors, and the browser user's RBAC. Do not change user preferences or restart healthy deployments as a first step.

## Empty hub / import prompt

With `disableHubSelfManagement: true`, the hub does not import itself as `local-cluster`. If no other managed clusters were imported, its cluster list is empty and the console can show onboarding or an import prompt. This does **not** mean the hub installation failed.

Explain the distinction between installing a hub and importing a cluster for it to manage. Do not resolve the empty list by importing this cluster into itself, detaching it from its original hub, or turning self-management back on. Those are separate changes requiring an explicit plan and authorization.
