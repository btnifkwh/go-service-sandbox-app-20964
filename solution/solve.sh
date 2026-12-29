#!/bin/sh
# Apply the reference repair to a workspace copy.
# Usage: sh solution/solve.sh [workspace-dir]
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
# The Go standard library applier in audit/apply_patch.go is the
# only mechanism, so the image needs sh and go and nothing else.
if go run "$ROOT/audit/apply_patch.go" "$TARGET" "$ROOT/solution/reference.patch" 2>/dev/null; then
  :
else
  echo "reference repair does not apply cleanly to $TARGET" >&2
  exit 1
fi
echo "reference repair applied to $TARGET"
