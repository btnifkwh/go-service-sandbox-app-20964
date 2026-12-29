#!/bin/sh
# Apply the alternative implementation to a workspace copy. It is a
# second, independently structured repair of the same contract:
# map backed store with an order index, per key idempotency locks,
# checksummed cursors and typed response structs.
# Usage: sh solution/alt_impl/apply_alt_impl.sh [workspace-dir]
set -eu
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TARGET="${1:-$ROOT/workspace}"
case "$TARGET" in
  /*) ;;
  *) TARGET="$PWD/$TARGET" ;;
esac
cd "$TARGET"
if go run "$ROOT/audit/apply_patch.go" "$TARGET" "$ROOT/solution/alt_impl/alt_impl.patch" 2>/dev/null; then
  :
else
  echo "alternative repair does not apply cleanly to $TARGET" >&2
  exit 1
fi
echo "alternative implementation applied to $TARGET"
