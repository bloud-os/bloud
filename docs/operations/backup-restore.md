# Backup, restore, and update

Bloud keeps all of its state in one directory, `BLOUD_DATA_DIR`
(`/var/lib/bloud` for the packaged install):

```
/var/lib/bloud
├── bloud.db                 Bloud's own state (SQLite)
├── secrets.json
├── host-agent-api-token
├── traefik/                 generated proxy config
├── apps/                    every app's private tree
│   └── <app>/               config, data, postgres, ... per metadata.yaml
├── media/                   shared: movies, shows, music
├── downloads/               shared: the media stack's drop area
└── shared-trees/            shared: two named apps mount one directory
    └── hermes/inbox/        hermes-webui's uploads, opened by the agent
```

Three scripts at the repository root operate on that directory. They are
`/bin/sh`, expect to run through `sudo`, and read the same environment
variables as the host-agent (`BLOUD_DATA_DIR`, `BLOUD_BACKUP_DIR`,
`BLOUD_PORT`, ...).

## `backup.sh`

```bash
sudo ./backup.sh
sudo ./backup.sh --include-shared --keep 7
sudo ./backup.sh --output-dir /mnt/usb/bloud
```

The script stops the host-agent and every container labeled
`io.bloud.managed=true`, writes `<output-dir>/bloud-<UTC timestamp>.tar.gz`
(mode `0600`, it holds credentials) with `tar` reading the frozen tree, then
starts the containers and the host-agent back. The restart runs from an `EXIT`
trap, so a failed or interrupted archive still leaves the instance running.

The capture writes nothing under the data directory. With every writer
stopped, the script only reads; the tree is untouched whether the archive
succeeds or fails. Stopping the systemd unit does not by itself prove there is
no writer: a `host-agent` started by hand is not managed by the unit, so the
script also checks for a `host-agent` process and aborts rather than capture
the tree under a live writer. A clean host-agent shutdown closes the SQLite connection
and checkpoints the write-ahead log, so the archive normally holds just
`bloud.db`. If the process was killed instead, `bloud.db-wal` and
`bloud.db-shm` are captured alongside it, which is still a recoverable
snapshot; `restore.sh` clears stale sidecars before putting the database
back.

By default the archive is the whole data directory **except** `media/`,
`downloads/`, and the rootless Podman image store under
`.local/share/containers/`. The two media trees are a library, not app state,
and the image store is reproducible from the image tags in the catalog. Pass
`--include-shared` to archive the library too. `--keep N` deletes all but the
newest `N` archives. The default keeps 7: a scheduled backup holds at most
seven restore points, and the archive count stays bounded. `--keep 0` keeps
every archive.

**One thing inside that excluded tree is not reproducible.** When an image declares
a `VOLUME` path that the app's `metadata.yaml` does not mount, Podman creates an
anonymous volume for it, and that volume lives under the excluded path. Nothing
reproduces its bytes: the image tag rebuilds the container, not the volume. Six
such volumes exist on a measured instance: the `dump.rdb` of four redis
containers, Immich's `/data`, and Radicale's `/var/lib/radicale`. A restore
returns an empty store at those paths, and a container recreate does the same
without a restore at all.
See ledger item 56.

`shared-trees/` is **not** what `--include-shared` refers to, and it is always
archived. Those directories hold app state that two apps share by path (the
Hermes agent's attachment inbox, workspace, and media cache today), so losing
one would restore an app whose uploaded files had vanished. The flag's name
predates it and refers to the media library only. The root is named
`shared-trees/`, not `shared/`, for that reason: a directory called `shared/`
that `--include-shared` does not mean would read as a bug in the flag. The root
exists because the Hermes agent can open an upload only when the directory
hermes-webui writes it to is one the agent also sees.

Note the retention: uninstalling an app does not remove a shared tree. Neither
app's uninstall can reach it, so an archive keeps growing until a restore point
predates uploads nobody can point at an app for.

`--no-stop` skips the stop and takes a crash-consistent archive instead;
`--keep-stopped` restarts the containers but leaves the host-agent down.

## `restore.sh`

```bash
sudo ./restore.sh /var/backups/bloud/bloud-20261006T230552Z.tar.gz
sudo ./restore.sh --latest
sudo ./restore.sh --latest --dry-run
```

The script extracts the archive to a staging directory next to the data
directory first. Only after the extraction has succeeded and the confirmation
has been answered does it stop the host-agent and the containers, replace the
paths the archive carries, and start them back. A truncated or foreign archive
therefore fails without stopping the running instance or changing anything.

Restore is destructive for the paths in the archive. `apps/`, `traefik/`,
`shared-trees/`, `bloud.db`, `secrets.json`, and `host-agent-api-token` are
replaced wholesale.
`.local/`, `.cache/`, and `lost+found/` are never touched, and `media/` and
`downloads/` are left alone unless the archive was made with
`--include-shared`. A stale `bloud.db-wal`, `bloud.db-shm`, or
`bloud.db-journal` is removed before the database is put back, because a
database restored under a stale write-ahead log is a corrupt database.

`--dry-run` lists the top-level paths the archive would replace or add, using
only `tar -tzf`, and exits without touching anything.

## `update.sh`

```bash
sudo ./update.sh
sudo ./update.sh --keep 7
sudo ./update.sh --no-backup
```

Update is backup plus upgrade: it runs `backup.sh`, then `install.sh` next to
it, which resolves the newest published `.deb` and installs it with `apt`. If
the upgrade fails, Bloud is already back up and running the previous version.
`--include-shared`, `--keep N`, and `--backup-dir DIR` are forwarded to
`backup.sh`; `--no-backup` skips the backup and is not recommended. Without
`--keep`, the backup runs with `backup.sh`'s own default: it keeps the 7 newest
archives.

`install.sh` alone does not take a backup. To roll back, install the older
version, then restore the pre-upgrade archive from the backup directory. The
default path is `/var/backups/bloud/bloud-<UTC timestamp>.tar.gz`, for example
`/var/backups/bloud/bloud-20261006T230552Z.tar.gz`. Pass the exact archive path;
`--dry-run` prints the archive and the paths it would replace or add:

```bash
sudo ./restore.sh /var/backups/bloud/bloud-20261006T230552Z.tar.gz --dry-run
sudo ./restore.sh /var/backups/bloud/bloud-20261006T230552Z.tar.gz
```

`--latest` selects the newest `bloud-*.tar.gz` in the backup directory by
modification time, so it can pick an archive newer than the pre-upgrade one.

A pinned version alone does not work after a newer host-agent migrates the
database schema. The older host-agent exits on the newer schema, and systemd
retries the service until the unit fails. `restore.sh` finds the unit not
active, so it starts the containers again and leaves the host-agent down. Start
the service after the restore if the host-agent did not come back. The first
command clears the start-limit counter from the retry loop:

```bash
sudo runuser -u bloud -- env XDG_RUNTIME_DIR=/run/user/$(id -u bloud) systemctl --user reset-failed bloud-host-agent.service
sudo runuser -u bloud -- env XDG_RUNTIME_DIR=/run/user/$(id -u bloud) systemctl --user start bloud-host-agent.service
```

## Why the containers are restarted by name

The scripts start back exactly the containers they stopped. The orchestrator's
periodic pass re-drives a user app whose container is gone, but it deliberately
skips system apps (`traefik`, `authentik`), whose containers are expected to be
kept alive by Podman's own restart policy. An explicit `podman stop` is the one
case where that policy does not apply, so leaving the restart to the
orchestrator would leave the proxy and the identity provider down.
