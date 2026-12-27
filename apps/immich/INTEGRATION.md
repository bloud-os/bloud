# Immich Integration

## Status: working, machine learning verified on a live install 2026-10-22

Immich is a four-container app: PostgreSQL (pgvector), Redis, the machine learning
server, and the server. The server container runs both the API and the job
workers, so Bloud declares no separate microservices container. Immich's own
environment table lists `api` and `microservices` as workers of the `server`
container ([environment variables](https://docs.immich.app/install/environment-variables/)).

## Container graph

```
apps-immich-postgres ─┐
apps-immich-redis    ─┼─> apps-immich-server
apps-immich-ml       ─┘
```

All four share the `immich-internal` network. Only the server publishes a port.
The ML server listens on 3003 inside that network and is reachable by no one
else, which is what Immich intends: the container "has no security measures
whatsoever" ([remote machine learning](https://docs.immich.app/guides/remote-machine-learning)).

## The generated config file

`PreStart` writes `config/immich-config.yaml` in the app data dir. The server
mounts that directory read-only and reads it through `IMMICH_CONFIG_FILE`.

Immich merges the file over its built-in defaults, so Bloud writes only the keys
it overrides. The defaults it does not write are correct for a Bloud install,
with one exception recorded below.

### The file is always written

`IMMICH_CONFIG_FILE` is set in `metadata.yaml` for every install, including one
with no identity provider. Immich then reads that path unconditionally. An early
return that skipped the write would point the server at a file that does not
exist. So `PreStart` always writes, and only the `oauth:` section depends on
`state.OIDC`.

### The machine learning address is the one key Bloud must write

Immich defaults the address in `server/dist/dtos/config.dto.js`:

```js
urls: [process.env.IMMICH_MACHINE_LEARNING_URL || 'http://immich-machine-learning:3003'],
```

Verified in the running `immich-server:v3.3.3` image. That host is the service
name in Immich's upstream compose file. Bloud names the container
`apps-immich-ml`, so the default name resolves on no Bloud install.

The failure is silent at install time and total in effect. Immich marks the ML
server unhealthy and keeps serving:

```
[Api:MachineLearningRepository] Machine learning server became unhealthy (http://immich-machine-learning:3003).
```

Every smart search, face detection, facial recognition, duplicate detection, and
OCR job then fails. Because the ML server downloads a model into `/cache` only
when a job asks it to run inference, the `model-cache` volume stays empty
forever. An empty cache is the observable symptom of a wrong address, not a
separate fault.

Every ML sub-feature defaults to enabled in the same file: `clip`,
`duplicateDetection`, `facialRecognition`, and `ocr` each carry `enabled: true`.
So the address is the only missing wire. Nothing else needs a key.

### The config file owns the whole Immich config, not just the keys it writes

`IMMICH_CONFIG_FILE` is not an override layer. When it is set, Immich reads the
file **instead of** the database row that holds the UI's settings
(`server/dist/utils/config.js:56-58` in `immich-server:v3.3.3`):

```js
const partial = configFile
    ? await loadFromFile(repos, configFile)
    : await metadataRepo.get(SystemMetadataKey.SystemConfig);
```

The file is then merged over the built-in defaults, key by key. So a key Bloud
omits takes Immich's default, and a value an operator saved in the Immich UI is
never read.

The write path is closed at the server, not only greyed out in the browser
(`server/dist/services/system-config.service.js:65-69`):

```js
async updateAdminConfig(dto) {
    const { configFile } = this.configRepository.getEnv();
    if (configFile) {
        throw new BadRequestException('Cannot update configuration while IMMICH_CONFIG_FILE is in use');
    }
```

The UI reflects that flag: `server.service.js:86` reports `configFile: !!configFile`,
and each settings control binds its `disabled` to it. The docs state the same
("specifying `IMMICH_CONFIG_FILE` will disable the ability to edit other
properties from the Immich web UI",
[config file](https://docs.immich.app/install/config-file/), page dated
2026-10-08), and a maintainer confirmed the all-or-nothing design is deliberate
and declined to make the lock partial
([discussion #12408](https://github.com/immich-app/immich/discussions/12408)).

There is no env-var route around it for the settings Bloud needs most. Immich
removed the old `OAUTH_*` variables: a search of `server/dist` in v3.3.3 finds no
`OAUTH_` read at all. Only two ML settings have env fallbacks,
`IMMICH_MACHINE_LEARNING_URL` and `IMMICH_MACHINE_LEARNING_ENABLED`, and the
config file outranks both.

Two consequences for app authors:

- Every Immich setting that matters must be a key in the generated file. A
  setting Bloud omits is a setting nobody can change, and an operator-tunable
  setting must become a Bloud setting that renders into this file.
- A malformed file is fatal, not a warning. `utils/config.js:78-82` throws when
  the config came from a file and fails schema validation; the same failure from
  the database only logs. Bloud-generated content must parse.

`IMMICH_LOG_LEVEL` is a second, smaller env lock: `system-config.service.js:60-62`
refuses a logging-level change while it is set, and Bloud sets it for both the
server and the ML container.

## Mount markers

Immich v3.1 crash-loops at startup when a `.immich` marker is missing. Its
startup check re-verifies only the markers it already recorded as passed in the
database, and never recreates a missing one. `ensureMountMarkers` creates the
six folders of Immich's `StorageFolder` enum and their markers on every pass, so
the check is self-healing after a data-dir wipe.

Marker content is the fixed non-empty value `bloud`. Immich accepts any
non-empty marker, and a fixed value keeps the PreStart output deterministic so
the golden snapshot does not change on every pass. `managedfile.Write` compares
content and would report a change on every pass, so this one file is written
directly.

## The bootstrap admin

Immich shows a first-admin registration page until an admin exists, which would
put SSO login behind a form Bloud cannot fill. `PostStart` creates the admin
through `/api/auth/admin-sign-up` and keeps its password in the secrets store.
The password is never shown to a user.

The admin's email is the operator's SSO identity (`deps.Identity.OperatorEmail`,
the same pattern AFFiNE uses), not a synthetic Bloud account. Immich links an
OIDC login to an existing account by email when the account has no OAuth id
yet, so the operator's SSO sign-in lands on this admin account. The operator
therefore owns the library under the same account Bloud controls, and the
companion API key minted from that session sees the library. A local fallback
email is used only when no operator email exists, as in direct CLI use.

Immich answers 400 when an admin already exists, and the message wording
changed across releases, so `api.go` accepts both known wordings as "already
done".

## Legacy install migration

An install created before the bootstrap admin carried the operator email keeps
its admin at the synthetic address `bloud-admin@localhost`. The companion key
minted from that session belongs to an account that owns no photos, so the
Immich MCP tools return an empty library, and the operator API key setting that
PR #87 removed has no replacement path on such an install. `migrate.go` runs
one idempotent migration for that state, from `PostStart`, whenever the
bootstrap ends without a verified session or its one-shot marker is missing.

The migration converges the companion key onto the account that carries the
operator email, and it picks its branch from what the server reports:

- **No account holds the operator email yet.** The synthetic admin adopts it:
  the migration signs in with the old bootstrap credentials and changes the
  account's email. The stored key stays valid, because the key belongs to the
  user id and the user id does not change. The account still carries no OAuth
  id, so the operator's first SSO sign-in links to it by email, and the library
  grows under the account that owns the key.
- **An account already holds the operator email** (the operator signed in
  through SSO). Immich links an OAuth login to an account by email only while
  the account has no OAuth id, so the migration must not move the synthetic
  admin's email onto an address another account holds; it would collide, and the
  operator's SSO sign-in would then fail. Instead it converges the account that
  holds the address: the migration sets the bootstrap password on it, signs in
  as the operator, mints a companion key from that session, stores it over the
  old one, and revokes the old key so no valid credential is left on the empty
  synthetic account. The synthetic admin stays as the internal admin.

Neither branch deletes a user, a photo, or any other user data, and neither
creates a second user or a second key. The migration runs once per install,
marked by the `legacyAdminMigrated` app secret, and the mark is set only when
the migration has nothing left to do. A pass that failed halfway leaves the
mark unset, so a later pass retries even when the bootstrap fast path already
succeeds: the converge branch can set the password and then fail to mint the
replacement key, and without the mark that install would stay on the synthetic
account forever.

**What happened to the `immich_api_key` setting.** PR #87 removed the setting,
its API, and the orchestrator override; nothing reads a stored value any more,
a stale row is inert, and the migration makes the setting unnecessary: in both
branches the companion key belongs to the operator's account after one
reconciliation pass. No manual Settings step is required on an upgraded
install.

## The companion API key

Machine companions authenticate to the Immich API with an API key, never with
the admin password. `PostStart` mints one from the admin's session and
publishes it under the `appApi` contract; `apps/immich-mcp` is the consumer
today. Because the admin account carries the operator's SSO email, the key
belongs to the account that owns the photos, so asset reads see the library
without an operator setting. The mint is `POST /api/api-keys` (the global
`/api` prefix plus the controller's own name; `/api-keys` answers 404), which
returns the secret exactly once;
Immich stores only its hash. The key is named "Bloud immich-mcp" so it is
recognizable in the admin's API Keys screen.

The mint needs `/api/auth/login`, the only programmatic sign-in path Immich
has, so the generated config no longer sets `passwordLogin.enabled: false`.
That is a deliberate policy change, and it is safe in shape: the internal admin
is the only account with a password. SSO users are created by the provider and
have no password to type, so re-opening the login endpoint does not open a
second way into anyone's account; it re-enables the one credential Bloud holds
itself. Immich's own default is enabled; Bloud used to narrow it.

The rules the mint follows, the same ones Home Assistant's companion token set:

- **Mint once, reuse.** Every pass that finds the stored key valid is a read. A
  mint per pass would leave a new row on the admin's key list every
  reconciliation cycle.
- **Verify every pass.** `GET /api/api-keys/me` with the stored key answers 200
  while the key exists and 401 after it was deleted. A 401 replaces the key on
  the next pass. An unreachable server is inconclusive, and the stored key is
  kept rather than replaced: a brief outage must not churn the key list.
- **A failure is a warning.** The key serves consumers only, so an install with
  no companion does not fail over a missing key. The next pass retries.

**Revocation** is Immich's own: Account Settings, API Keys, delete the key
named "Bloud immich-mcp". The wrapper then re-mints on its next pass, because
the verification step sees the 401.

**There is no revoke-on-uninstall step, and that is deliberate.** Immich is a
four-container app, and the removal path deletes containers in declaration
order: the postgres container is gone before the server node's teardown hook
runs, so an API call at that point cannot authenticate anywhere. The key's
lifecycle is tied to Immich's data instead: the key row lives in the same
database as the library it unlocks, and a data-dir wipe leaves a stored secret
that no longer authenticates, which the verification step replaces on the next
pass.

## Verified constants

| Fact | Where it was read |
|---|---|
| ML default URL is `http://immich-machine-learning:3003` | `config.dto.js` in `immich-server:v3.3.3` |
| ML listens on 3003 | same image; [environment variables](https://docs.immich.app/install/environment-variables/) |
| ML answers `pong` on `/ping` | `apps-immich-ml` container, 2026-10-22 |
| The ML image ships no `curl` | `command -v curl` in `apps-immich-ml` |
| The ML image ships `/opt/venv/bin/python3` | same container |
| Every ML sub-feature defaults to enabled | `config.dto.js` in `immich-server:v3.3.3` |
| `POST /api/api-keys` mints a key and returns the secret once | `api-key.controller.ts` and `api-key.dto.ts` in the immich source; stable since v2; the path is the global `/api` prefix plus the controller name, read off the running server 2026-12-11 |
| `GET /api/api-keys/me` answers with the key used to access it | same controller; `permission: false`, so the key authenticates its own check |
| `GET /api/admin/users` lists users for an admin session, deleted users excluded | `user-admin.controller.ts` and `user.repository.ts` (`getByEmail` filters `deletedAt is null`) in immich-server v3.4.2 |
| `PUT /api/users/me` changes the session user's email; 400 "Email is not available" when another account holds it | `user.service.ts` `updateMe` in v3.4.2 |
| `PUT /api/admin/users/:id` sets a user's password from an admin session | `user-admin.service.ts` `update` in v3.4.2 |
| `DELETE /api/api-keys/:id` revokes a key, owner only, 204 | `api-key.controller.ts` and `api-key.service.ts` in v3.4.2 |
| An OAuth login links by email only to an account with no OAuth id; a linked account makes it fail | `auth.service.ts` OAuth callback in v3.4.2 |
| A login against an account with no password is rejected like a wrong password | `auth.service.ts` `login` in v3.4.2 |

The health probe uses `python3` for that reason. A `curl` probe would fail on an
image that has no curl, and the node would never promote.

## Troubleshooting

```bash
# What address does the server dial?
podman logs apps-immich-server 2>&1 | grep -i "machine learning"

# Is the ML server up at all?
podman exec apps-immich-ml python3 -c \
  "import urllib.request;print(urllib.request.urlopen('http://127.0.0.1:3003/ping').read())"

# Can the server reach it by the name Bloud writes?
podman exec apps-immich-server curl -s http://apps-immich-ml:3003/ping

# Models downloaded? A populated cache holds hundreds of MB.
ls -l $BLOUD_DATA_DIR/apps/immich/model-cache
```

If the address is wrong, the second and third commands pass and the first names a
host that is not `apps-immich-ml`.

## Known limitations

Nothing in Immich is operator-tunable on a Bloud install. The config file owns
the whole config and the API refuses a write while it is in use, so the settings
above (ML model names, job concurrency, `minFaces`, clustering distances) are
fixed at Immich's defaults until Bloud renders them from a Bloud-side setting.

## Icon

`icon.png` (512x512 PNG) came from commit bc515fd7, which added the icons the
catalog was missing. It follows the catalog convention in AGENTS.md.
