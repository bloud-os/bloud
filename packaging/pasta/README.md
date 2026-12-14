# The bundled pasta backend

bloud.deb carries a fixed `pasta` binary at `/usr/lib/bloud/pasta`. The
postinstall script puts it in podman's path only when the distro's passt
is below the fixed minimum, so a healthy distro is never touched.

## Why the binary is here

Debian 13 ships pasta `0.0~git20250503.587980c`, a May-2025 snapshot with
a TCP bug: an out-of-order FIN in `tcp_tap_handler` leaks a CLOSE-WAIT
socket per affected connection and can drop data (bugs.passt.top#226;
the same field signature is podman#27164). On a Bloud box this surfaces
as container-to-LAN-service calls that time out at random while the same
calls from the host succeed, and it took hours to trace on the production
box in December 2026 (1,727 CLOSE-WAIT sockets held by pasta to one media
machine). The fix reached upstream 2026-12-01. Debian unstable packaged
it as `0.0~git20261204.a39d958-1` on 2026-12-04; the October 2026 build
(`20261002`) does not contain the fix, and the trixie point-release
timing is unknown, so the fix ships with bloud instead of waiting for the
distro.

The full debugging path is in [docs/operations/network-backend.md](../../docs/operations/network-backend.md),
and the verification harness is in [harness/netbackend/](../../harness/netbackend/).

## Provenance

The binary comes from Debian's own build of the fixed source, not from a
build bloud performs. The chain, verified 2026-12-13:

- Upstream fix: bugs.passt.top#226, applied upstream 2026-12-01. The
  pinned build is upstream commit `a39d958` (2026-12-04), packaged by
  Debian as `0.0~git20261204.a39d958-1`.
- Source tarball `passt_0.0~git20261204.a39d958.orig.tar.xz`, sha256
  `664e4c8dc7fddf7acc250685eeb39ab0fc4c9d4e3ea2ab135ec226f5d0864a50`
  (recorded in the maintainer-signed `.dsc` of the same version).
- Binary packages, sha256 recorded in [SHA256SUMS](SHA256SUMS) and
  confirmed against Debian unstable's `Packages` index:
  - `passt_0.0~git20261204.a39d958-1_amd64.deb`:
    `f9ce9d90d77a4a32c13fc34285485608eb9f798e55a6f92dceb05a18552f43a3`
    (the build the production box was hand-fixed with)
  - `passt_0.0~git20261204.a39d958-1_arm64.deb`:
    `23e8e3731b2574bf74cc024c1e5cae1af7b70d7500d3ecd3995388f26a008eb4`

Pool location: `http://deb.debian.org/debian/pool/main/p/passt/`. A pool
entry is removed when a newer version enters unstable, so the packages are
committed here rather than fetched at install time: an install a year from
now must not depend on a pool entry that Debian has since recycled.

`./bloud package` checks the package against SHA256SUMS before it extracts
the binary, so a corrupted or substituted file fails the build.

## What the package carries, and what it does not

Only the generic `pasta` binary is bundled. The distro package also ships
a `pasta.avx2` variant, and the generic binary re-execs `<self>.avx2`
when the CPU supports AVX2. The postinstall script therefore diverts both
paths and installs the generic build at `/usr/bin/pasta`, leaving
`/usr/bin/pasta.avx2` empty on purpose: pasta's own fallback then runs the
generic build, which is the fixed one. The cost is the AVX2 checksum
optimization on x86 hosts; the benefit is one binary that is correct on
every architecture. The production-verified fix (`apt install` of the same
build) kept the real avx2 variant; the divergence is the optimization
only, not the fix.

`passt` itself (the rootful-mode binary) is not diverted: bloud runs
rootless podman, which uses `pasta` only.

The binary is GPL-2+. Its copyright file ships at
`/usr/share/doc/bloud/pasta-copyright`.

## When the pin changes

When Debian trixie itself ships a fixed passt (point release or
backports), a future bloud release can drop the bundled binary: the
postinstall logic already takes the no-op path when the distro version is
at or above the minimum. To move the pin to a newer fixed build:

1. `packaging/scripts/fetch-pasta.sh <arch>` downloads the new `.deb`,
   checks it against SHA256SUMS, and prints what to do.
2. Add the new hash to SHA256SUMS and remove the old package.
3. Bump `PastaMinimumVersion` in
   `services/host-agent/internal/netutil/pasta.go` only if the fix moved.
4. Re-run the harness gate: `harness/netbackend/` on a Debian 13 box.