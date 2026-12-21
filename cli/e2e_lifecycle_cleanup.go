// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"path/filepath"
)

func (r *lifecycle) collectLogs() {
	if r.cfg.remoteHome == "" {
		return
	}
	if err := os.MkdirAll(r.artifactDir(), 0755); err != nil {
		errorf("failed to create artifact dir: %v", err)
		return
	}
	logs := map[string]string{
		"journal.log": `journalctl --user -u bloud-e2e-host-agent.service --no-pager -n 500 || true`,
		"podman.log":  `podman ps -a; podman inspect apps-jellyfin 2>&1 || true`,
		"routes.log":  `test -f "$1/apps-routes.yml" && cat "$1/apps-routes.yml"; true`,
	}
	for name, script := range logs {
		args := []string{}
		if name == "routes.log" {
			args = append(args, r.cfg.traefikDir)
		}
		output, err := r.remoteOutput(script, args...)
		if err != nil {
			output += "\n" + err.Error()
		}
		if err := os.WriteFile(filepath.Join(r.artifactDir(), name), []byte(output), 0644); err != nil {
			errorf("failed to write %s artifact: %v", name, err)
		}
	}
}

func (r *lifecycle) cleanupRemoteDeployment() {
	script := `tok="$(cat ${3}/data/host-agent-api-token)"
curl -fsS -X POST -H "Authorization: Bearer $tok" -H 'Content-Type: application/json' -d '{"clearData":true}' http://localhost:3000/api/apps/jellyfin/uninstall >/dev/null 2>&1 || true
podman rm -f apps-jellyfin >/dev/null 2>&1 || true
systemctl --user disable --now "$1" >/dev/null 2>&1 || true
rm -f "$2/.config/systemd/user/$1"
if test -f "$3/.bloud-e2e-runtime"; then
  podman unshare rm -rf "$3" 2>/dev/null || rm -rf "$3"
fi
systemctl --user daemon-reload >/dev/null 2>&1 || true`
	if err := r.remoteRun(script, lifecycleHostAgentUnit, r.cfg.remoteHome, r.cfg.remoteDir); err != nil {
		errorf("failed to clean up remote deployment: %v", err)
	}
}

var remoteUninstallScript = `tok="$(cat ${1}/data/host-agent-api-token)"
http_code="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $tok" -H 'Content-Type: application/json' -d '{"clearData":true}' http://localhost:3000/api/apps/jellyfin/uninstall)"
printf 'uninstall response: %s\n' "$http_code"
test "$http_code" -ge 200 && test "$http_code" -lt 300
deadline=$((SECONDS + 300))
until ! curl -sS -H "Authorization: Bearer $tok" http://localhost:3000/api/apps/installed | grep -q '"catalog_id":"jellyfin"'; do
  if ((SECONDS >= deadline)); then echo "timed out waiting for jellyfin removal"; exit 1; fi
  sleep 2
done
! podman container exists apps-jellyfin
# The app's private tree is $BLOUD_DATA_DIR/apps/<app> (dirs.AppDataDir);
# delete-data must have removed it.
test ! -e "$1/data/apps/jellyfin"
# The route file is rewritten by the same pass that drops the row, but the
# poll below can see the row go a beat before the rewrite lands, so the route
# check waits on a deadline instead of reading once.
deadline=$((SECONDS + 60))
until ! grep -q 'jellyfin' "$2/apps-routes.yml" 2>/dev/null; do
  if ((SECONDS >= deadline)); then echo "timed out waiting for the jellyfin route to disappear"; exit 1; fi
  sleep 2
done`

// remoteKeepDataUninstallScript uninstalls Jellyfin with clearData=false and
// asserts the keep-data half of the cleanup contract: the app leaves the
// installed set, its container and its route go away, and its data directory
// survives. The journey then reinstalls and runs remoteUninstallScript with
// clearData=true, which must delete the directory this uninstall kept.
var remoteKeepDataUninstallScript = `tok="$(cat ${1}/data/host-agent-api-token)"
http_code="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $tok" -H 'Content-Type: application/json' -d '{"clearData":false}' http://localhost:3000/api/apps/jellyfin/uninstall)"
printf 'keep-data uninstall response: %s\n' "$http_code"
test "$http_code" -ge 200 && test "$http_code" -lt 300
deadline=$((SECONDS + 300))
until ! curl -sS -H "Authorization: Bearer $tok" http://localhost:3000/api/apps/installed | grep -q '"catalog_id":"jellyfin"'; do
  if ((SECONDS >= deadline)); then echo "timed out waiting for jellyfin removal"; exit 1; fi
  sleep 2
done
! podman container exists apps-jellyfin
# keep-data must preserve the data directory the install created.
test -d "$1/data/apps/jellyfin"
# Same deadline as the delete-data leg: the route rewrite can land a beat
# after the row disappears.
deadline=$((SECONDS + 60))
until ! grep -q 'jellyfin' "$2/apps-routes.yml" 2>/dev/null; do
  if ((SECONDS >= deadline)); then echo "timed out waiting for the jellyfin route to disappear"; exit 1; fi
  sleep 2
done`
