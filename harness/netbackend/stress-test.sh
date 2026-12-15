#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# stress-test.sh: connect-failure rate from INSIDE a rootless container
# to a host-local target, over many short-lived connections.
#
# The production failure mode: container->target TCP connects intermittently
# time out through pasta while host->target is 100% (900/900 measured on
# the bloud box). This harness measures the container-side rate so old vs
# new pasta can be compared head-to-head. The shape mirrors the upstream
# reproducer (podman#27164): a sequential nc loop from inside a container.
#
# Run ON THE HOST of a rootless-podman box (Debian 13, pasta backend).
# Gate for the fix: 0 failures across all attempts.
#
# Usage: ./stress-test.sh [attempts]
# PORT (environment variable, default 8080): the target port.
# TARGET (environment variable): the address the container connects to.
# It defaults to this host's primary address. On a box whose rootless
# containers cannot reach the host's own address, point it at another
# machine.
set -euo pipefail

ATTEMPTS=${1:-2000}
PORT=${PORT:-8080}
IMG=alpine:latest

HOSTIP=$(ip -4 route get 1.1.1.1 | grep -oP 'src \K[^ ]+' | head -1)
TARGET=${TARGET:-$HOSTIP}
echo "target: $TARGET, port: $PORT, $ATTEMPTS sequential attempts from inside a container"

if [ "$TARGET" = "$HOSTIP" ]; then
	python3 "$(dirname "$0")/idle-server.py" "$PORT" 3 &
	SRV=$!
	trap 'kill $SRV 2>/dev/null || true; podman stop -t 2 passt-stress 2>/dev/null || true' EXIT
	sleep 1
fi

podman run --rm -d --name passt-stress "$IMG" sleep infinity >/dev/null

podman exec passt-stress sh -c "
  ok=0; bad=0; i=0
  while [ \$i -lt $ATTEMPTS ]; do
    if printf 'GET / HTTP/1.0\r\n\r\n' | nc -w 5 $TARGET $PORT >/dev/null 2>&1; then
      ok=\$((ok+1))
    else
      bad=\$((bad+1))
      echo \"FAIL attempt \$i at \$(date +%T)\" >&2
    fi
    i=\$((i+1))
    [ \$((i % 100)) -eq 0 ] && echo \"progress: \$i/\$ATTEMPTS, \$bad failures\" >&2
  done
  echo \"RESULT ok=\$ok bad=\$bad\"
" 2>&1 | tee /tmp/stress-test.log | grep -E 'FAIL|progress|RESULT'

if grep -q 'RESULT ok='"$ATTEMPTS"' bad=0' /tmp/stress-test.log; then
  echo; echo "PASS: 0/$ATTEMPTS container-side connect failures"
  rc=0
else
  echo; echo "FAIL: see /tmp/stress-test.log"
  rc=1
fi

podman stop -t 2 passt-stress >/dev/null 2>&1 || true
exit $rc