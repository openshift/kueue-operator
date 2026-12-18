#!/usr/bin/env python3
"""Render one create-only smoke manifest per enabled framework, without cluster access."""

import argparse
from pathlib import Path
from uuid import uuid4

import yaml

from render_manifests import FRAMEWORK_RESOURCES, check_label


KINDS = {"BatchJob": "Job", "JobSet": "JobSet", "LeaderWorkerSet": "LeaderWorkerSet"}
ASSET = Path(__file__).resolve().parents[1] / "assets" / "smoke-test.yaml"


def render(namespace, queue, frameworks, suffix):
    check_label(namespace, "namespace")
    check_label(queue, "local queue")
    if not frameworks or len(set(frameworks)) != len(frameworks) or set(frameworks) - FRAMEWORK_RESOURCES.keys():
        raise ValueError("specify distinct supported frameworks")
    assets = {doc["kind"]: doc for doc in yaml.safe_load_all(ASSET.read_text())}
    for framework in frameworks:
        doc = assets[KINDS[framework]]
        metadata = doc["metadata"]
        metadata["name"] += f"-{suffix}"
        metadata["namespace"] = namespace
        metadata["labels"]["kueue.x-k8s.io/queue-name"] = queue
        yield f"{framework}.yaml", doc


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--local-queue", required=True)
    parser.add_argument("--frameworks", required=True, help="comma-separated frameworks, as in render_manifests.py")
    parser.add_argument("--output-dir", type=Path, required=True)
    args = parser.parse_args()
    try:
        docs = list(render(args.namespace, args.local_queue, args.frameworks.split(","), uuid4().hex[:12]))
        args.output_dir.mkdir()
        for name, doc in docs:
            (args.output_dir / name).write_text(yaml.safe_dump(doc, sort_keys=False))
    except (OSError, ValueError) as exc:
        parser.exit(1, f"error: {exc}\n")


if __name__ == "__main__":
    main()
