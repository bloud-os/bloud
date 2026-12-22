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
#
# To install one published version, for a rollback, pin the version:
#
#   curl -fsSL https://github.com/bloud-os/bloud/releases/latest/download/install.sh | sudo sh -s -- --version v0.6.0

set -eu

REPO="bloud-os/bloud"
# The trust anchor for the provenance check: the workflow that built and
# attested the release. See docs/operations/releases.md.
SIGNER_WORKFLOW="bloud-os/bloud/.github/workflows/release-publish.yml"

usage() {
	printf '%s\n' 'Usage: install.sh [--version vMAJOR.MINOR.PATCH]'
	printf '\n'
	printf '%s\n' 'With no option, the installer resolves the newest published release.'
	printf '%s\n' '--version <tag>  install that published release instead. The tag may'
	printf '%s\n' 'carry a leading v. Use it to roll back to an older version.'
}

# Parse the arguments. Every argument failure prints the usage and exits 1.
have_version="no"
want_version=""
while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		if [ $# -lt 2 ]; then
			printf 'bloud: --version needs a version, for example v0.6.0.\n' >&2
			usage >&2
			exit 1
		fi
		have_version="yes"
		want_version="$2"
		shift 2
		;;
	*)
		printf 'bloud: unknown option or extra argument: %s\n' "$1" >&2
		usage >&2
		exit 1
		;;
	esac
done

# A pinned version is vMAJOR.MINOR.PATCH, with or without the leading v, and
# it normalizes to the leading-v tag form. Any other shape is a usage error.
version=""
tag=""
if [ "$have_version" = yes ]; then
	version="${want_version#v}"
	if ! printf '%s\n' "$version" |
		awk -F'.' '
			NF != 3 { bad = 1 }
			{ for (i = 1; i <= NF; i++) if ($i !~ /^[0-9]+$/) bad = 1 }
			END { if (bad) exit 1; exit 0 }'; then
		printf 'bloud: %s is not a version. Expected vMAJOR.MINOR.PATCH.\n' "$want_version" >&2
		usage >&2
		exit 1
	fi
	tag="v$version"
fi

# The .deb must match the host Debian architecture. dpkg names it directly;
# without dpkg, map the kernel machine name. An unmapped value is an error
# before any download.
host_arch=""
if command -v dpkg >/dev/null 2>&1; then
	host_arch="$(dpkg --print-architecture 2>/dev/null || true)"
fi
if [ -z "$host_arch" ]; then
	machine="$(uname -m 2>/dev/null || true)"
	case "$machine" in
	x86_64) host_arch=amd64 ;;
	aarch64 | arm64) host_arch=arm64 ;;
	esac
	if [ -z "$host_arch" ]; then
		printf 'bloud: cannot map the host architecture (%s) to a Debian architecture.\n' "${machine:-unknown}" >&2
		printf '       Expected x86_64, aarch64, or arm64, or a host that has dpkg.\n' >&2
		exit 1
	fi
fi

# The repository publishes immutable releases: GitHub's release immutability
# setting is on, so once a release is published its assets can never be added,
# replaced, or deleted, and its tag can never be moved. A release is cut by a
# vMAJOR.MINOR.PATCH tag. A pinned install fetches that tag; a plain install
# resolves the newest of those tags from the releases list, at install time.
# See docs/operations/releases.md.
#
# Resolution is unauthenticated on purpose. Asking a first-time user for a
# GitHub token is a barrier to entry this install path should not have, and one
# call per install sits well inside the anonymous ceiling of 60 requests per
# hour per IP.
if [ "$have_version" = yes ]; then
	api="https://api.github.com/repos/$REPO/releases/tags/$tag"
	if ! json="$(curl -fsSL -H 'Accept: application/vnd.github+json' "$api")"; then
		printf 'bloud: no published release for version %s.\n' "$tag" >&2
		printf '       Browse https://github.com/%s/releases by hand.\n' "$REPO" >&2
		exit 1
	fi
else
	api="https://api.github.com/repos/$REPO/releases?per_page=30"
	if ! json="$(curl -fsSL -H 'Accept: application/vnd.github+json' "$api")"; then
		printf 'bloud: could not read the release list from %s.\n' "$REPO" >&2
		printf '       A 403 here means the anonymous limit was hit: 60 requests\n' >&2
		printf '       per hour per IP. Wait a while and retry.\n' >&2
		exit 1
	fi
	# The list is newest first: the first release is the current one.
	tag="$(printf '%s' "$json" |
		tr ',' '\n' |
		sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' |
		head -n 1)"
	version="${tag#v}"
fi

# One line per .deb asset of the response: "<tag> <download URL>". The list
# response and the single-release response carry the same fields, so one parse
# serves both. Only .deb URLs are collected: a release also carries install.sh
# and SHA256SUMS.
entries="$(printf '%s' "$json" |
	tr ',' '\n' |
	awk '
	/"tag_name"[[:space:]]*:[[:space:]]*"/ {
		tag = $0
		sub(/^.*"tag_name"[[:space:]]*:[[:space:]]*"/, "", tag)
		sub(/".*$/, "", tag)
		next
	}
	/"browser_download_url"[[:space:]]*:[[:space:]]*"/ {
		url = $0
		sub(/^.*"browser_download_url"[[:space:]]*:[[:space:]]*"/, "", url)
		sub(/".*$/, "", url)
		if (url ~ /\.deb$/) print tag, url
	}')"

# The .deb assets of the release this install resolves to: the pinned tag, or
# the newest release in the list.
release_debs="$(printf '%s\n' "$entries" | awk -v t="$tag" '$1 == t { print $2 }')"

if [ -z "$release_debs" ]; then
	if [ "$have_version" = yes ]; then
		printf 'bloud: release %s carries no .deb asset.\n' "$tag" >&2
	else
		printf 'bloud: no published .deb found in %s\n' "$REPO" >&2
	fi
	printf '       Browse https://github.com/%s/releases by hand.\n' "$REPO" >&2
	exit 1
fi

# Select the asset whose file name carries the release version and ends with
# the host architecture suffix, for example bloud_0.6.0_amd64.deb. The asset
# name carries a literal "+" where the URL percent-encodes it.
selected=""
while read -r url; do
	name="${url##*/}"
	name="$(printf '%s' "$name" | sed 's/%2B/+/g')"
	case "$name" in
	*"_$version"_*) ;;
	*) continue ;;
	esac
	case "$name" in
	*"_$host_arch.deb")
		selected="$name $url"
		break
		;;
	esac
done <<EOF
$release_debs
EOF

# A release without the host architecture asset is a hard stop, not a silent
# pick of another architecture. The error names the architecture, the version,
# and every .deb the release carries.
if [ -z "$selected" ]; then
	printf 'bloud: release %s has no .deb for architecture %s.\n' "$tag" "$host_arch" >&2
	printf '       Available assets:\n' >&2
	printf '%s\n' "$release_debs" | sed 's|.*/||; s/%2B/+/g; s/^/         /' >&2
	printf '       Refusing to install. See https://github.com/%s/releases.\n' "$REPO" >&2
	exit 1
fi

selected_name="${selected%% *}"
selected_url="${selected#* }"

# Test hook, used to assert that this resolver picks a real published release.
# Prints the URL and nothing else, and runs unprivileged, before any download
# and before any verification.
if [ "${BLOUD_INSTALL_URL_ONLY:-}" = "1" ]; then
	printf '%s\n' "$selected_url"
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

printf '==> Downloading %s\n' "$selected_url"
curl -fsSL -o "$tmp/bloud.deb" "$selected_url"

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
asset="$selected_name"
if ! sums="$(curl -fsSL "${selected_url%/*}/SHA256SUMS")"; then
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

printf '==> Verified %s (version %s): checksum and build provenance attestation by %s in %s.\n' \
	"$asset" "$version" "$SIGNER_WORKFLOW" "$REPO"

printf '==> Installing (apt pulls podman, uidmap, and the rest)\n'
apt-get install -y "$tmp/bloud.deb"

printf '==> Done. The first run converges Traefik and Authentik before the\n'
printf '    dashboard answers: give it a minute or two, then open http://%s\n' \
	"$(hostname -I 2>/dev/null | cut -d' ' -f1 || echo localhost)"
printf '    and set your host under Settings -> Hosts.\n'
