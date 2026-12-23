# SPDX-License-Identifier: AGPL-3.0-only
#
# Shared helpers for the operational scripts backup.sh, restore.sh, and
# update.sh. The caller sets PROG before sourcing, and the lifecycle helpers
# act on the unit, port, user, and stopped state that the caller owns.
# install.sh cannot use this file because it is piped to sh as a published
# release asset.

log() { printf '==> %s\n' "$*"; }
warn() { printf '%s: %s\n' "$PROG" "$*" >&2; }
die() {
	warn "$*"
	exit 1
}

resolve_bloud_user() {
	if id -u "$bloud_user" >/dev/null 2>&1; then
		bloud_uid="$(id -u "$bloud_user")"
	else
		bloud_uid=""
		warn "user '$bloud_user' not found; running container and service commands as the current user"
	fi
}

# run_as_bloud runs a command as the user that owns the Podman socket and the
# data directory. systemctl and podman both need XDG_RUNTIME_DIR to find that
# user's socket.
run_as_bloud() {
	if [ -n "$bloud_uid" ] && command -v runuser >/dev/null 2>&1; then
		runuser -u "$bloud_user" -- env XDG_RUNTIME_DIR="/run/user/$bloud_uid" "$@"
	else
		"$@"
	fi
}

# stop_agent stops the host-agent unit and fails when a hand-started host-agent
# process still runs. $1 and $2 are the two failure messages, so each caller
# keeps its own recovery advice.
stop_agent() {
	if command -v systemctl >/dev/null 2>&1; then
		if run_as_bloud systemctl --user is-active --quiet "$unit" 2>/dev/null; then
			log "stopping $unit"
			if run_as_bloud systemctl --user stop "$unit"; then
				stopped_agent=1
			else
				die "$1"
			fi
		else
			warn "$unit is not running"
		fi
	else
		warn "systemctl not found; cannot stop $unit"
	fi

	# Stopping the unit says nothing about a host-agent started by hand, which
	# would keep writing while the state is captured or replaced. Refuse to run
	# under a live writer.
	if command -v pgrep >/dev/null 2>&1; then
		if run_as_bloud pgrep -x host-agent >/dev/null 2>&1; then
			die "$2"
		fi
	else
		warn "pgrep not found; cannot confirm that no host-agent process is still running"
	fi
}

stop_containers() {
	if ! command -v podman >/dev/null 2>&1; then
		warn "podman not found; skipping container stop"
		return 0
	fi
	ids="$(run_as_bloud podman ps -q --filter 'label=io.bloud.managed=true' 2>/dev/null || true)"
	if [ -z "$ids" ]; then
		warn "no running Bloud containers found"
		return 0
	fi
	count="$(printf '%s\n' "$ids" | wc -l | tr -d ' ')"
	log "stopping $count Bloud container(s)"
	# shellcheck disable=SC2086
	run_as_bloud podman stop --time 30 $ids >/dev/null || warn "some containers did not stop cleanly"
	stopped_containers="$ids"
}

start_containers() {
	[ -n "$stopped_containers" ] || return 0
	log "starting the containers back up"
	# shellcheck disable=SC2086
	run_as_bloud podman start $stopped_containers >/dev/null 2>&1 ||
		warn "some containers did not start; check podman ps and the host-agent log"
	stopped_containers=""
}

start_agent() {
	[ "$stopped_agent" -eq 1 ] || return 0
	log "starting $unit"
	if run_as_bloud systemctl --user start "$unit"; then
		stopped_agent=0
	else
		warn "failed to start $unit"
	fi
}

wait_for_api() {
	wait_limit="$1"
	if ! command -v curl >/dev/null 2>&1; then
		warn "curl not found; not waiting for the host-agent API"
		return 0
	fi
	elapsed=0
	while [ "$elapsed" -lt "$wait_limit" ]; do
		if curl -fsS -o /dev/null --max-time 5 "http://127.0.0.1:$port/api/health" 2>/dev/null; then
			log "host-agent is healthy on http://127.0.0.1:$port"
			return 0
		fi
		sleep 5
		elapsed=$((elapsed + 5))
	done
	warn "host-agent did not answer on http://127.0.0.1:$port within ${wait_limit}s"
	warn "check: systemctl --user status $unit (as $bloud_user)"
}

# resume undoes the stop, whatever happened in between. It runs from an EXIT
# trap so a failed backup or restore does not leave the instance down, and it
# is idempotent because the trap fires on both the failure and the success path.
resume() {
	if [ "${do_stop:-1}" -eq 0 ] || [ "$resumed" -eq 1 ]; then
		return 0
	fi
	resumed=1
	start_containers
	if [ "$stopped_agent" -eq 1 ] && [ "$keep_stopped" -eq 0 ]; then
		start_agent
		if [ "$do_wait" -eq 1 ]; then
			wait_for_api "$wait_timeout"
		fi
	fi
}
