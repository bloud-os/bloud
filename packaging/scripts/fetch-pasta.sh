#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# fetch-pasta: download the pinned fixed pasta .deb for one architecture
# into packaging/pasta/, and check it against SHA256SUMS.
#
# The pool entry for a version is removed when a newer version enters
# unstable, so the .deb is committed in packaging/pasta/ and this script
# exists for two moments: fetching a new architecture, and re-checking a
# committed package after the pin moves. See packaging/pasta/README.md.
set -eu

ARCH="${1:-amd64}"
VERSION=0.0~git20261204.a39d958-1
POOL=http://deb.debian.org/debian/pool/main/p/passt
NAME="passt_${VERSION}_${ARCH}.deb"
DIR=$(CDPATH= cd -- "$(dirname -- "$0")/../pasta" && pwd)

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

echo "fetching $POOL/$NAME"
curl -fsSLo "$tmp" "$POOL/$NAME"

# sha256sum is coreutils on Debian; macOS has shasum.
if command -v sha256sum >/dev/null 2>&1; then
	sum=$(sha256sum "$tmp" | cut -d' ' -f1)
else
	sum=$(shasum -a 256 "$tmp" | cut -d' ' -f1)
fi

recorded=$(awk -v name="$NAME" '$2 == name {print $1}' "$DIR/SHA256SUMS" 2>/dev/null || true)
if [ -z "$recorded" ]; then
	echo "SHA256SUMS has no entry for $NAME." >&2
	echo "computed sha256: $sum" >&2
	echo "Verify it against Debian's Packages index for this version, then add" >&2
	echo "this line to packaging/pasta/SHA256SUMS and re-run this script:" >&2
	echo "$sum  $NAME" >&2
	exit 1
fi
if [ "$recorded" != "$sum" ]; then
	echo "sha256 mismatch for $NAME:" >&2
	echo "  recorded: $recorded" >&2
	echo "  fetched:  $sum" >&2
	exit 1
fi

echo "sha256 verified: $sum"
cp "$tmp" "$DIR/$NAME"
echo "stored $DIR/$NAME"