# The rootless network backend

Bloud runs every app container in a rootless podman network namespace.
The backend that gives those containers their network is pasta, from the
Debian `passt` package, on podman 5. The build Debian 13 ships has a TCP
bug, and this document is what to do when that bug shows its face:
container network calls time out at random while the same calls from the
host succeed.

## The symptom

Calls from a container to a network service fail at random and recover
at random. The same call succeeds seconds after it failed. The host
itself reaches the target without a single failure. Typical shapes, all
seen on the production box in December 2026:

- `Connect Timeout Error (attempted address: movies.thebloud.org:443, timeout: 10000ms)`
- `lidarr unreachable: circuit breaker is open after 5 consecutive failures`
- A background health poller failing several times per minute, all day,
  with no user action in between.

It is not auth: a stale token fails fast with HTTP 401, not a TCP
connect timeout. It is not the MCP transport: local calls answer
instantly, errors included. It is not DNS.

## The diagnosis path

This is the path that took hours on the production box. Follow it in
order; each step rules one thing out.

1. **Compare host and container.** From the host, run many TCP connects
   to the target (`for i in $(seq 900); do nc -z -w2 TARGET 443 || echo fail $i; done`).
   If the host is clean and the containers fail, the fault is between
   the container and the host, which is the rootless network backend.
2. **Count CLOSE-WAIT sockets.** `ss -tn state close-wait` on the host.
   A healthy box shows a handful. A buggy pasta leaks one per
   out-of-order FIN: the production pasta process held 1,727 of them to
   a single target. Cross-check that they belong to pasta: compare
   `/proc/<pasta-pid>/fd` inodes against `ss -te`.
3. **Check the pasta version.** `dpkg-query -W -f='${Version}' passt`.
   Debian 13 ships `0.0~git20250503.587980c-2+deb13u1`, which has the
   bug. The fixed minimum is `0.0~git20261204.a39d958-1`. The October
   2026 build (`20261002`) does not contain the fix; do not use it.
4. **Check the agent log.** bloud warns at every startup when the
   backend is below the minimum: search the host-agent log for "rootless
   network backend".

## The bug

Upstream bug bugs.passt.top#226: `tcp_tap_handler()` handled a FIN
arriving in the same segment as the handshake, and out-of-order FINs
generally, without sequence checks. An out-of-order FIN produced an
empty EOF, lost data, or a connection reset, and the host side of the
connection stayed in CLOSE-WAIT. The fix reached upstream 2026-12-01.
The same bug class has three Red Hat advisories (RHBA-2025:19597,
RHBA-2025:23314, RHBA-2026:18849), and podman#27164 is the identical
field signature on the same snapshot: host-to-target 100% reliable,
container-to-target random failures, fixed by switching the backend.

The bug was latent from the October install and appeared "new" in
November because bloud 0.2.9 recreated the `arr-mcp` wrapper with
v1.77.0, which holds persistent keep-alive connections to every service.
That keep-alive churn was the amplifier that generated the FINs; the
network bug was the cause.

## What bloud does about it

- `bloud.deb` carries a fixed pasta binary at `/usr/lib/bloud/pasta`,
  extracted from Debian's own fixed package (provenance in
  [packaging/pasta/README.md](../../packaging/pasta/README.md)).
- The postinstall script replaces the distro backend only when the
  installed passt is below the fixed minimum, via `dpkg-divert`
  ([packaging/scripts/pasta-backend.sh](../../packaging/scripts/pasta-backend.sh)).
  A fixed distro is never touched, and removing bloud restores the
  distro binary.
- The host-agent checks the backend at every startup and logs a warning
  when it is below the minimum
  ([services/host-agent/internal/netutil/pasta.go](../../services/host-agent/internal/netutil/pasta.go)).
- `packaging/scripts/verify-deps.sh` fails the build when the bundled
  binary is below the minimum.

After a replacement, running containers keep the old backend until the
stack restarts: stop the containers, and the agent brings them back with
the fixed backend.

## Fixing a box by hand

When you cannot wait for a bloud release:

```bash
# 1. Confirm the diagnosis: many CLOSE-WAIT sockets, and a passt below
#    the fixed minimum 0.0~git20261204.a39d958-1.
ss -tn state close-wait
dpkg-query -W -f='${Version}' passt

# 2. Install a fixed passt (Debian unstable's build, hash recorded in
#    packaging/pasta/SHA256SUMS), or switch the backend to slirp4netns.
sudo apt install ./passt_0.0~git20261204.a39d958-1_amd64.deb

# 3. Restart the stack so the running pasta processes pick up the new
#    binary: the netns infrastructure tears down when the last container
#    stops.
```

## Verifying a backend

[harness/netbackend/](../../harness/netbackend/) holds the gate: a
zombie test that counts CLOSE-WAIT leaks under keep-alive FIN churn, and
a stress test that counts container-side connect failures. A fixed
backend must show 0 and 0; the buggy snapshot must fail at least one, or
the harness proves nothing. The gate runs as a nightly or labeled job,
not per-PR.