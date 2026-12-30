#!/usr/bin/env python3
"""Regenerate audit/SHA256SUMS for the sealed package.

Every regular file under the repository root is listed except the
manifest itself, version control internals, bytecode caches and
.gitignore. The host staging copy excludes .gitignore, so sealing
it would fail sha256sum -c there; the package ships without one.
"""
import hashlib
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SKIP_DIRS = {".git", "__pycache__", ".ruff_cache"}
SKIP_FILES = {"audit/SHA256SUMS", ".gitignore", "contract_report.json"}


def collect():
    out = []
    for base, dirs, names in os.walk(ROOT):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS]
        for name in names:
            if name.endswith((".pyc", ".pyo")):
                continue
            rel = os.path.relpath(os.path.join(base, name), ROOT)
            if rel in SKIP_FILES:
                continue
            out.append(rel)
    return sorted(out)


def main():
    lines = []
    for rel in collect():
        with open(os.path.join(ROOT, rel), "rb") as fh:
            digest = hashlib.sha256(fh.read()).hexdigest()
        lines.append("%s  %s" % (digest, rel))
    target = os.path.join(ROOT, "audit", "SHA256SUMS")
    with open(target, "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    print("manifest written: %d files" % len(lines))
    return 0


if __name__ == "__main__":
    sys.exit(main())
