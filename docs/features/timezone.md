# Time zone

One setting sets the clock for the whole instance. The operator picks an IANA
zone under Settings → Time zone, and Bloud writes it into every container it
manages.

## What it does

Bloud adds `TZ=<zone>` to the environment of every managed container of a **user
app**. System apps are excluded: Traefik and Authentik keep the default their
images ship with.

That exclusion is deliberate, and it is about the cost of the change. A
container's environment is fixed when the runtime creates it, so a new zone
reaches a container only by recreating it. Recreating the proxy and all five
Authentik containers would take routing and every login down for the length of
that recreate, to change the timestamps in their own logs. Nothing a system app
shows the operator depends on the zone, while the apps the operator reads do.

A system app that ever needs the clock needs a metadata field of its own, not an
exception in the reconciler.

The platform value wins over anything an app declares. An app's `metadata.yaml`
should not set `TZ`. The catalog no longer carries one, because two sources for
one clock produce a value nobody can predict.

When no zone is set, Bloud writes nothing. Each image then keeps its own default,
which is UTC for most images. An unset zone is the state a fresh instance starts
in, and it is a value in its own right: it is not a hidden UTC.

## Why the platform owns it

An app reads the clock for its own schedules. Sonarr runs a search at 03:00, and
03:00 means a different moment in every zone. Before this setting, each image
decided for itself, so an operator who wanted the apps on local time had to edit
each app's environment by hand and lose the change on the next reinstall.

## Changing the zone recreates the containers

A container's environment is fixed when the runtime creates it. A new zone
therefore cannot reach a running container. When the saved zone changes, the
orchestrator resets every running user-app node, and the next pass recreates the
containers with the new `TZ`. System apps are left alone, which is what keeps a
save from restarting login and routing.

The apps restart. Their data is untouched. Saving the zone that is already in
force does nothing: the orchestrator refuses a change that would change nothing,
so a form that submits twice cannot restart the stack twice.

The dashboard states the restart before the operator agrees to it, and the Save
button stays disabled until the operator checks the acknowledgement.

One upgrade note: the first pass after system apps were excluded recreates them
once, because their spec loses the `TZ` entry the running container was created
with. After that they are stable, and a save never touches them again.

## The API

| Method and path | Behavior |
|---|---|
| `GET /api/settings/timezone` | Returns `{ "zone": "Europe/Berlin" }`, or `{ "zone": "" }` when no zone is set. |
| `PUT /api/settings/timezone` | Accepts `{ "zone": "<IANA name>" }`, or `{ "zone": "" }` to clear it. Returns 200 with the trimmed zone that was stored. |

The save writes the row and asks for a convergence pass. The 200 means the value is
stored, not that the containers carry it yet: a container's environment is fixed at
create time, so the change lands when the pass recreates the containers whose spec
revision moved. Read `GET /api/settings/timezone` to see the stored value.

## What the setting accepts

The name must resolve as a location in the IANA time zone database. The
host-agent carries its own copy of that database, so validation does not depend
on what the host has under `/usr/share/zoneinfo`.

The setting rejects:

- a name that does not resolve, for example `Mars/Olympus`
- `Local`, which means the container's own clock rather than a chosen zone
- a name longer than 64 characters, or one that contains a path separator or a
  `..` segment

An empty string is not a rejection. It clears the setting, and the containers
lose `TZ` on the next pass.

## Where it lives

| Path | Role |
|---|---|
| `services/host-agent/internal/timezone/` | The parse rule, and the resolver that reads the row. |
| `services/host-agent/internal/api/settings_timezone.go` | The two handlers: validate, write the row, ask for a pass. |
| `services/host-agent/internal/api/settings_write.go` | The one call that submits `ReconcileIntent`. |
| `resetSpecChangedNode` in `internal/engine/orchestrator/catalog_update.go` | Resets a node whose rendered spec no longer matches the running container. |
| `applyTimezone` in `internal/engine/orchestrator/execution.go` | Writes `TZ` into each user-app container spec, and skips system apps. |
| `TimezoneSettingsSection.svelte` | The form. |

The stored key is `settings['timezone']`. A `timezone.Resolver` reads that row on
every call, so building a container spec reads the same value the save wrote. There
is no second copy to keep in step, and a save cannot be missed by a reader that
already looked.
