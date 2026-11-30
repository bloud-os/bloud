# Lidarr Integration

## Status: implemented

Lidarr is a music collection manager for Usenet and BitTorrent users: it
monitors indexers for wanted albums, hands releases to a download client, and
renames and organises the results into a library. Bloud installs it as one
container behind Traefik forward-auth, with the instance put into Servarr's own
"External" authentication mode so it never presents a login form of its own.

Lidarr is the third member of the Servarr family in the catalog, after Radarr and
Sonarr. It runs the same program against a different library, so its
configurator carries only what differs: the port, the API root, the library
mount, and the download-client category field. The lifecycle lives in
`pkg/servarr`.

- Image: `lscr.io/linuxserver/lidarr:3.1.0.4875-ls45` (pinned, verified on Docker
  Hub; `latest` and `3.1.0` point at the same digest)
- SSO strategy: `forward-auth` (Authentik)
- Route: `http://lidarr.<host>:<traefik port>` → `http://localhost:8686`
- Node / container: `apps-lidarr`, network `apps-net`

## What Bloud wires

| Layer | Value |
|-------|-------|
| Container | `apps-lidarr` (LinuxServer.io image, `PUID=1000`, `PGID=1000`) |
| Port | host `8686` → container `8686` (`port: 8686` in `metadata.yaml`) |
| Volumes | `{{appDataDir}}/config` → `/config`, `{{dataDir}}/media/music` → `/music`, `{{dataDir}}/downloads` → `/downloads` |
| Healthcheck | `curl -sf http://localhost:8686/ping` (5 s interval, 10 s timeout, 24 retries) |
| PreStart dirs | `<appDataDir>/config`, `<dataDir>/media/music`, `<dataDir>/downloads`, each chmodded `0777` |
| PreStart file | `<appDataDir>/config/config.xml` (mounted at `/config/config.xml`) |

The directory chmod is the same requirement Radarr and Sonarr have, and the reason
is the same: the container writes these as LSIO's `abc` (uid 1000), which is a
host subuid under rootless podman, and the host agent is neither owner nor group
member of it. Without the media chmod, `/music` is rejected as a root folder
because it is not writable by `abc`. Without the config chmod, Bloud's own later
write of `config.xml` fails, because `pkg/managedfile` writes through a temp
file created inside that directory. The container's own init chowns only
`/config` and its own temp directory, so nothing else normalizes them.

`/ping` is the only route the app leaves anonymous. It answers `200
{"status":"OK"}` once the web host is up and `503` while it boots, which is what
the healthcheck waits out. `src/Lidarr.Http/Ping/PingController.cs` is that
route, and `src/Lidarr.Http/Frontend/InitializeJsonController.cs` is the
`initialize.json` the dashboard shell waits for.

## The values that differ from Radarr and Sonarr

`apps/lidarr/configurator.go` is the only place these are written down. Each one
comes from Lidarr's own source, not from a guess.

| Value | Lidarr | Radarr / Sonarr | Where it comes from |
|---|---|---|---|
| Default port | `8686` | 7878 / 8989 | `QBittorrentSettings` default `BaseUrl = "http://localhost:8686"` in Prowlarr, and the app's own default |
| API root | `api/v1` | `api/v3` | `src/Lidarr.Api.V1/` and `Lidarr.Http/VersionedApiControllerAttribute.cs` |
| Host config | `/api/v1/config/host` | `/api/v{1,3}/config/host` | `src/Lidarr.Api.V1/Config/HostConfigController.cs` |
| Root folders | `/api/v1/rootfolder` | `/api/v{1,3}/rootfolder` | `src/Lidarr.Api.V1/RootFolders/RootFolderController.cs` |
| Download clients | `/api/v1/downloadclient` | `/api/v{1,3}/downloadclient` | `src/Lidarr.Api.V1/DownloadClient/DownloadClientController.cs` |
| `External` auth value | `3` | `3` | `src/NzbDrone.Core/Authentication/AuthenticationType.cs`: `External = 3` |
| qBittorrent category field | `musicCategory` | `movieCategory` / `tvCategory` | `src/NzbDrone.Core/Download/Clients/QBittorrent/QBittorrentSettings.cs`: `MusicCategory` |
| Calendar feed path | `/feed/v1/calendar/Lidarr.ics` | `/feed/v3/calendar/<App>.ics` | `src/Lidarr.Api.V1/Calendar/CalendarFeedController.cs` (`[V1FeedController("calendar")]`, `[HttpGet("Lidarr.ics")]`) with `feed/v{version}/{resource}` from `Lidarr.Http/VersionedFeedControllerAttribute.cs` |

Two of those deserve a note.

**The category value is Bloud's choice, not the app's default.** Lidarr's own
`MusicCategory` default is `lidarr`. Bloud writes `music-lidarr`, because the
family convention is `<kind>-<app>` (`movie-radarr`, `tv-sonarr`) and the
category is a label in qBittorrent's own category list, where `music-lidarr`
says what it belongs to. Bloud creates the category itself and writes the value
into the download client, so nothing depends on the app default.

**Lidarr's `QBittorrentSettings` has an `ApiKey` field.** So do current Sonarr
and Radarr. Bloud sends empty `username` and `password` and sends no `apiKey`,
which is the shape the app's own validator accepts: its rule that username and
password must be empty applies only when an API key is present.

## config.xml keys Bloud writes

All three Servarr instances share `pkg/servarr`, which owns these keys:

| Key | Value | Why |
|-----|-------|-----|
| `AuthenticationMethod` | `External` | Installs the app's `NoAuthenticationHandler`. |
| `AuthenticationRequired` | `Enabled` | Required alongside `External`: the app validates `AllowedHosts` as non-empty only when `AuthenticationRequired != Enabled`, and Bloud deliberately leaves `AllowedHosts` empty so ASP.NET host filtering stays off. The instance must not bake in a public hostname. |
| `ApiKey` | 32 lowercase hex chars | Generated with `crypto/rand` **only when the element is absent**; an instance's own key is never replaced. |

Everything else in the file is preserved. The file is rewritten only when one of
the keys above holds a different value, and the change test compares **values,
not bytes**: Lidarr re-serialises `config.xml` with its own serializer whenever
settings are saved, and a byte comparison would report a change on every
reconciliation and restart the container in a loop.

Two upstream behaviors drive that rule:

- A key that appears **twice** is treated as absent by the app, which then
  appends its own default, so Bloud only ever writes single, well-formed keys
  through `pkg/xmlutil`.
- A `config.xml` that does not parse makes the app refuse to boot.

## The ApiKey this instance publishes

`apps/lidarr/metadata.yaml` declares `provides: {pvr: {secrets: [apiKey]}}`. A
provider's offer is keyed by the contract it satisfies, and what that contract
requires is defined once in `services/host-agent/internal/catalog/contracts.go`.
A declaration that does not match it fails the catalog load, so a wrong or missing
secret name surfaces at startup rather than as a binding that is quietly
half-empty.

`PreStart` publishes the instance's own key with
`secrets.SetAppSecret(appName, servarr.SecretAPIKey, key)`. Prowlarr consumes it
as `PVRBinding.APIKey` through its `pvr` binding, because it declares
`requires: [apiKey]` in its own `integrations.pvr` metadata. It never opens this
instance's `config.xml`.

Seerr is deliberately **not** a consumer of Lidarr's `pvr` offer. Seerr has
Radarr and Sonarr settings routes and no Lidarr one
(`server/routes/settings/` in the Seerr tree at v3.5.0), so it has nothing to
hand the key to.

No Bloud app consumed the offer when it was published. `apps/arr-mcp` wired the
Servarrs its image knew, and that image had no Lidarr adapter: `ServiceIdSchema`
in `src/config/schema.ts` was a closed `z.enum` of twelve service ids and
`lidarr` was not one of them, so a `services.lidarr` block failed validation at
startup rather than being ignored. The offer stayed published because the wiring
on this side was complete. Upstream added the adapter in 1.47.0, so
`apps/arr-mcp` declares `lidarr` under its `pvr` contract and writes the service
block the image reads.

The published value is adopted from the instance's own `config.xml`, never
generated here: that file is what the running instance authenticates with, and
the app itself can rewrite the key. Publishing runs on every `PreStart` and is
idempotent.

## The calendar feed

Lidarr also `provides: icsFeed`, so Radicale's feed-sync sidecar subscribes to
it the same way it subscribes to Radarr's and Sonarr's schedules:

```
http://apps-lidarr:8686/feed/v1/calendar/Lidarr.ics?apikey=<apiKey>
```

The endpoint authenticates with `?apikey=`, which is the only form that works
here: a calendar client, and the storage plugin that stands in for one, cannot
set an `X-Api-Key` header. The key is the same one the `pvr` offer publishes, so
no second credential exists to keep in step.

`calendarName: Music` is the CalDAV collection the consumer creates. It is a
provider fact rather than something the consumer derives from the app id, because
naming the collection after the app is what once produced
`calendar-service/radarr` in a family member's calendar.

## API calls

Base URL `http://localhost:8686`, every request carrying the key from
`config.xml` in `X-Api-Key`. The JSON uses camel-case keys with string enums,
unlike the PascalCase enum names in `config.xml`.

| Call | Purpose |
|------|---------|
| `GET /api/v1/config/host` | Read the host config; compare `authenticationMethod` case-insensitively with `external`. |
| `PUT /api/v1/config/host` | Only when it differs: set `authenticationMethod=external`, `authenticationRequired=enabled` in the document just read. |
| `GET /api/v1/config/host` | Re-read and fail loudly, naming the observed value, if the instance still does not report `external`. |
| `GET /api/v1/metadataprofile`, `GET /api/v1/qualityprofile` | Only when the root folder has to be created: resolve the two default ids Lidarr's root-folder validator requires. |
| `GET /api/v1/rootfolder`, `POST /api/v1/rootfolder` | Register `/music` when it is absent. |
| `GET /api/v1/downloadclient`, `POST .../test`, `POST`, `DELETE .../<id>` | Wire, prove, and prune the qBittorrent client. |

PostStart runs the auth check on every reconciliation. A settings edit through
the Lidarr UI can rewrite `config.xml` and flip the instance back to its forms
login; the next pass repairs it and logs `repaired external authentication`.

## Media-stack wiring

Two steps run in `PostStart` after the auth verification, and both are the shared
`pkg/servarr` code:

1. **Library root folder.** `GET /api/v1/rootfolder`, then
   `POST /api/v1/rootfolder` when the path is absent.
   `/music` is the mount `metadata.yaml` declares, so the directory always exists
   on disk; the app simply never registers it for itself.
2. **qBittorrent download client.** The provider comes from the resolved
   `downloadClient` binding, never from a probe. Bloud creates the
   `music-lidarr` category in qBittorrent, tests the client document against the
   provider, then stores it. When the provider is uninstalled, the entry Bloud
   wrote is pruned and an operator's own client is left alone.

The create body, with `musicCategory` as the one per-app field name:

```json
{"name":"qBittorrent (Bloud)","implementation":"QBittorrent","configContract":"QBittorrentSettings",
 "protocol":"torrent","priority":1,"enable":true,"tags":[],
 "fields":[{"name":"host","value":"apps-qbittorrent"},
           {"name":"port","value":8081},
           {"name":"useSsl","value":false},
           {"name":"urlBase","value":""},
           {"name":"username","value":""},
           {"name":"password","value":""},
           {"name":"musicCategory","value":"music-lidarr"}]}
```

The order of test-then-create, the reason the category is created first, the
identity rule for pruning, and the transient-failure policy are the same as for
Radarr and Sonarr. `apps/radarr/INTEGRATION.md` states them in full; this file
does not repeat them.

### The root folder needs more than a path

Radarr and Sonarr accept `{"path":"/music"}`. Lidarr does not. Its
`RootFolderController` adds three rules the other two do not:

```csharp
SharedValidator.RuleFor(c => c.Name).NotEmpty();
SharedValidator.RuleFor(c => c.DefaultMetadataProfileId).Cascade(CascadeMode.Stop)
    .ValidId().SetValidator(metadataProfileExistsValidator);
SharedValidator.RuleFor(c => c.DefaultQualityProfileId).Cascade(CascadeMode.Stop)
    .ValidId().SetValidator(qualityProfileExistsValidator);
```

A path-only POST therefore answers 400 with `'Name' must not be empty`,
`'Default Metadata Profile Id' must be greater than '0'`, and the same for the
quality profile. So `apps/lidarr/configurator.go` declares the two collections:

```go
MetadataProfileResource: "metadataprofile",
QualityProfileResource:  "qualityprofile",
```

`pkg/servarr` reads each one and sends the smallest id it lists, which is the
rule Lidarr used on itself. Migration 039 (`add_root_folder_add_defaults`) added
these same columns and backfilled them with `SELECT COALESCE(MIN(Id), 0)` from
each table and the path as the name. Bloud follows that rule, and on the install
path it is the only rule that can be right: a fresh instance seeds one profile of
each kind, and the root folder is registered before an operator has opened the
UI. The body that goes out:

```json
{"path":"/music","name":"/music",
 "defaultMetadataProfileId":1,"defaultQualityProfileId":1}
```

Three consequences a maintainer needs:

- **The name is the path.** That is Lidarr's own convention for these rows, not
  an invented label. It is what the migrated rows show in
  Settings → Media Management.
- **The monitor options are left out.** `MonitorTypes.All` and
  `NewItemMonitorTypes.All` are both the zero value, so the document the app
  reads back already says "monitor everything", which is what its add screen
  offers as the default.
- **An empty collection fails the node.** If a profile read returns nothing, the
  pass reports the empty table and the next pass retries. Sending a 0 id would
  fail the app's `ValidId` rule with a message that blames the folder instead.

`TestPostStart_RootFolderCarriesTheRequiredDefaults` pins the ids, and the fake
rejects a path-only document the way the real validator does, so a lifecycle that
stops sending them fails here rather than on a live instance.

## Prowlarr sync

Prowlarr carries a Lidarr application connector
(`src/NzbDrone.Core/Applications/Lidarr/` in the Prowlarr tree). Bloud wires it
when both apps are installed:

| Field | Value | Source |
|---|---|---|
| `implementation` | `Lidarr` | `public override string Name => "Lidarr"` in `Applications/Lidarr/Lidarr.cs` |
| `configContract` | `LidarrSettings` | `Applications/Lidarr/LidarrSettings.cs` |
| `prowlarrUrl`, `baseUrl`, `apiKey` | the three fields that settings class declares | same file |

`apps/prowlarr/configurator.go` names these next to the Sonarr and Radarr
constants, and `apps/prowlarr/metadata.yaml` declares the edge. A PVR whose
contract Prowlarr does not have is skipped with a warning rather than guessed at,
because the contract names are Prowlarr's own vocabulary.

## Security consequence (read this)

Servarr's `External` mode is **not** header-based SSO: the app installs
`NoAuthenticationHandler`, reads **no username header at all**, and treats every
request that reaches it as authenticated. There is no app-side auth to fall back
on.

Traefik's forward-auth middleware is therefore the *only* gate in front of
Lidarr, which means:

- the published host port **8686 is unauthenticated**; anything that can reach
  `localhost:8686` has full admin access to the instance;
- the port must never be exposed to untrusted hosts. Bloud's dev VM does not
  port-forward it off the machine; do not publish it on an interface reachable
  from the LAN or the internet.

## Files

| File | Purpose |
|------|---------|
| `apps/lidarr/metadata.yaml` | Container, volumes, healthcheck, forward-auth SSO, `pvr` and `icsFeed` offers |
| `apps/lidarr/configurator.go` | The values that make Lidarr Lidarr, passed to `pkg/servarr` |
| `apps/lidarr/registration.go` | Registers the `apps-lidarr` factory |
| `apps/lidarr/configurator_test.go` | Paths, ports, and wiring for this app |
| `pkg/servarr/` | The shared lifecycle every Servarr app compiles against |

## Verification

```bash
cd apps && go test ./lidarr/... ./prowlarr/...
cd services/host-agent && go test ./pkg/servarr/...
```

## Troubleshooting

| Symptom | Cause / fix |
|---------|-------------|
| Instance asks for a username/password | `AuthenticationMethod` was flipped back to a forms mode, or the key is duplicated. Reconcile: PostStart re-reads `/api/v1/config/host` and repairs it. |
| `401` from the API in host-agent logs | The `ApiKey` in `config.xml` does not match what the app loaded. Reconcile restarts the container on a config change; check for a duplicated `ApiKey` element. Consumers do not read this file: they take the key from the host secret store. |
| Container never becomes healthy | `/ping` only turns 200 once the database and web host are up; a first boot on a slow disk can use most of the 24 × 5 s window. |
| No download client in the UI | qBittorrent is not installed, so the `downloadClient` binding reports `Installed: false`. Install qBittorrent: the dependency edge plus the staleness re-run wires the client on the next pass. |
| Grabs land uncategorised | The `music-lidarr` category does not exist in qBittorrent, which never creates categories by itself. A reconcile creates it. |
| No Lidarr entry in Prowlarr's Settings → Apps | Lidarr is not installed, or it has not published its key yet. Both are skipped with a warning and fixed on a later pass. |
| Music calendar missing in the client | Radicale is not installed, or it has not re-rendered its feed jobs since Lidarr converged. Radicale's PostStart resync re-renders them. |
