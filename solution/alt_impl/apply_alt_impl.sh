#!/usr/bin/env bash
# Apply the alternative implementation to a workspace copy. It is a
# second, independently structured repair of the same contract:
# map backed store with an order index, per key idempotency locks,
# checksummed cursors and typed response structs.
# Usage: bash solution/alt_impl/apply_alt_impl.sh [workspace-dir]
set -eu
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TARGET="${1:-$ROOT/workspace}"
case "$TARGET" in
  /*) ;;
  *) TARGET="$PWD/$TARGET" ;;
esac
cd "$TARGET"
if command -v go >/dev/null 2>&1 && go run "$ROOT/audit/apply_patch.go" "$TARGET" "$ROOT/solution/alt_impl/alt_impl.patch" 2>/dev/null; then
  :
elif git apply --check "$ROOT/solution/alt_impl/alt_impl.patch" 2>/dev/null; then
  git apply "$ROOT/solution/alt_impl/alt_impl.patch"
elif patch -p1 --dry-run < "$ROOT/solution/alt_impl/alt_impl.patch" >/dev/null 2>&1; then
  patch -p1 < "$ROOT/solution/alt_impl/alt_impl.patch"
else
  echo "alternative patch does not apply cleanly to $TARGET" >&2
  exit 1
fi
echo "alternative implementation applied to $TARGET"
