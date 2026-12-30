#!/bin/sh
# Apply the reference repair to a workspace copy.
# Usage: sh solution/solve.sh [workspace-dir]
# The default target is the shipped workspace next to this script;
# the audit pipeline always passes a scratch copy so the shipped
# baseline stays intact. Application is idempotent: a target that
# already carries the reference repair, or the alternative
# implementation, is converted cleanly.
set -eu
export PYTHONDONTWRITEBYTECODE=1
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-$ROOT/workspace}"
case "$TARGET" in
  /*) ;;
  *) TARGET="$PWD/$TARGET" ;;
esac
python3 -B "$ROOT/solution/apply_patch.py" "$ROOT/solution/reference.patch" "$TARGET"
echo "reference repair applied to $TARGET"
