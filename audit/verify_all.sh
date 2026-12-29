#!/usr/bin/env bash
# Full audit pipeline for go-service-sandbox-app.
#
#   bash audit/verify_all.sh
#
# Checks package structure, the checksum manifest and the license
# scan, then exercises four variants in a scratch directory: the
# shipped workspace must FAIL the verifier, the reference repair must
# PASS twice with identical report hashes, the alternative
# implementation must PASS, and each negative control must FAIL.
# Exits 0 only when that whole pattern holds. Nothing in the repo is
# modified unless AUDIT_WRITE=1 refreshes the committed logs under
# audit/ (regenerate audit/SHA256SUMS afterwards).
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
export GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0

SCRATCH="$(mktemp -d)"
trap 'rm -rf "$SCRATCH"' EXIT
fail=0

echo "== structure =="
for required in \
  task.yaml instruction.md README.md compatibility_matrix.md \
  Dockerfile docker-compose.yml LICENSE LICENSE_AND_PROVENANCE.md \
  workspace/go.mod workspace/main.go workspace/handlers.go \
  workspace/store.go workspace/model.go workspace/fixtures/clients.json \
  verifier/run_verifier.sh verifier/main.go verifier/test_functional.go \
  verifier/test_regression.go verifier/test_interaction.go \
  solution/solve.sh solution/reference.patch solution/alt_impl.patch \
  solution/alt_impl/apply_alt_impl.sh solution/alt_impl/alt_impl.patch \
  audit/verify_all.sh audit/scan_licenses.sh audit/apply_patch.go \
  audit/controls/hardcoded_first_page.patch \
  audit/controls/idempotency_shortcut.patch \
  audit/controls/legacy_dropped.patch; do
  if [ -f "$required" ]; then
    echo "OK present $required"
  else
    echo "FAIL missing $required"
    fail=1
  fi
done

echo "== checksum manifest =="
if [ -f audit/SHA256SUMS ]; then
  if sha256sum -c audit/SHA256SUMS > "$SCRATCH/manifest.log" 2>&1; then
    echo "OK sha256sum -c audit/SHA256SUMS ($(grep -c ': OK' "$SCRATCH/manifest.log") files)"
  else
    echo "FAIL sha256sum -c audit/SHA256SUMS"
    grep -v ': OK' "$SCRATCH/manifest.log" || true
    if [ "${AUDIT_WRITE:-0}" != "1" ]; then
      fail=1
    else
      echo "note: AUDIT_WRITE=1 refreshes logs, manifest must be regenerated after this run"
    fi
  fi
else
  echo "FAIL audit/SHA256SUMS missing"
  if [ "${AUDIT_WRITE:-0}" != "1" ]; then
    fail=1
  fi
fi

echo "== license scan =="
if SCAN_OUT="$SCRATCH" bash audit/scan_licenses.sh; then
  echo "OK license scan"
else
  echo "FAIL license scan"
  fail=1
fi

echo "== build verifier =="
if (cd verifier && go build -trimpath -o "$SCRATCH/verifier" .); then
  echo "OK verifier builds"
else
  echo "FAIL verifier does not build"
  exit 1
fi
if (cd verifier && go vet ./...); then
  echo "OK go vet verifier"
else
  echo "FAIL go vet verifier"
  fail=1
fi

# run_variant <label> <workspace-dir> <expect: pass|fail> <log-file>
run_variant() {
  local label="$1" dir="$2" expect="$3" log="$4"
  "$SCRATCH/verifier" -workspace "$dir" \
    -report "$SCRATCH/report-$label.json" -label "$label" > "$log" 2>&1
  local rc=$?
  local summary
  summary="$(grep '^verifier label=' "$log" || echo 'verifier produced no summary')"
  if { [ "$expect" = "pass" ] && [ "$rc" -eq 0 ]; } || { [ "$expect" = "fail" ] && [ "$rc" -ne 0 ]; }; then
    echo "OK $label expected $expect: $summary"
  else
    echo "FAIL $label expected $expect but exit=$rc: $summary"
    fail=1
  fi
}

echo "== baseline (nop) must fail =="
run_variant nop "$ROOT/workspace" fail "$SCRATCH/nop_result.txt"

echo "== reference repair must pass twice, identical reports =="
cp -r workspace "$SCRATCH/ref"
bash solution/solve.sh "$SCRATCH/ref" > "$SCRATCH/solve.log" 2>&1 || { echo "FAIL solve.sh"; cat "$SCRATCH/solve.log"; fail=1; }
if (cd "$SCRATCH/ref" && go vet ./...); then
  echo "OK go vet reference workspace"
else
  echo "FAIL go vet reference workspace"
  fail=1
fi
run_variant oracle "$SCRATCH/ref" pass "$SCRATCH/oracle_result.txt"
"$SCRATCH/verifier" -workspace "$SCRATCH/ref" \
  -report "$SCRATCH/report-oracle-second.json" -label oracle > "$SCRATCH/oracle_second.log" 2>&1
hash_one="$(sha256sum "$SCRATCH/report-oracle.json" | awk '{print $1}')"
hash_two="$(sha256sum "$SCRATCH/report-oracle-second.json" | awk '{print $1}')"
{
  echo "$hash_one  contract_report.json (reference run 1)"
  echo "$hash_two  contract_report.json (reference run 2)"
} > "$SCRATCH/repro_hashes.txt"
if [ "$hash_one" = "$hash_two" ]; then
  echo "OK reproducible report hash $hash_one"
else
  echo "FAIL report hashes differ: $hash_one vs $hash_two"
  fail=1
fi

echo "== alternative implementation must pass =="
cp -r workspace "$SCRATCH/alt"
bash solution/alt_impl/apply_alt_impl.sh "$SCRATCH/alt" > "$SCRATCH/alt_apply.log" 2>&1 || { echo "FAIL apply_alt_impl.sh"; cat "$SCRATCH/alt_apply.log"; fail=1; }
if (cd "$SCRATCH/alt" && go vet ./...); then
  echo "OK go vet alternative workspace"
else
  echo "FAIL go vet alternative workspace"
  fail=1
fi
run_variant alt "$SCRATCH/alt" pass "$SCRATCH/alt_impl_result.txt"

echo "== negative controls must fail =="
: > "$SCRATCH/negative_controls.txt"
for control in hardcoded_first_page idempotency_shortcut legacy_dropped; do
  rm -rf "$SCRATCH/control"
  cp -r "$SCRATCH/ref" "$SCRATCH/control"
  if ! go run "$ROOT/audit/apply_patch.go" "$SCRATCH/control" "$ROOT/audit/controls/$control.patch" 2>/dev/null \
      && ! (cd "$SCRATCH/control" && git apply "$ROOT/audit/controls/$control.patch"); then
    echo "FAIL control $control patch does not apply"
    fail=1
    continue
  fi
  {
    echo "control: $control (audit/controls/$control.patch on the reference repair)"
  } >> "$SCRATCH/negative_controls.txt"
  run_variant "control-$control" "$SCRATCH/control" fail "$SCRATCH/control-$control.log"
  cat "$SCRATCH/control-$control.log" >> "$SCRATCH/negative_controls.txt"
  echo "" >> "$SCRATCH/negative_controls.txt"
done

if [ "${AUDIT_WRITE:-0}" = "1" ]; then
  echo "== writing audit logs =="
  cp "$SCRATCH/nop_result.txt" audit/nop_result.txt
  cp "$SCRATCH/oracle_result.txt" audit/oracle_result.txt
  cp "$SCRATCH/alt_impl_result.txt" audit/alt_impl_result.txt
  cp "$SCRATCH/negative_controls.txt" audit/negative_controls.txt
  cp "$SCRATCH/compliance_scan.txt" audit/compliance_scan.txt
  cp "$SCRATCH/spdx_inventory.txt" audit/spdx_inventory.txt
  cp "$SCRATCH/repro_hashes.txt" audit/repro_hashes.txt
  cp "$SCRATCH/report-oracle.json" audit/contract_report.json
  echo "OK audit logs refreshed, regenerate audit/SHA256SUMS before committing"
fi

echo "== summary =="
if [ "$fail" -eq 0 ]; then
  echo "verify_all: PASS (nop fails, reference passes twice reproducibly, alternative passes, 3 negative controls fail)"
else
  echo "verify_all: FAIL"
fi
exit "$fail"
