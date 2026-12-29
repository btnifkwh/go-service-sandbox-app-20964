#!/usr/bin/env bash
# Apply the reference repair to a workspace copy.
# Usage: bash solution/solve.sh [workspace-dir]
# The default target is the shipped workspace next to this script;
# the audit pipeline always passes a scratch copy so the shipped
# baseline stays intact.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-$ROOT/workspace}"
case "$TARGET" in
  /*) ;;
  *) TARGET="$PWD/$TARGET" ;;
esac
cd "$TARGET"
# Prefer the Go standard library applier so no git, patch or python3
# needs to exist in the image; fall back to git or patch if present.
if command -v go >/dev/null 2>&1 && go run "$ROOT/audit/apply_patch.go" "$TARGET" "$ROOT/solution/reference.patch" 2>/dev/null; then
  :
elif git apply --check "$ROOT/solution/reference.patch" 2>/dev/null; then
  git apply "$ROOT/solution/reference.patch"
elif patch -p1 --dry-run < "$ROOT/solution/reference.patch" >/dev/null 2>&1; then
  patch -p1 < "$ROOT/solution/reference.patch"
else
  echo "reference patch does not apply cleanly to $TARGET" >&2
  exit 1
fi
echo "reference repair applied to $TARGET"
