#!/usr/bin/env bash
# Build the workspace named by $1 (default: the shipped workspace),
# start it on an ephemeral loopback port and run the functional,
# regression and interaction suites against it over HTTP.
# Exit 0 means every check passed. Set REPORT and LABEL to control
# the deterministic JSON report the verifier writes.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORKSPACE="${1:-$ROOT/workspace}"
case "$WORKSPACE" in
  /*) ;;
  *) WORKSPACE="$ROOT/$WORKSPACE" ;;
esac
REPORT="${REPORT:-$ROOT/contract_report.json}"
LABEL="${LABEL:-workspace}"
export GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0
cd "$ROOT/verifier"
exec go run . -workspace "$WORKSPACE" -report "$REPORT" -label "$LABEL"
