#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# zombie-test.sh: does pasta reap server-initiated FINs on keep-alive conns?
#
# Reproduces the production leak: 1,727 CLOSE-WAIT sockets accumulated in
# pasta (Debian trixie's 0.0~git20250503 pasta snapshot) to the media box,
# which idle-closes keep-alive connections like openresty/Traefik do.
#
# Run ON THE HOST of a rootless-podman box (Debian 13, pasta backend).
# Baseline expectation on the buggy snapshot: N CLOSE-WAIT leaks per round.
# Gate for a fixed pasta/slirp4netns: 0 leaks, repeatedly.
#
# Usage: ./zombie-test.sh [rounds] [conns_per_round]
# PORT (environment variable, default 8080): the target port.
# TARGET (environment variable): the address the container connects to.
# It defaults to this host's primary address. On a box whose rootless
# containers cannot reach the host's own address, point it at another
# machine (the pasta state machine does not care where the target sits).
set -euo pipefail

ROUNDS=${1:-3}
CONNS=${2:-20}
PORT=${PORT:-8080}
IMG=alpine:latest

HOSTIP=$(ip -4 route get 1.1.1.1 | grep -oP 'src \K[^ ]+' | head -1)
TARGET=${TARGET:-$HOSTIP}
echo "target: $TARGET, server port: $PORT, $ROUNDS rounds x $CONNS conns"

# 1. Start the idle-close target on this host, unless TARGET is remote.
if [ "$TARGET" = "$HOSTIP" ]; then
	python3 "$(dirname "$0")/idle-server.py" "$PORT" 3 &
	SRV=$!
	trap 'kill $SRV 2>/dev/null || true; podman stop -t 2 passt-zombie-test 2>/dev/null || true' EXIT
	sleep 1
fi

cw() { ss -tn state close-wait dst "$TARGET:$PORT" 2>/dev/null | tail -n +2 | wc -l; }

fail=0
for r in $(seq 1 "$ROUNDS"); do
  before=$(cw)
  echo "--- round $r: close-wait before=$before"

  # 2. From a container, open $CONNS keep-alive connections that each sent
  #    one request, and hold them idle. The server answers, then FINs them
  #    after 3s idle; a correct pasta reaps both sides. The request makes
  #    the connection carry data before the FIN, which is the shape of the
  #    production traffic that exposed the bug.
  podman run --rm -d --name passt-zombie-test "$IMG" \
    sh -c "for i in \$(seq 1 $CONNS); do (printf 'GET / HTTP/1.1\r\nHost: test\r\n\r\n'; sleep 45) | nc $TARGET $PORT & done; sleep 75" \
    >/dev/null

  # 3. Wait past the server's idle-close (3s) + margin, while conns still held.
  sleep 20
  mid=$(cw)
  echo "    close-wait mid=$mid"
  echo "    (mid > 0 is normal: the host side of a half-closed conn stays in"
  echo "    CLOSE-WAIT while the container still holds it. The leak is a"
  echo "    socket that outlives the connection, checked below.)"

  # 4. Let the client side close too, then check the host reaps everything.
  podman stop -t 2 passt-zombie-test >/dev/null 2>&1 || true
  sleep 10
  after=$(cw)
  echo "    close-wait after=$after"

  if [ "$after" -gt "$before" ]; then
    echo "    LEAK: $((after - before)) CLOSE-WAIT sockets outlive the connection"
    fail=$((fail+1))
  else
    echo "    ok"
  fi
done

echo
if [ "$fail" -eq 0 ]; then
  echo "PASS: no CLOSE-WAIT sockets outlive their connection in $ROUNDS rounds"
else
  echo "FAIL: $fail/$ROUNDS rounds leaked CLOSE-WAIT sockets"
fi
exit "$fail"