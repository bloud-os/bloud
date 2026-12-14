# netbackend: the rootless network backend gate

These scripts prove a rootless network backend reaps keep-alive FINs
correctly. They exist because Debian 13's pasta
(`0.0~git20250503.587980c`) leaks a CLOSE-WAIT socket per out-of-order
FIN (bugs.passt.top#226): on the production box in December 2026 pasta
held 1,727 of them to one media machine, and container-to-LAN-service
calls timed out at random for a month before anyone looked here.

Run them on the host of a rootless-podman box (Debian 13, pasta
backend). A fixed pasta or slirp4netns must show 0 leaks and 0 connect
failures, repeatedly. The buggy snapshot must fail at least one of them,
or the harness cannot tell fix from no-fix.

## The tests

- `idle-server.py`: an HTTP/1.1 target that closes idle keep-alive
  connections after N seconds. It mimics the openresty/Traefik behavior
  that generated the FIN churn in production.
- `zombie-test.sh [rounds] [conns]`: from a rootless container, hold N
  keep-alive connections that each sent one request; the server FINs
  them; count host CLOSE-WAIT sockets. A CLOSE-WAIT mid-round is
  normal: the host side of a half-closed connection stays in CLOSE-WAIT
  while the container holds it. The leak is a socket that outlives the
  connection: the verdict fails a round when the post-close count is
  above the pre-round count, or when counts accumulate across rounds.
  This test guards FIN reaping; on its own it does not always
  reproduce the production bug (see the gate notes below).
- `stress-test.sh [attempts]`: sequential container-side connects to the
  target. Gate: 0 failures. The production bug was intermittent (~6/min
  under keep-alive churn), so if 2,000 attempts show 0 failures on the
  buggy build, raise to 10,000 and/or interleave zombie-test rounds.

Both tests take the target port from the `PORT` environment variable
(default 8080) and the target address from `TARGET` (default: this
host's primary address). Pick a port that a running Bloud stack does
not hold: its Traefik answers on 8080, and a test that hits Traefik
instead of `idle-server.py` proves nothing. When the box's rootless
containers cannot reach the host's own address, set `TARGET` to
another machine and run `idle-server.py` there; the pasta state
machine does not care where the target sits.

## The gate

In order, on a Debian 13 box with podman 5.4 and the pasta backend:

1. **Baseline.** Run both tests against the distro pasta. zombie-test
   must FAIL. stress-test should show failures, or be scaled up until
   it does. No baseline means the harness proves nothing.
2. **Candidate.** Install the fixed backend (the bundled binary through
   `packaging/scripts/pasta-backend.sh ensure`, or a distro upgrade past
   the minimum), restart the stack so the running pasta processes pick
   it up, re-run: both must PASS.
3. **E2E.** bloud plus at least one MCP wrapper (arr-mcp); loop MCP
   `tools/call` (stack_health, get_queue) for at least 2 hours spanning
   poller cycles: 100% success, and CLOSE-WAIT to external origins stays
   near 0 over 24h.
4. **Regression sweep.** The full bloud e2e suite passes with the new
   backend, especially anything touching container networking (Traefik
   routing, SSO callbacks, OIDC).

Gates 1 and 2 need a real rootless-podman kernel environment, so they
run as a nightly or a labeled-runner job, not per-PR. The version-check
unit tests (`services/host-agent/internal/netutil`) and
`packaging/scripts/verify-deps.sh` run per-PR as usual.

### Gate notes from the first run (Lima dev VM, Debian 13, arm64)

The gate ran on the Lima dev VM (Debian 13, arm64, podman 5.4.2) with
the target on the Mac host, because this VM's rootless containers
cannot reach the VM's own address. It could not demonstrate the pasta
delta on this box, and the record is kept so nobody re-derives it:

- **Baseline, buggy trixie pasta** (`0.0~git20250503.587980c`):
  stress-test failed 2/2000, then 0/2000, then 11/10000. zombie-test
  showed no true leak: an idle FIN on an established connection is
  reaped correctly even by the buggy build.
- **Candidate, the fixed build** (the same `0.0~git20261204.a39d958`
  bytes the production box was hand-fixed with, installed through
  `pasta-backend.sh ensure`): stress-test failed 0/2000, then 28/10000.
  zombie-test clean.
- **Control, the host itself** (no pasta in the path): 5/2000 connect
  failures against the same target.

The failure rates are the same for both builds and for the host: the
failures are path noise (container-to-target through the VM's NAT to
the Mac target), not the pasta bug. Two things keep this box from
demonstrating the delta:

1. The production trigger is an out-of-order FIN or data-at-the-
   handshake-boundary under real keep-alive churn on x86 hardware. The
   upstream fix ("tcp: Handle data and FIN in TAP_SYN_RCVD like in
   established connections") is about exactly that, and the upstream
   reproducer forced out-of-order segments on the tap. The idle-close
   shape here generates clean, in-order FINs, which the buggy build
   handles correctly, and this VM's container network path adds its own
   ~0.1% noise on top.
2. The VM is arm64; production is x86_64.

What the gate did verify on this box: the whole install mechanism
(fetch, hash check, divert, replace, state file, restore), and that
the fixed binary reaps FINs cleanly (zombie-test, corrected
riterion). The fix itself stands on the production field evidence
(1,727 CLOSE-WAIT to 0 with the same binary) and the upstream source
diff. A box where the production trigger reproduces is the place to
run gates 1 and 2 for a release; the production box itself was fixed
and verified with these same bytes.

## Where these came from

Copied from `~/setup/pasta-upgrade/harness/` on the production box,
where they verified the hand-applied fix on 2026-12-13. The first gate
run in this repository used the Lima dev VM (Debian 13, arm64) instead
of an x86_64 box; the gate notes above record what it showed and what
it could not.