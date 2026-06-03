#!/usr/bin/env bash
# Smoke test against a real bastion. Requires:
#   - jpipe binary in $PATH or ./bin
#   - ~/.jpipe/config.yaml with at least one jumpserver
#   - working ssh access to that jumpserver
#
# Usage:  scripts/smoke.sh <jumper>/<asset>
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: $0 <jumper>/<asset>" >&2
  exit 1
fi
TARGET=$1
JPIPE=${JPIPE:-./bin/jpipe}

if [ ! -x "$JPIPE" ]; then
  JPIPE=$(command -v jpipe)
fi

echo "starting daemon in background..."
"$JPIPE" serve >/tmp/jpipe-smoke.log 2>&1 &
DAEMON_PID=$!
trap "kill $DAEMON_PID 2>/dev/null || true" EXIT

# Wait for daemon to come up
for _ in $(seq 1 30); do
  if "$JPIPE" ping >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

echo "running selftest against $TARGET..."
"$JPIPE" selftest "$TARGET"
echo "smoke: ok"
