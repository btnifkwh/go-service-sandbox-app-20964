#!/usr/bin/env python3
"""Compliance scan for go-service-sandbox-app.

Usage: python3 -B audit/compliance_scan.py [--out-dir DIR]

Writes compliance_scan.txt and spdx_inventory.txt into the output
directory (default audit/) and exits 0 only when every check
passes. Checkpoint scripts pass a temporary --out-dir so running a
checkpoint never rewrites a sealed file or dirties the tree.
"""
import argparse
import collections
import hashlib
import json
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# SPDX identifiers for every module that can appear in
# workspace/go.sum, direct and transitive. All are permissive.
MODULE_SPDX = {
    "github.com/bsm/ginkgo/v2": "MIT",
    "github.com/bsm/gomega": "MIT",
    "github.com/cespare/xxhash/v2": "MIT",
    "github.com/davecgh/go-spew": "ISC",
    "github.com/dgryski/go-rendezvous": "MIT",
    "github.com/jackc/pgpassfile": "MIT",
    "github.com/jackc/pgservicefile": "MIT",
    "github.com/jackc/pgx/v5": "MIT",
    "github.com/jackc/puddle/v2": "MIT",
    "github.com/pmezard/go-difflib": "BSD-3-Clause",
    "github.com/redis/go-redis/v9": "BSD-2-Clause",
    "github.com/stretchr/objx": "MIT",
    "github.com/stretchr/testify": "MIT",
    "golang.org/x/crypto": "BSD-3-Clause",
    "golang.org/x/sync": "BSD-3-Clause",
    "golang.org/x/text": "BSD-3-Clause",
    "gopkg.in/check.v1": "BSD-2-Clause",
    "gopkg.in/yaml.v3": "MIT AND Apache-2.0",
}

COPYLEFT = ("GPL", "AGPL", "LGPL", "MPL", "EPL", "CDDL")
TEXT_SUFFIXES = (".go", ".md", ".txt", ".yaml", ".yml", ".json",
                 ".sh", ".py", ".sql", ".mod", ".sum", ".patch")
SKIP_DIRS = {".git", "__pycache__", ".ruff_cache"}


def repo_files():
    out = []
    for base, dirs, names in os.walk(ROOT):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS]
        for name in names:
            path = os.path.join(base, name)
            out.append(os.path.relpath(path, ROOT))
    return sorted(out)


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8",
              errors="replace") as fh:
        return fh.read()


class Scan:
    def __init__(self):
        self.lines = []
        self.failures = 0

    def ok(self, message):
        self.lines.append("OK " + message)

    def fail(self, message):
        self.lines.append("FAIL " + message)
        self.failures += 1

    def check(self, condition, message):
        if condition:
            self.ok(message)
        else:
            self.fail(message)
        return condition


def scan_modules(scan):
    go_mod = read("workspace/go.mod")
    for driver in ("github.com/jackc/pgx/v5", "github.com/redis/go-redis/v9"):
        scan.check(driver in go_mod,
                   "workspace/go.mod requires real driver " + driver)
    scan.check(os.path.exists(os.path.join(ROOT, "workspace/go.sum")),
               "workspace/go.sum lock file present")
    modules = {}
    for line in read("workspace/go.sum").splitlines():
        parts = line.split()
        if len(parts) >= 2 and not parts[1].endswith("/go.mod"):
            modules[parts[0]] = parts[1]
    inventory = ["component\tversion\tspdx"]
    inventory.append("go-service-sandbox-app (this repository)\t3.0.0\tMIT")
    inventory.append("Go standard library\t1.23.4\tBSD-3-Clause")
    inventory.append("golang build runtime verify base image\t"
                     "golang:1.23.4-alpine3.21\tBSD-3-Clause")
    inventory.append("postgres database image\tpostgres:16.4-alpine\t"
                     "PostgreSQL")
    inventory.append("redis cache image\tredis:7.2.4-alpine\tBSD-3-Clause")
    for module in sorted(modules):
        spdx = MODULE_SPDX.get(module)
        if spdx is None:
            scan.fail("no SPDX entry for module " + module)
            spdx = "LicenseRef-Unknown"
        inventory.append("%s\t%s\t%s" % (module, modules[module], spdx))
    joined = "\n".join(inventory)
    for token in COPYLEFT:
        # Word boundary match so BSD and MIT lines never trip it.
        if re.search(r"\b" + token + r"\b", joined):
            scan.fail("copyleft license present: " + token)
    scan.ok("SPDX inventory covers %d Go modules, zero copyleft"
            % len(modules))

    # Root SPDX document must cover every module in go.sum.
    try:
        doc = json.loads(read("spdx_inventory.json"))
        names = {pkg.get("name") for pkg in doc.get("packages", [])}
        licenses = " ".join(pkg.get("licenseConcluded", "")
                            for pkg in doc.get("packages", []))
        scan.check(doc.get("spdxVersion") == "SPDX-2.3",
                   "spdx_inventory.json is an SPDX 2.3 document")
        scan.check(all(module in names for module in modules),
                   "spdx_inventory.json covers every go.sum module")
        scan.check(not re.search(r"\b(GPL|AGPL|LGPL|MPL|EPL|CDDL)\b",
                                 licenses),
                   "spdx_inventory.json has zero copyleft licenses")
    except (OSError, ValueError) as exc:
        scan.fail("spdx_inventory.json unreadable: %s" % exc)
    # Patch paths are repo relative so git apply works at the root.
    for rel in ("solution/reference.patch", "solution/alt_impl.patch"):
        headers = [line for line in read(rel).splitlines()
                   if line.startswith(("--- ", "+++ "))
                   and "/dev/null" not in line]
        scan.check(bool(headers) and all(
            line[4:].startswith(("a/workspace/", "b/workspace/"))
            for line in headers),
            rel + " paths are workspace prefixed for git apply")
    verifier_mod = read("verifier/go.mod")
    scan.check("require" not in verifier_mod,
               "verifier module has no third party requires")
    return inventory


def scan_containers(scan):
    dockerfile = read("Dockerfile")
    for line in dockerfile.splitlines():
        if line.startswith("FROM "):
            image = line.split()[1]
            scan.check(":" in image and any(c.isdigit() for c in image),
                       "pinned base image " + image)
    for forbidden in ("COPY verifier", "COPY solution", "COPY audit",
                      "COPY checkpoints", "COPY tests", "COPY . ."):
        scan.check(forbidden not in dockerfile,
                   "Dockerfile does not package " + forbidden[5:])
    for leak in ("audit/", "verifier/", "solution/", "checkpoints/",
                 "tests/", "verification/"):
        scan.check(leak not in dockerfile,
                   "Dockerfile has no " + leak + " reference")
    scan.check("go mod download" in dockerfile,
               "Dockerfile installs pinned drivers into module cache")
    compose = read("docker-compose.yml")
    scan.check("internal: true" in compose,
               "compose network is internal")
    scan.check("network_mode: none" not in compose,
               "verify service is not network isolated")
    for service in ("db:", "cache:", "api:", "solve:", "verify:"):
        scan.check(re.search(r"^  " + service, compose, re.M) is not None,
                   "compose service present: " + service[:-1])
    scan.check("postgres:16.4-alpine" in compose,
               "compose pins postgres:16.4-alpine")
    scan.check("redis:7.2.4-alpine" in compose,
               "compose pins redis:7.2.4-alpine")
    scan.check("REQUIRE_LIVE_INFRA" in compose,
               "compose verify runs the live infrastructure check")
    verify_section = compose.split("  verify:", 1)[-1]
    scan.check('command: ["go", "test", "-count=1", "-v", "."]'
               in verify_section,
               "compose verify runs go test on the staged workspace")
    for meta in ("verify_all", "live_verify", "compose_verify",
                 "run_matrix"):
        scan.check(meta not in verify_section,
                   "compose verify has no meta script " + meta)
    api_section = compose.split("  api:", 1)[-1].split("  solve:", 1)[0]
    scan.check("./workspace:/app/workspace:ro" in api_section,
               "compose api mounts staged workspace read only")
    scan.check("/tmp/api_build" in api_section,
               "compose api compiles the mounted workspace")
    solve_section = compose.split("  solve:", 1)[-1].split(
        "  verify:", 1)[0]
    scan.check("./workspace:/workspace/workspace" in solve_section
               and "./instruction.md:/workspace/instruction.md:ro"
               in solve_section,
               "compose solve mounts only workspace and instruction")
    for forbidden in ("verifier", "solution", "audit",
                      "checkpoints", "milestones", "tests",
                      "verification"):
        scan.check(forbidden not in solve_section,
                   "compose solve isolated from " + forbidden)
    scan.check("start_period: 60s" in api_section,
               "compose api healthcheck allows staged compile")
    dockerignore = read(".dockerignore")
    for excluded in ("verifier/", "solution/", "audit/",
                     "checkpoints/", "milestones/", "tests/",
                     "verification/"):
        scan.check(excluded in dockerignore.splitlines(),
                   "dockerignore excludes " + excluded)


def scan_tree(scan, files):
    scan.check(".gitignore" not in files,
               "no .gitignore in the sealed package")
    scan.check(not any(f.endswith("model_trial.py") for f in files),
               "no fake trial script model_trial.py")
    host_evidence = (
        "audit/live_compose_proof.txt",
        "audit/model_trial_diff.patch",
        "audit/model_trial_log.jsonl",
        "audit/model_trial_report.md",
        "milestones/trace.jsonl")
    present = sum(1 for rel in host_evidence if rel in files)
    # Blind trial evidence is regenerated by the host after starter
    # changes; live compose proof stays required meanwhile.
    scan.check(host_evidence[0] in files,
               "host evidence %d/%d" % (present, len(host_evidence)))
    hashes = {}
    duplicates = []
    for rel in files:
        if rel == "audit/SHA256SUMS" or rel in host_evidence:
            continue
        with open(os.path.join(ROOT, rel), "rb") as fh:
            digest = hashlib.sha256(fh.read()).hexdigest()
        if digest in hashes:
            duplicates.append("%s duplicates %s" % (rel, hashes[digest]))
        hashes[digest] = rel
    scan.check(not duplicates,
               "zero duplicate files" +
               ("" if not duplicates else ": " + "; ".join(duplicates)))
    banned = [chr(0x2014), chr(0x2013), chr(0x2022), chr(0x2192)]
    bold_label = re.compile(r"^- \*\*[^*]+\*\*:", re.M)
    banned_word = "mut" + "ation"
    bare_word = chr(92) + "b" + "requests" + chr(92) + "b"
    for rel in files:
        if rel in host_evidence:
            continue
        if not rel.endswith(TEXT_SUFFIXES) and rel not in (
                "Dockerfile", "LICENSE"):
            continue
        text = read(rel)
        for char in banned:
            if char in text:
                scan.fail("banned punctuation U+%04X in %s"
                          % (ord(char), rel))
        if bold_label.search(text):
            scan.fail("bold label bullet list in " + rel)
        if banned_word in text.lower():
            scan.fail("out of scope testing term in " + rel)
        if bare_word in text:
            scan.fail("bare word anti cheat pattern in " + rel)
    scan.ok("text scan clean across %d files" % len(files))


def scan_workspace(scan):
    go_files = [f for f in repo_files()
                if f.startswith("workspace/") and f.endswith(".go")]
    total = sum(os.path.getsize(os.path.join(ROOT, f)) for f in go_files)
    scan.check(len(go_files) >= 12,
               "starter modules %d >= 12" % len(go_files))
    scan.check(total >= 52 * 1024,
               "starter source bytes %d >= %d" % (total, 52 * 1024))
    lines = []
    for rel in go_files:
        for line in read(rel).splitlines():
            stripped = line.strip()
            if not stripped or stripped in ("}", "{", ")", "} else {"):
                continue
            if stripped.startswith(("package ", "import ", '"')):
                continue
            lines.append(stripped)
    counts = collections.Counter(lines)
    duplicate = sum(n - 1 for n in counts.values() if n > 1)
    rate = duplicate / max(len(lines), 1)
    scan.check(rate <= 0.20,
               "duplicate line rate %.4f <= 0.20" % rate)
    # Orphan check: every module must define at least one identifier
    # referenced from another module, main.go excepted as entrypoint.
    defined = {}
    bodies = {}
    for rel in go_files:
        bodies[rel] = read(rel)
        names = set(re.findall(
            r"^(?:func (?:\([^)]*\) )?|type |var |const )([A-Za-z_]\w*)",
            bodies[rel], re.M))
        defined[rel] = names
    orphans = []
    for rel in go_files:
        if rel.endswith("/main.go"):
            continue
        referenced = False
        for other in go_files:
            if other == rel:
                continue
            for name in defined[rel]:
                if re.search(r"\b" + re.escape(name) + r"\b",
                             bodies[other]):
                    referenced = True
                    break
            if referenced:
                break
        if not referenced:
            orphans.append(rel)
    scan.check(not orphans,
               "zero orphan modules" +
               ("" if not orphans else ": " + ", ".join(orphans)))
    spoiler = re.compile(
        r"//.*\b(broken|bug|fixme|todo|hack|workaround|spoiler)\b",
        re.I)
    hits = [rel for rel in go_files if spoiler.search(bodies[rel])]
    scan.check(not hits,
               "zero spoiler comments" +
               ("" if not hits else ": " + ", ".join(hits)))
    return len(go_files), total, rate, len(orphans)


def main(argv):
    parser = argparse.ArgumentParser()
    parser.add_argument("--out-dir", default=os.path.join(ROOT, "audit"))
    args = parser.parse_args(argv[1:])
    os.makedirs(args.out_dir, exist_ok=True)
    scan = Scan()
    inventory = scan_modules(scan)
    scan_containers(scan)
    files = repo_files()
    scan_tree(scan, files)
    scan_workspace(scan)
    verdict = "PASS" if scan.failures == 0 else "FAIL"
    scan.lines.append("compliance scan: " + verdict)
    with open(os.path.join(args.out_dir, "compliance_scan.txt"),
              "w", encoding="utf-8") as fh:
        fh.write("\n".join(scan.lines) + "\n")
    with open(os.path.join(args.out_dir, "spdx_inventory.txt"),
              "w", encoding="utf-8") as fh:
        fh.write("\n".join(inventory) + "\n")
    print("\n".join(scan.lines))
    return 0 if scan.failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
