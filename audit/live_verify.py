#!/usr/bin/env python3
"""State sensitive live verification for the compose stack.

  python3 -B audit/live_verify.py

Unlike audit/verify_all.py, which audits the whole package and
proves the baseline, reference and alternative variants in scratch
copies, this entrypoint judges the workspace exactly as mounted:
the shipped baseline must exit nonzero, and a workspace carrying a
correct repair must exit 0. The compose verify service runs this
script so a live host run can stage the three states in turn.

With REQUIRE_LIVE_INFRA=1 the check also requires DATABASE_URL and
REDIS_URL, passes them to the workspace under test with
RESET_ON_START=1 so it runs against the real Postgres and Redis
containers, and probes the api service readiness over the compose
network. Nothing in the mounted tree is modified; build output and
the contract report go to a temporary directory.
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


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


def probe_api(base):
    """Check the api container over the compose network."""
    with urllib.request.urlopen(base + "/healthz", timeout=5) as resp:
        body = json.loads(resp.read().decode())
    if resp.status != 200 or body.get("status") != "ok":
        print("FAIL api health over compose network: %s" % body)
        return False
    print("OK api health over compose network: %s" % body)
    with urllib.request.urlopen(base + "/readyz", timeout=5) as resp:
        ready = json.loads(resp.read().decode())
    if ready.get("store") != "postgres" or ready.get("cache") != "redis":
        print("FAIL api readiness backends: %s" % ready)
        return False
    print("OK api readiness store=postgres cache=redis entries=%s"
          % ready.get("entries"))
    return True


def main():
    env = go_env()
    live = os.environ.get("REQUIRE_LIVE_INFRA") == "1"
    extra = []
    if live:
        for name in ("DATABASE_URL", "REDIS_URL"):
            value = os.environ.get(name, "")
            if not value:
                print("FAIL live check needs " + name)
                return 1
            extra += ["-env", "%s=%s" % (name, value)]
        extra += ["-env", "RESET_ON_START=1"]
        api_base = os.environ.get("API_BASE_URL", "")
        if api_base:
            try:
                if not probe_api(api_base):
                    return 1
            except Exception as exc:
                print("FAIL api service probe failed: %s" % exc)
                return 1
    with tempfile.TemporaryDirectory(prefix="entries-live-") as scratch:
        verifier = os.path.join(scratch, "verifier-bin")
        build = subprocess.run(
            ["go", "build", "-buildvcs=false", "-trimpath",
             "-o", verifier, "."],
            cwd=os.path.join(ROOT, "verifier"), env=env,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        if build.returncode != 0:
            print(build.stdout)
            print("FAIL verifier does not build")
            return 1
        result = subprocess.run(
            [verifier, "-workspace", os.path.join(ROOT, "workspace"),
             "-report", os.path.join(scratch, "contract_report.json"),
             "-label", "live"] + extra,
            cwd=ROOT, env=env)
        print("live_verify: workspace verdict exit=%d"
              % result.returncode)
        return result.returncode


if __name__ == "__main__":
    sys.exit(main())
