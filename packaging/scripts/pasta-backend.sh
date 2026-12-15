#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# pasta-backend: keep bloud's rootless containers off a buggy pasta.
#
# Debian 13 ships pasta 0.0~git20250503.587980c, which leaks a
# CLOSE-WAIT socket per out-of-order FIN (bugs.passt.top#226). bloud.deb
# carries a fixed build at /usr/lib/bloud/pasta. This script replaces the
# distro binary only when the installed version is below the fixed
# minimum, and it undoes the replacement when bloud is removed. podman
# finds pasta through PATH, so the replacement has to land at
# /usr/bin/pasta. The generic pasta re-execs <self>.avx2 when the CPU
# supports it, so /usr/bin/pasta.avx2 is diverted aside and left empty,
# and pasta's own fallback runs the generic build.
#
# Subcommands:
#   ensure   replace a below-minimum distro pasta with the bundled build
#   restore  undo the replacement when bloud created it
#   status   print what is in place, for diagnostics
set -eu

PASTA_MINIMUM=0.0~git20261204.a39d958-1
BUNDLED=/usr/lib/bloud/pasta
STATE=/var/lib/bloud/.pasta-divert

distro_version() {
	dpkg-query -W -f='${Version}' passt 2>/dev/null || true
}

ensure() {
	[ -x "$BUNDLED" ] || return 0
	[ -e "$STATE" ] && return 0
	version=$(distro_version)
	# No distro passt: the runtime is on slirp4netns or broken in a way
	# podman reports loudly. Nothing here to replace.
	[ -n "$version" ] || return 0
	if dpkg --compare-versions "$version" ge "$PASTA_MINIMUM"; then
		return 0
	fi
	[ -e /usr/bin/pasta ] || return 0
	dpkg-divert --add --rename --divert /usr/bin/pasta.distro /usr/bin/pasta
	if [ -e /usr/bin/pasta.avx2 ]; then
		dpkg-divert --add --rename --divert /usr/bin/pasta.avx2.distro /usr/bin/pasta.avx2
	fi
	install -m 0755 "$BUNDLED" /usr/bin/pasta
	printf 'distro %s replaced by the bundled build on %s\n' \
		"$version" "$(date -u +%FT%TZ)" >"$STATE"
	echo "pasta: the distro backend ($version) is below the fixed minimum;"
	echo "pasta: replaced it with the bundled build. Running containers keep"
	echo "pasta: the old backend until the stack restarts."
}

restore() {
	[ -e "$STATE" ] || return 0
	for path in /usr/bin/pasta /usr/bin/pasta.avx2; do
		[ -e "$path.distro" ] || continue
		rm -f "$path"
		dpkg-divert --remove --rename "$path"
	done
	rm -f "$STATE"
	echo "pasta: restored the distro backend."
}

status() {
	echo "minimum: $PASTA_MINIMUM"
	if [ -x "$BUNDLED" ]; then
		echo "bundled: $BUNDLED ($("$BUNDLED" --version 2>/dev/null | head -1))"
	else
		echo "bundled: $BUNDLED absent"
	fi
	echo "distro: $(distro_version)"
	if [ -e "$STATE" ]; then
		echo "state: $STATE: $(cat "$STATE")"
	else
		echo "state: none"
	fi
	dpkg-divert --list 2>/dev/null | grep pasta || true
}

case "${1:-}" in
ensure) ensure ;;
restore) restore ;;
status) status ;;
*)
	echo "usage: pasta-backend.sh {ensure|restore|status}" >&2
	exit 2
	;;
esac