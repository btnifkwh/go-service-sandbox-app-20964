#!/usr/bin/env python3
"""Milestone checkpoint checks.

Usage: python3 -B audit/checkpoint_check.py m1 [--out-dir DIR]

Each milestone checks the slice of the package it owns. Output
files, when any, go to --out-dir so checkpoint runs never rewrite
sealed files.
"""
import argparse
import json
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def exists(rel):
    return os.path.isfile(os.path.join(ROOT, rel))


def read(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8",
              errors="replace") as fh:
        return fh.read()


class Check:
    def __init__(self, milestone):
        self.milestone = milestone
        self.failures = 0

    def expect(self, condition, message):
        print(("OK " if condition else "FAIL ") + message)
        if not condition:
            self.failures += 1


def go_env():
    env = dict(os.environ)
    env.update({"GOTOOLCHAIN": "local", "GOPROXY": "off",
                "CGO_ENABLED": "0", "PYTHONDONTWRITEBYTECODE": "1"})
    return env


def check_m1(check, out_dir):
    for rel in ("instruction.md", "task.yaml", "workspace/go.mod",
                "workspace/go.sum", "workspace/fixtures/clients.json",
                "workspace/model.go", "workspace/seed.go",
                "workspace/clients.go", "workspace/validation.go",
                "workspace/errors.go"):
        check.expect(exists(rel), "present " + rel)
    fixture = json.loads(read("workspace/fixtures/clients.json"))
    check.expect(fixture["catalog"]["seeded_entries"] == 240,
                 "fixture seeds 240 entries")
    check.expect("3.0.0" in read("task.yaml"),
                 "task.yaml version is 3.0.0")


def check_m2(check, out_dir):
    for rel in ("workspace/pagination.go", "workspace/render.go",
                "workspace/images.go", "workspace/etag.go",
                "workspace/idempotency.go", "workspace/bookmarks.go",
                "workspace/handlers.go", "workspace/middleware.go"):
        check.expect(exists(rel), "present " + rel)
    for rel in ("solution/reference.patch", "solution/alt_impl.patch"):
        check.expect(exists(rel) and os.path.getsize(
            os.path.join(ROOT, rel)) > 1000, "patch present " + rel)


def check_m3(check, out_dir):
    for rel in ("Dockerfile", "docker-compose.yml",
                "workspace/pgstore.go", "workspace/cache.go",
                "workspace/config.go", "db/init/001_entries.sql"):
        check.expect(exists(rel), "present " + rel)
    go_mod = read("workspace/go.mod")
    check.expect("github.com/jackc/pgx/v5" in go_mod,
                 "pgx Postgres driver pinned")
    check.expect("github.com/redis/go-redis/v9" in go_mod,
                 "go-redis client pinned")
    compose = read("docker-compose.yml")
    check.expect("internal: true" in compose, "internal network")
    check.expect("network_mode: none" not in compose,
                 "verify keeps network access to db and cache")


def check_m4(check, out_dir):
    for rel in ("audit/verify_all.py", "audit/compliance_scan.py",
                "audit/make_manifest.py", "audit/SHA256SUMS",
                "verifier/main.go", "milestones/DAG.json"):
        check.expect(exists(rel), "present " + rel)
    dag = json.loads(read("milestones/DAG.json"))
    ids = [m["id"] for m in dag["milestones"]]
    check.expect(ids == ["m1", "m2", "m3", "m4"],
                 "milestone DAG lists m1 to m4")
    for milestone in dag["milestones"]:
        check.expect(exists(milestone["checkpoint"] + "/verify.sh"),
                     "checkpoint script " + milestone["checkpoint"])
    result = subprocess.run(
        [sys.executable, "-B", "audit/compliance_scan.py",
         "--out-dir", out_dir],
        cwd=ROOT, env=go_env(), stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT, text=True)
    check.expect(result.returncode == 0, "compliance scan passes")


CHECKS = {"m1": check_m1, "m2": check_m2, "m3": check_m3,
          "m4": check_m4}


def main(argv):
    parser = argparse.ArgumentParser()
    parser.add_argument("milestone", choices=sorted(CHECKS))
    parser.add_argument("--out-dir", default=".")
    args = parser.parse_args(argv[1:])
    os.makedirs(args.out_dir, exist_ok=True)
    check = Check(args.milestone)
    CHECKS[args.milestone](check, args.out_dir)
    verdict = "PASS" if check.failures == 0 else "FAIL"
    print("checkpoint %s check: %s" % (args.milestone, verdict))
    return 0 if check.failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
