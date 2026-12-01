#!/usr/bin/env python3
"""Build a MultiKueue worker kubeconfig from a service-account token.

Purely local: never invokes oc or contacts a cluster. The token is read from
standard input (never argv, so it does not appear in process listings) and is
never printed. The server URL and CA are copied from an existing, reviewed
kubeconfig for the same worker (the admin kubeconfig used for discovery);
none of that kubeconfig's user credentials are copied.

The output file is created with mode 0600 and the command refuses to overwrite.
Load it into the hub with:

  oc create secret generic <cluster>-kubeconfig -n openshift-kueue-operator \\
      --from-file=kubeconfig=<output>
"""

import argparse
import os
from pathlib import Path
import sys

import yaml

SA_USER = "multikueue-sa"
NAMESPACE = "openshift-kueue-operator"


def cluster_entry(source, context=None):
    """Return the (server, CA data) a source kubeconfig uses for context."""
    contexts = {c["name"]: c["context"] for c in source.get("contexts") or []}
    name = context or source.get("current-context")
    if name not in contexts:
        raise ValueError(f"context {name!r} not found in source kubeconfig")
    cluster_name = contexts[name].get("cluster")
    clusters = {c["name"]: c["cluster"] for c in source.get("clusters") or []}
    if cluster_name not in clusters:
        raise ValueError(f"cluster {cluster_name!r} not found in source kubeconfig")
    cluster = clusters[cluster_name]
    server = cluster.get("server", "")
    if not server.startswith("https://"):
        raise ValueError("source cluster server must be an https:// URL")
    if cluster.get("insecure-skip-tls-verify"):
        raise ValueError("source kubeconfig skips TLS verification; refusing to propagate that")
    ca = cluster.get("certificate-authority-data")
    if not ca:
        raise ValueError("source cluster has no certificate-authority-data; "
                         "supply a kubeconfig with an embedded CA")
    return server, ca


def build(name, server, ca, token):
    token = token.strip()
    if not token or any(c.isspace() for c in token):
        raise ValueError("token on stdin must be a single non-empty line")
    return {
        "apiVersion": "v1", "kind": "Config",
        "clusters": [{"name": name, "cluster": {"server": server,
                                                 "certificate-authority-data": ca}}],
        "users": [{"name": SA_USER, "user": {"token": token}}],
        "contexts": [{"name": name, "context": {"cluster": name, "user": SA_USER,
                                                "namespace": NAMESPACE}}],
        "current-context": name,
    }


def main(argv=None, stdin=sys.stdin):
    p = argparse.ArgumentParser(description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--cluster", required=True, help="ManagedCluster name (context/cluster name)")
    p.add_argument("--source-kubeconfig", type=Path, required=True,
                   help="reviewed kubeconfig for the worker; only server and CA are copied")
    p.add_argument("--source-context", help="context in the source kubeconfig (default: current)")
    p.add_argument("--output", type=Path, required=True, help="new file (mode 0600); refuses overwrite")
    a = p.parse_args(argv)
    try:
        source = yaml.safe_load(a.source_kubeconfig.read_text())
        server, ca = cluster_entry(source or {}, a.source_context)
        config = build(a.cluster, server, ca, stdin.read())
        fd = os.open(a.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    except (ValueError, OSError, yaml.YAMLError) as err:
        print(f"error: {err}", file=sys.stderr)
        return 2
    with os.fdopen(fd, "w") as out:
        yaml.safe_dump(config, out, sort_keys=False)
    print(f"wrote {a.output} for {server}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
