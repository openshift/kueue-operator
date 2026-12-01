# Multicluster skills

## ACM hub

[`acm-hub/SKILL.md`](acm-hub/SKILL.md) automates the agent-driven workflow for installing and verifying an ACM hub on an authenticated OpenShift cluster. It discovers operator channels rather than pinning a release, uses manual initial-plan approval, preserves existing managed-cluster registrations, and explains version-specific console navigation and empty-hub onboarding.

### Use with Pi

This directory's `.pi/settings.json` registers all four skills for Pi sessions started here or below. Run `/reload` in an existing session, then:

```text
/skill:acm-hub Install ACM as a hub on the connected cluster
```

The skill checks the target and asks for confirmation when registration preservation or version compatibility needs a decision. It is an agent playbook, not an unattended installer. Reading/loading the skill does not itself change a cluster.

To make it available in Pi sessions anywhere, optionally install a user-level symlink (review the skill first):

```sh
mkdir -p ~/.pi/agent/skills
ln -s /absolute/path/to/skills/acm-hub ~/.pi/agent/skills/acm-hub
```

If that destination already exists, inspect it instead of overwriting it. Run `/reload` after installation. The directory also uses the portable Agent Skills `SKILL.md` format for other compatible agents.

### Read-only discovery

Requirements: Python 3.9+, `oc` on PATH, and an authenticated OpenShift context. Installation requires cluster-admin and OLM Classic with an accessible ACM catalog.

```sh
python3 acm-hub/scripts/discover_hub.py
# Or inspect a specific context without switching kubeconfig:
python3 acm-hub/scripts/discover_hub.py --context '<context>'
```

The helper only reads cluster resources. It never applies manifests, approves plans, reads Secrets, or prints kubeconfig credentials. It reports unavailable optional APIs and fails on other discovery errors. The agent performs authorized installation steps using the skill's playbook.

### Tests

```sh
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s acm-hub/tests -v
```

Tests are offline and do not require a cluster. Changes to the skill should also be validated by loading `/skill:acm-hub` in Pi. Do not rerun an installation against a live cluster merely to test this skill.

## cert-manager add-on

[`cert-manager-addon/SKILL.md`](cert-manager-addon/SKILL.md) deploys the
[stolostron cert-manager add-on](https://github.com/stolostron/cert-manager-addon)
to a selected managed OpenShift cluster via an ACM hub. It checks both clusters,
reviews upstream manifests, scopes Placement to the exact target, handles the
known `manifestConfigs` nesting error, and verifies OLM, pods, and actual
self-signed certificate issuance. Temporary test resources are cleaned up.

After `/reload`:

```text
/skill:cert-manager-addon Deploy cert-manager on spoke-1 and verify certificate issuance
```

Requirements: `oc`, `git`, Python 3.9+ with PyYAML, `openssl`, authenticated hub
and spoke kubeconfigs, cluster-admin, ACM template-based add-ons, and OLM Classic
with the Red Hat cert-manager operator package. The skill discloses automatic
OLM upgrades and supports a reviewed manual-approval workflow. Existing shared
add-on resources or cert-manager installations require inspection rather than
being overwritten or removed.

The local preparation helper never contacts a cluster. It requires an explicit
target, approval policy, reviewed upstream source, and a new output directory:

```sh
python3 cert-manager-addon/scripts/prepare_manifests.py --help
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s cert-manager-addon/tests -v
```

These tests are offline; they do not install or change anything on a cluster.
Loading the skill also does not itself deploy anything. To make it available
outside this directory, use the same optional user-level symlink approach as
above, with `cert-manager-addon` in place of `acm-hub` (inspect any existing
destination first).

## LWS and JobSet add-ons

- [`lws-addon/SKILL.md`](lws-addon/SKILL.md): deploy the Red Hat Leader Worker Set
  operator from addon-contrib `main` (merged via PR #141), using `lws-addon/deploy-ocp/`.
- [`jobset-addon/SKILL.md`](jobset-addon/SKILL.md): deploy the Red Hat JobSet
  operator from addon-contrib `main` (merged via PR #142), using `jobset-addon/deploy-ocp/`.

Both skills record the exact source revision deployed,
verify hub/spoke identity and cert-manager prerequisites, review existing
installations, bind the target's cluster set when authorized, and scope every
Placement predicate to the selected cluster. They disclose OLM approval policy
and verify add-on status, ManifestWork feedback, OLM, operator CRs and controller
rollouts independently. Each includes a workload smoke test delivered from the
hub through ManifestWork, bounded cleanup, and troubleshooting guidance.

Both preparation helpers relocate a misplaced `manifestConfigs` field if
present (early PR #141 heads had it under `workload`; merged `main` is correct). DisaggregatedSet is optional: the observed Red Hat LWS release did not
serve its APIs. Neither skill substitutes the Helm-based `deploy/` path or
installs upstream CRDs over operator-managed resources.

After `/reload`:

```text
/skill:lws-addon Deploy LWS to spoke-1 using addon-contrib main and deploy-ocp
/skill:jobset-addon Deploy JobSet to spoke-1 using addon-contrib main and deploy-ocp
```

Requirements: `oc` with kustomize, `git`, Python 3.9+
with PyYAML, authenticated hub/spoke kubeconfigs, cluster-admin, ACM template-based
add-ons, cert-manager on the spoke, and OLM Classic with the relevant Red Hat
operator packages. These are agent playbooks, not unattended installers.

Each skill is self-contained and can be installed using the optional symlink
approach above. Helpers only prepare local YAML and never contact a cluster:

```sh
python3 lws-addon/scripts/prepare_manifests.py --help
python3 jobset-addon/scripts/prepare_manifests.py --help
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s lws-addon/tests -v
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s jobset-addon/tests -v
```

Tests are offline. Do not rerun a live installation merely to test a skill.
