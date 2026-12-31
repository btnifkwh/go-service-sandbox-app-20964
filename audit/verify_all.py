#!/usr/bin/env python3
"""Full audit pipeline for go-service-sandbox-app.

  python3 -B audit/verify_all.py

Checks package structure, the checksum manifest and the compliance
scan, then exercises variants in a scratch directory: the shipped
workspace must fail the verifier, the reference repair must pass
twice with identical report hashes, the alternative implementation
must pass, and each negative control must fail. When
REQUIRE_LIVE_INFRA=1 the reference and alternative repairs also run
against the real Postgres and Redis containers named by
DATABASE_URL and REDIS_URL, and the api service is probed over the
compose network. Nothing in the repo is modified unless
AUDIT_WRITE=1 refreshes the committed logs under audit/.

A staged workspace may already carry the reference or alternative
patch, for example when the api service runs the repaired build.
The pipeline normalizes its scratch copy back to the baseline by
reversing whichever patch is present before staging variants, so
the verdict is the same either way.
"""
import difflib
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CONTROLS = ("hardcoded_first_page", "idempotency_shortcut",
            "legacy_dropped")
REQUIRED = (
    "task.yaml", "instruction.md", "README.md",
    "compatibility_matrix.md", "Dockerfile", "docker-compose.yml",
    "LICENSE", "LICENSE_AND_PROVENANCE.md", "spdx_inventory.json",
    "workspace/go.mod", "workspace/go.sum", "workspace/main.go",
    "workspace/handlers.go", "workspace/store.go",
    "workspace/pgstore.go", "workspace/cache.go",
    "workspace/fixtures/clients.json",
    "verifier/run_verifier.sh", "verifier/main.go",
    "verifier/test_functional.go", "verifier/test_regression.go",
    "verifier/test_interaction.go",
    "solution/solve.sh", "solution/reference.patch",
    "solution/alt_impl.patch", "solution/apply_patch.py",
    "solution/alt_impl/apply_alt_impl.sh",
    "audit/verify_all.sh", "audit/verify_all.py",
    "audit/compliance_scan.py", "audit/make_manifest.py",
    "verifier/verifier_test.go",
    "audit/checkpoint_check.py",
    "audit/controls/hardcoded_first_page.patch",
    "audit/controls/idempotency_shortcut.patch",
    "audit/controls/legacy_dropped.patch",
    "milestones/DAG.json",
    "checkpoints/m1/verify.sh", "checkpoints/m2/verify.sh",
    "checkpoints/m3/verify.sh", "checkpoints/m4/verify.sh",
    "db/init/001_entries.sql",
)


def go_env():
    env = dict(os.environ)
    env.update({
        "GOTOOLCHAIN": "local",
        "GOPROXY": "off",
        "CGO_ENABLED": "0",
        "PYTHONDONTWRITEBYTECODE": "1",
    })
    if shutil.which("go", path=env.get("PATH", "")) is None:
        local = os.path.expanduser("~/work/tools/go/bin")
        if os.path.exists(os.path.join(local, "go")):
            env["PATH"] = local + os.pathsep + env.get("PATH", "")
    return env


class Pipeline:
    def __init__(self, scratch):
        self.scratch = scratch
        self.env = go_env()
        self.failures = 0
        self.verifier = os.path.join(scratch, "verifier-bin")

    def ok(self, message):
        print("OK " + message)

    def fail(self, message):
        print("FAIL " + message)
        self.failures += 1

    def run(self, argv, cwd=ROOT, env=None):
        return subprocess.run(argv, cwd=cwd, env=env or self.env,
                              stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, text=True)

    def structure(self):
        print("== structure ==")
        for rel in REQUIRED:
            if os.path.isfile(os.path.join(ROOT, rel)):
                self.ok("present " + rel)
            else:
                self.fail("missing " + rel)

    def applied_patch(self):
        """Name the solution patch the staged workspace carries."""
        probe = os.path.join(self.scratch, "manifest-probe")
        if os.path.exists(probe):
            shutil.rmtree(probe)
        shutil.copytree(os.path.join(ROOT, "workspace"), probe)
        for patch in ("solution/reference.patch",
                      "solution/alt_impl.patch"):
            trial = os.path.join(self.scratch, "manifest-trial")
            if os.path.exists(trial):
                shutil.rmtree(trial)
            shutil.copytree(probe, trial)
            if self.apply_patch(patch, trial, reverse=True).returncode == 0:
                return patch
        return None

    def manifest(self):
        print("== checksum manifest ==")
        staged = self.applied_patch()
        if staged:
            print("note: staged workspace carries %s; manifest "
                  "entries under workspace/ describe the baseline "
                  "and are skipped" % staged)
        path = os.path.join(ROOT, "audit", "SHA256SUMS")
        if not os.path.isfile(path):
            self.fail("audit/SHA256SUMS missing")
            return
        checked = 0
        bad = []
        with open(path, encoding="utf-8") as fh:
            for line in fh:
                line = line.rstrip("\n")
                if not line:
                    continue
                digest, _, rel = line.partition("  ")
                if rel == ".gitignore":
                    continue
                if staged and rel.startswith("workspace/"):
                    continue
                target = os.path.join(ROOT, rel)
                if not os.path.isfile(target):
                    bad.append(rel + " missing")
                    continue
                with open(target, "rb") as fh2:
                    actual = hashlib.sha256(fh2.read()).hexdigest()
                if actual != digest:
                    bad.append(rel + " hash mismatch")
                checked += 1
        if bad and os.environ.get("AUDIT_WRITE") != "1":
            for item in bad:
                self.fail("manifest " + item)
        elif bad:
            print("note: AUDIT_WRITE=1 refreshes logs, regenerate "
                  "the manifest after this run")
        else:
            self.ok("sha256 manifest verifies (%d files)" % checked)

    def compliance(self):
        print("== compliance scan ==")
        result = self.run([sys.executable, "-B",
                           "audit/compliance_scan.py",
                           "--out-dir", self.scratch])
        print(result.stdout, end="")
        if result.returncode == 0:
            self.ok("compliance scan")
        else:
            self.fail("compliance scan")

    def build_verifier(self):
        print("== build verifier ==")
        result = self.run(["go", "build", "-buildvcs=false",
                           "-trimpath", "-o", self.verifier, "."],
                          cwd=os.path.join(ROOT, "verifier"))
        if result.returncode != 0:
            print(result.stdout)
            self.fail("verifier does not build")
            return False
        self.ok("verifier builds")
        for label, cwd in (("verifier", "verifier"),):
            vet = self.run(["go", "vet", "./..."],
                           cwd=os.path.join(ROOT, cwd))
            if vet.returncode == 0:
                self.ok("go vet " + label)
            else:
                print(vet.stdout)
                self.fail("go vet " + label)
        return True

    def apply_patch(self, patch_rel, target, reverse=False,
                    check=False):
        argv = [sys.executable, "-B", "solution/apply_patch.py"]
        if reverse:
            argv.append("--reverse")
        if check:
            argv.append("--check")
        argv += [patch_rel, target]
        return self.run(argv)

    def baseline(self):
        """Copy the workspace and normalize it to the baseline."""
        target = os.path.join(self.scratch, "baseline")
        shutil.copytree(os.path.join(ROOT, "workspace"), target)
        for patch in ("solution/reference.patch",
                      "solution/alt_impl.patch"):
            probe = os.path.join(self.scratch, "probe")
            if os.path.exists(probe):
                shutil.rmtree(probe)
            shutil.copytree(target, probe)
            result = self.apply_patch(patch, probe, reverse=True)
            if result.returncode == 0:
                shutil.rmtree(target)
                shutil.move(probe, target)
                self.ok("staged workspace carried %s, normalized "
                        "to baseline" % patch)
                break
        return target

    def variant(self, label, workspace, expect, log_name,
                extra_env=None, report_name=None):
        report = os.path.join(
            self.scratch, report_name or ("report-%s.json" % label))
        argv = [self.verifier, "-workspace", workspace,
                "-report", report, "-label", label]
        for item in extra_env or []:
            argv += ["-env", item]
        result = self.run(argv)
        with open(os.path.join(self.scratch, log_name), "w",
                  encoding="utf-8") as fh:
            fh.write(result.stdout)
        summary = "verifier produced no summary"
        for line in result.stdout.splitlines():
            if line.startswith("verifier label="):
                summary = line
        passed = result.returncode == 0
        if passed == (expect == "pass"):
            self.ok("%s expected %s: %s" % (label, expect, summary))
        else:
            self.fail("%s expected %s but exit=%d: %s"
                      % (label, expect, result.returncode, summary))
            print(result.stdout)
        return report

    def patch_checks(self, baseline):
        print("== patch checks ==")
        texts = {}
        for name in ("reference", "alt_impl"):
            rel = "solution/%s.patch" % name
            with open(os.path.join(ROOT, rel), encoding="utf-8") as fh:
                texts[name] = fh.read()
            result = self.apply_patch(rel, baseline, check=True)
            if result.returncode == 0:
                self.ok("%s applies cleanly to the baseline" % rel)
            else:
                print(result.stdout)
                self.fail("%s does not apply to the baseline" % rel)
        ratio = difflib.SequenceMatcher(
            None, texts["reference"], texts["alt_impl"]).ratio()
        if ratio < 0.45:
            self.ok("patch similarity %.4f < 0.45" % ratio)
        else:
            self.fail("patch similarity %.4f >= 0.45" % ratio)

    def live(self, oracle_dir, alt_dir):
        if os.environ.get("REQUIRE_LIVE_INFRA") != "1":
            print("== live infrastructure skipped "
                  "(REQUIRE_LIVE_INFRA not set) ==")
            return
        print("== live infrastructure ==")
        api_base = os.environ.get("API_BASE_URL", "")
        if api_base:
            try:
                with urllib.request.urlopen(
                        api_base + "/healthz", timeout=5) as resp:
                    body = json.loads(resp.read().decode())
                if resp.status == 200 and body.get("status") == "ok":
                    self.ok("api service health over compose "
                            "network: %s" % body)
                else:
                    self.fail("api service health unexpected: %s"
                              % body)
                with urllib.request.urlopen(
                        api_base + "/readyz", timeout=5) as resp:
                    ready = json.loads(resp.read().decode())
                if (ready.get("store") == "postgres"
                        and ready.get("cache") == "redis"):
                    self.ok("api readiness store=postgres "
                            "cache=redis entries=%s"
                            % ready.get("entries"))
                else:
                    self.fail("api readiness backends: %s" % ready)
            except Exception as exc:
                self.fail("api service probe failed: %s" % exc)
        live_env = []
        for name in ("DATABASE_URL", "REDIS_URL"):
            value = os.environ.get(name, "")
            if not value:
                self.fail("live check needs " + name)
                return
            live_env.append("%s=%s" % (name, value))
        live_env.append("RESET_ON_START=1")
        self.variant("oracle-live", oracle_dir, "pass",
                     "oracle_live_result.txt", extra_env=live_env)
        self.variant("alt-live", alt_dir, "pass",
                     "alt_live_result.txt", extra_env=live_env)

    def execute(self):
        self.structure()
        self.manifest()
        self.compliance()
        if not self.build_verifier():
            return 1
        baseline = self.baseline()
        self.patch_checks(baseline)

        print("== baseline (nop) must fail ==")
        self.variant("nop", baseline, "fail", "nop_result.txt")

        print("== reference repair must pass twice ==")
        oracle = os.path.join(self.scratch, "oracle")
        shutil.copytree(baseline, oracle)
        result = self.run(["sh", "solution/solve.sh", oracle])
        if result.returncode != 0:
            print(result.stdout)
            self.fail("solve.sh")
        vet = self.run(["go", "vet", "./..."], cwd=oracle)
        if vet.returncode == 0:
            self.ok("go vet reference workspace")
        else:
            print(vet.stdout)
            self.fail("go vet reference workspace")
        report_one = self.variant("oracle", oracle, "pass",
                                  "oracle_result.txt")
        report_two = self.variant("oracle", oracle, "pass",
                                  "oracle_second_result.txt",
                                  report_name="report-oracle-2.json")
        hashes = []
        for report in (report_one, report_two):
            with open(report, "rb") as fh:
                hashes.append(hashlib.sha256(fh.read()).hexdigest())
        with open(os.path.join(self.scratch, "repro_hashes.txt"),
                  "w", encoding="utf-8") as fh:
            fh.write("%s  contract_report.json (reference run 1)\n"
                     % hashes[0])
            fh.write("%s  contract_report.json (reference run 2)\n"
                     % hashes[1])
        if hashes[0] == hashes[1]:
            self.ok("reproducible report hash " + hashes[0])
        else:
            self.fail("report hashes differ")

        print("== alternative implementation must pass ==")
        alt = os.path.join(self.scratch, "alt")
        shutil.copytree(baseline, alt)
        result = self.run(["sh", "solution/alt_impl/apply_alt_impl.sh",
                           alt])
        if result.returncode != 0:
            print(result.stdout)
            self.fail("apply_alt_impl.sh")
        vet = self.run(["go", "vet", "./..."], cwd=alt)
        if vet.returncode == 0:
            self.ok("go vet alternative workspace")
        else:
            print(vet.stdout)
            self.fail("go vet alternative workspace")
        self.variant("alt", alt, "pass", "alt_impl_result.txt")

        print("== negative controls must fail ==")
        control_log = []
        for control in CONTROLS:
            target = os.path.join(self.scratch, "control")
            if os.path.exists(target):
                shutil.rmtree(target)
            shutil.copytree(oracle, target)
            result = self.apply_patch(
                "audit/controls/%s.patch" % control, target)
            if result.returncode != 0:
                print(result.stdout)
                self.fail("control %s patch does not apply" % control)
                continue
            control_log.append(
                "control: %s (audit/controls/%s.patch on the "
                "reference repair)" % (control, control))
            log_name = "control-%s.txt" % control
            self.variant("control-" + control, target, "fail",
                         log_name)
            with open(os.path.join(self.scratch, log_name),
                      encoding="utf-8") as fh:
                control_log.append(fh.read())
        with open(os.path.join(self.scratch, "negative_controls.txt"),
                  "w", encoding="utf-8") as fh:
            fh.write("\n".join(control_log) + "\n")

        self.live(oracle, alt)

        if os.environ.get("AUDIT_WRITE") == "1":
            print("== writing audit logs ==")
            for name in ("nop_result.txt", "oracle_result.txt",
                         "alt_impl_result.txt", "negative_controls.txt",
                         "compliance_scan.txt", "spdx_inventory.txt",
                         "repro_hashes.txt"):
                shutil.copyfile(os.path.join(self.scratch, name),
                                os.path.join(ROOT, "audit", name))
            shutil.copyfile(report_one,
                            os.path.join(ROOT, "audit",
                                         "contract_report.json"))
            self.ok("audit logs refreshed, regenerate "
                    "audit/SHA256SUMS before committing")

        print("== summary ==")
        if self.failures == 0:
            print("verify_all: PASS (nop fails, reference passes "
                  "twice reproducibly, alternative passes, 3 "
                  "negative controls fail)")
            return 0
        print("verify_all: FAIL (%d failures)" % self.failures)
        return 1


def main():
    scratch = tempfile.mkdtemp(prefix="entries-audit-")
    try:
        return Pipeline(scratch).execute()
    finally:
        shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
