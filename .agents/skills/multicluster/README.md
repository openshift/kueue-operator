# Multicluster skills

These are agent playbooks, not unattended installers. Loading one does not change a cluster. Each skill documents the checks to complete before making changes.

| Skill | Example Pi invocation | Key prerequisites |
|---|---|---|
| [ACM hub](acm-hub/SKILL.md) | `/skill:acm-hub Install ACM as a hub` | OpenShift admin context, ACM catalog |
| [cert-manager add-on](cert-manager-addon/SKILL.md) | `/skill:cert-manager-addon Deploy cert-manager on spoke-1` | ACM hub/spoke access, cert-manager catalog, `git`, `openssl`, PyYAML |
| [JobSet add-on](jobset-addon/SKILL.md) | `/skill:jobset-addon Deploy JobSet on spoke-1` | ACM hub/spoke access, spoke cert-manager, JobSet catalog, `git`, Kustomize, PyYAML |
| [LWS add-on](lws-addon/SKILL.md) | `/skill:lws-addon Deploy LWS on spoke-1` | ACM hub/spoke access, spoke cert-manager, LWS catalog, `git`, Kustomize, PyYAML |
| [MultiKueue with Secrets](multikueue-secret-setup/SKILL.md) | `/skill:multikueue-secret-setup Connect the hub and spoke-1` | Admin access to all clusters, ACM ManifestWork, cert-manager and requested framework operators, Kueue catalog, PyYAML |

All require `oc`, Python 3.9+, and OLM Classic. See each skill for supported install scope and verification steps.

## Pi setup

Start Pi in this directory or below it to use the bundled `.pi/settings.json`. Run `/reload` in an existing session. To use an individual skill from anywhere, symlink its directory (for example, `acm-hub`) into `~/.pi/agent/skills/`, without overwriting an existing installation, then run `/reload`.

## Offline tests

From this directory:

```sh
set -e
for dir in tests */tests; do
  PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s "$dir" -v
done
```

These tests do not contact a cluster. Do not rerun a live installation just to test a skill.
