#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# backup-keep-check.sh: proves backup.sh prunes old archives by default and
# that --keep overrides the count, with --keep 0 still keeping all.
#
# backup.sh must run as root, so the check runs the real script through sudo
# against a temporary fake data directory and temporary fake archives. It
# asserts the archive count left in the output directory after each run and
# that every run names the retained count. Without sudo the check skips with
# a warning: it proves behaviour where it can run, and never fails a machine
# that cannot.

set -eu

PROG=backup-keep-check.sh
script_dir="$(cd "$(dirname "$0")" && pwd -P)"
backup_sh="$script_dir/../backup.sh"

log() { printf '==> %s\n' "$*"; }

if ! sudo -n true 2>/dev/null; then
	printf '%s: skipping: sudo is not available and backup.sh must run as root\n' "$PROG" >&2
	exit 0
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
data_dir="$tmp/data"
out_dir="$tmp/out"
mkdir -p "$data_dir/apps" "$out_dir"
: >"$data_dir/bloud.db"

# Ten fake archives, bloud-01 oldest and bloud-10 newest, so mtime order is
# deterministic and the prune keeps the tail of the list.
i=10
while [ "$i" -ge 1 ]; do
	printf 'fake' >"$out_dir/bloud-$(printf '%02d' "$i").tar.gz"
	touch -d "2026-01-$(printf '%02d' "$i") 00:00:00" "$out_dir/bloud-$(printf '%02d' "$i").tar.gz"
	i=$((i - 1))
done

count_archives() {
	ls -1 "$out_dir"/bloud-*.tar.gz 2>/dev/null | wc -l | tr -d ' '
}

# run_backup runs the real script with --no-stop so no service or container is
# touched, and keeps the run log for the assertions.
run_backup() {
	sudo "$backup_sh" --no-stop --data-dir "$data_dir" --output-dir "$out_dir" "$@" \
		>"$tmp/run.log" 2>&1
}

expect_count() {
	expected="$1"
	actual="$(count_archives)"
	if [ "$actual" -ne "$expected" ]; then
		printf '%s: FAIL: expected %s archive(s), found %s\n' "$PROG" "$expected" "$actual" >&2
		cat "$tmp/run.log" >&2
		exit 1
	fi
	if ! grep -q "retained $expected archive" "$tmp/run.log"; then
		printf '%s: FAIL: the run output does not name the retained count %s\n' "$PROG" "$expected" >&2
		cat "$tmp/run.log" >&2
		exit 1
	fi
	log "ok: $expected archive(s) retained, run output names the count"
}

log "default run: 10 fake archives plus 1 new, the default keeps 7"
run_backup
expect_count 7

log "--keep 3 overrides the default: 7 retained plus 1 new, 3 stay"
run_backup --keep 3
expect_count 3

log "--keep 0 keeps all: 3 retained plus 1 new, 4 stay"
run_backup --keep 0
expect_count 4

log "backup-keep check passed"