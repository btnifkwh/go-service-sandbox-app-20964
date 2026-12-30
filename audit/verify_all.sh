#!/bin/sh
# Full audit pipeline for go-service-sandbox-app.
#
#   sh audit/verify_all.sh
#
# Thin POSIX wrapper around audit/verify_all.py: structure, checksum
# manifest, compliance scan, baseline must fail, reference must pass
# twice reproducibly, alternative must pass, negative controls must
# fail, and with REQUIRE_LIVE_INFRA=1 the repaired variants also run
# against the real Postgres and Redis containers. The exit code is
# the pipeline verdict, propagated without any pipe in between.
set -u
export PYTHONDONTWRITEBYTECODE=1
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
if ! command -v go >/dev/null 2>&1; then
  if [ -x "$HOME/work/tools/go/bin/go" ]; then
    PATH="$HOME/work/tools/go/bin:$PATH"
    export PATH
  fi
fi
exec python3 -B audit/verify_all.py "$@"
