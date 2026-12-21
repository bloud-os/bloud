#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# Bloud installer: fetch the published .deb and install it with apt.
#
# Nothing else. The provisioning a fresh install needs (the unprivileged
# "bloud" user, its subuid/subgid ranges, /var/lib/bloud, linger, the
# unprivileged-port sysctl, the user-level host-agent service) belongs to the
# package's own maintainer scripts, not to this file: this script is not
# covered by the packaging tests, so anything that lived here could drift from
# the package it installs. The verification flow below is covered by
# cli/install_script_test.go.
#
#   curl -fsSL https://github.com/bloud-os/bloud/releases/latest/download/install.sh | sudo sh

set -eu

REPO="bloud-os/bloud"
# The trust anchor for the provenance check: the workflow that built and
# attested the release. See docs/operations/releases.md.
SIGNER_WORKFLOW="bloud-os/bloud/.github/workflows/release-publish.yml"

# The repository publishes immutable releases: GitHub's release immutability
# setting is on, so once a release is published its assets can never be added,
# replaced, or deleted, and its tag can never be moved. A rolling fixed-name
# asset is therefore impossible, because the release behind it would have to be
# rewritten on every push. A release is cut by a vMAJOR.MINOR.PATCH tag, and the
# newest of those is resolved here, at install time. See
# docs/operations/releases.md.
#
# Resolution is unauthenticated on purpose. Asking a first-time user for a
# GitHub token is a barrier to entry this install path should not have, and one
# call per install sits well inside the anonymous ceiling of 60 requests per
# hour per IP.
api="https://api.github.com/repos/$REPO/releases?per_page=30"
if ! json="$(curl -fsSL -H 'Accept: application/vnd.github+json' "$api")"; then
	printf 'bloud: could not read the release list from %s.\n' "$REPO" >&2
	printf '       A 403 here means the anonymous limit was hit: 60 requests\n' >&2
	printf '       per hour per IP. Wait a while and retry.\n' >&2
	exit 1
fi

# The release list is newest first, so the first .deb asset is the current
# build. Matching the .deb suffix rather than the tag prefix keeps this working
# if the repository ever ships another kind of release alongside it.
url="$(printf '%s' "$json" |
	tr ',' '\n' |
	sed -n 's/.*"browser_download_url"[[:space:]]*:[[:space:]]*"\([^"]*\.deb\)".*/\1/p' |
	head -n 1)"

if [ -z "$url" ]; then
	printf 'bloud: no published .deb found in %s\n' "$REPO" >&2
	printf '       Browse https://github.com/%s/releases by hand.\n' "$REPO" >&2
	exit 1
fi

# Test hook, used to assert that this resolver picks a real published release.
# Prints the URL and nothing else, and runs unprivileged, before any download
# and before any verification.
if [ "${BLOUD_INSTALL_URL_ONLY:-}" = "1" ]; then
	printf '%s\n' "$url"
	exit 0
fi

[ "$(id -u)" -eq 0 ] || { echo "bloud: run this through sudo" >&2; exit 1; }

# Both tools are required before the privileged install. A box without them
# cannot verify the download, and an unverified install is refused.
command -v sha256sum >/dev/null 2>&1 || {
	echo "bloud: sha256sum is required to check the downloaded .deb." >&2
	echo "       It ships with coreutils. Install it and run this again." >&2
	exit 1
}
command -v gh >/dev/null 2>&1 || {
	echo "bloud: gh (the GitHub CLI) is required to verify the release" >&2
	echo "       attestation before the install." >&2
	echo "       Install it from https://github.com/cli/cli, or with your" >&2
	echo "       package manager, then run this again." >&2
	exit 1
}

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

printf '==> Downloading %s\n' "$url"
curl -fsSL -o "$tmp/bloud.deb" "$url"

# The checksum comes from the SHA256SUMS asset in the same release, not from
# the JSON above. Pairing a digest with its asset out of that response means
# depending on field order, and the response is pretty-printed with "digest"
# before "browser_download_url", so adjacency guessing silently picks the wrong
# release. jq would solve it and jq is not installed on a stock Debian box, so
# the release carries a plain text file instead and sha256sum does the work.
#
# A missing checksum file, a missing entry, or a mismatch all refuse the
# install. A release without a checksum is a broken release, not a license to
# install unverified bytes.
#
# GitHub percent-encodes the "+" in the version in the URL; the asset name, and
# so the SHA256SUMS entry, uses the literal character.
asset="$(printf '%s' "${url##*/}" | sed 's/%2B/+/g')"
if ! sums="$(curl -fsSL "${url%/*}/SHA256SUMS")"; then
	printf 'bloud: the release carries no SHA256SUMS checksum file.\n' >&2
	printf '       Refusing to install an unverified .deb.\n' >&2
	exit 1
fi
want="$(printf '%s\n' "$sums" | awk -v n="$asset" '$2 == n { print $1; exit }')"
if [ -z "$want" ]; then
	printf 'bloud: SHA256SUMS has no entry for %s.\n' "$asset" >&2
	printf '       Refusing to install an unverified .deb.\n' >&2
	exit 1
fi
if ! printf '%s  %s\n' "$want" "$tmp/bloud.deb" |
	sha256sum -c - >/dev/null 2>&1; then
	printf 'bloud: the downloaded .deb does not match the published checksum.\n' >&2
	printf '       Expected %s\n' "$want" >&2
	printf '       Refusing to install it.\n' >&2
	exit 1
fi
printf '==> Checksum verified\n'

# The checksum proves the bytes are the published bytes; the attestation proves
# the release was built by this repository's publish workflow. Both must pass
# before apt-get runs. The trust root is GitHub's OIDC identity of the signer
# workflow, so there is no signing key to store or rotate; see
# docs/operations/releases.md.
if ! gh attestation verify "$tmp/bloud.deb" \
	--repo "$REPO" \
	--signer-workflow "$SIGNER_WORKFLOW"; then
	printf 'bloud: the downloaded .deb has no valid build provenance attestation.\n' >&2
	printf '       Expected an attestation by %s in %s.\n' "$SIGNER_WORKFLOW" "$REPO" >&2
	printf '       Refusing to install it.\n' >&2
	exit 1
fi

# The published asset is bloud_<version>_amd64.deb; publish is amd64 only.
version="${asset#bloud_}"
version="${version%_amd64.deb}"
printf '==> Verified %s (version %s): checksum and build provenance attestation by %s in %s.\n' \
	"$asset" "$version" "$SIGNER_WORKFLOW" "$REPO"

printf '==> Installing (apt pulls podman, uidmap, and the rest)\n'
apt-get install -y "$tmp/bloud.deb"

printf '==> Done. The first run converges Traefik and Authentik before the\n'
printf '    dashboard answers: give it a minute or two, then open http://%s\n' \
	"$(hostname -I 2>/dev/null | cut -d' ' -f1 || echo localhost)"
printf '    and set your host under Settings -> Hosts.\n'
