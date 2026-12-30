#!/bin/sh
# Apply the alternative implementation to a workspace copy. It is a
# second, independently structured repair of the same contract:
# sequence anchored cursors, typed response views per client
# generation, table driven parameter parsing and a serializing
# idempotency ledger. The single canonical patch lives at
# solution/alt_impl.patch.
# Usage: sh solution/alt_impl/apply_alt_impl.sh [workspace-dir]
set -eu
export PYTHONDONTWRITEBYTECODE=1
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TARGET="${1:-$ROOT/workspace}"
case "$TARGET" in
  /*) ;;
  *) TARGET="$PWD/$TARGET" ;;
esac
python3 -B "$ROOT/solution/apply_patch.py" "$ROOT/solution/alt_impl.patch" "$TARGET"
echo "alternative implementation applied to $TARGET"
