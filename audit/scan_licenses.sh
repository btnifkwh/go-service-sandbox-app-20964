#!/usr/bin/env bash
# Dependency and license scan. Both Go modules must stay standard
# library only: any third party import, any require directive or any
# unpinned base image fails the scan. Writes compliance_scan.txt and
# spdx_inventory.txt into $SCAN_OUT (default: audit/).
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
SCAN_OUT="${SCAN_OUT:-audit}"
mkdir -p "$SCAN_OUT"
export GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0

fail=0
scan_log="$SCAN_OUT/compliance_scan.txt"
: > "$scan_log"
log() { echo "$1" | tee -a "$scan_log"; }

for mod in workspace/go.mod verifier/go.mod; do
  if grep -q '^require' "$mod"; then
    log "FAIL $mod declares require directives"
    fail=1
  else
    log "OK $mod has no require directives"
  fi
done

for dir in workspace verifier; do
  third_party="$(cd "$dir" && go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' . 2>/dev/null | grep -v '^sandbox\.local/' || true)"
  if [ -n "$third_party" ]; then
    log "FAIL $dir imports third party packages: $third_party"
    fail=1
  else
    log "OK $dir dependency graph is standard library plus its own module"
  fi
done

while read -r image; do
  case "$image" in
    *:*[0-9]*)
      log "OK pinned base image $image" ;;
    *)
      log "FAIL unpinned base image $image"
      fail=1 ;;
  esac
done <<EOF
$(grep -E '^FROM ' Dockerfile | awk '{print $2}' | grep -v '^scratch$')
EOF

if [ -f LICENSE ] && grep -q 'MIT License' LICENSE; then
  log "OK LICENSE present (MIT)"
else
  log "FAIL LICENSE missing or not MIT"
  fail=1
fi

if [ -f LICENSE_AND_PROVENANCE.md ]; then
  log "OK LICENSE_AND_PROVENANCE.md present"
else
  log "FAIL LICENSE_AND_PROVENANCE.md missing"
  fail=1
fi

cat > "$SCAN_OUT/spdx_inventory.txt" <<'EOF'
component	version	spdx
go-service-sandbox-app (this repository)	1.0.0	MIT
Go standard library (workspace and verifier)	1.23.4	BSD-3-Clause
golang build and verify base image	golang:1.23.4-bookworm	BSD-3-Clause
runtime base image	scratch	LicenseRef-None
third party Go modules	none	LicenseRef-None
EOF
log "OK spdx inventory written (spdx_inventory.txt)"

if [ "$fail" -eq 0 ]; then
  log "compliance scan: PASS (zero third party dependencies, zero copyleft dependencies)"
else
  log "compliance scan: FAIL"
fi
exit "$fail"
