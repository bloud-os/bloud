# Plan: Who owns Immich's config

> Status: open. Written 2026-10-22 against `main` at `c67a359e`.
> Depends on the ML address fix in `fix/immich-machine-learning-url`, which
> landed the config-file write path this plan works around.
> Every Immich fact below was read from the running `immich-server:v3.3.3`
> image on a live install, not from docs alone.

## Why

Bloud writes Immich's config file to wire OIDC. That file does not override
Immich's settings; it replaces them. The result is that a Bloud install has no
operator-tunable Immich setting at all, and the Immich admin UI is the natural
place for most of them: ML model names, face clustering distances, job
concurrency, storage templates, map styles, SMTP.

The goal here is to find a shape where Bloud keeps the wiring it must own and the
operator keeps the Immich UI.

## The constraint, verified

Four facts, each read from the installed image. They compose into a lock with no
partial opening.

**1. A config file closes the write API, not only the UI.**
`server/dist/services/system-config.service.js:65-69`:

```js
async updateAdminConfig(dto) {
    const { configFile } = this.configRepository.getEnv();
    if (configFile) {
        throw new BadRequestException('Cannot update configuration while IMMICH_CONFIG_FILE is in use');
    }
```

**2. A config file replaces the stored config instead of overriding it.**
`server/dist/utils/config.js:56-58`:

```js
const partial = configFile
    ? await loadFromFile(repos, configFile)
    : await metadataRepo.get(SystemMetadataKey.SystemConfig);
```

The file is then merged over the built-in defaults, key by key. So a key Bloud
omits takes Immich's default, whatever the operator saved.

**3. There is no env-var route for the settings Bloud needs.** A search of
`server/dist` in v3.3.3 finds no `OAUTH_` read at all; Immich removed those
variables. Only `IMMICH_MACHINE_LEARNING_URL` and
`IMMICH_MACHINE_LEARNING_ENABLED` survive as env defaults, and the file outranks
them (`config.dto.js:555-556`).

**4. The UI greying is a symptom of 1.** `server.service.js:86` reports
`configFile: !!configFile`, and each settings control binds `disabled` to it.
`GET http://localhost:2283/api/server/features` on a Bloud install answers
`"configFile":true`.

Two side effects of the same flag:

- `server.service.js:22-26` marks `AdminOnboarding` complete when a config file
  is present, which is why a Bloud install skips Immich's wizard.
- `utils/config.js:78-82` throws when the config came from a file and fails
  schema validation. The same failure from the database only logs. A Bloud typo
  is a crash loop, not a warning.

Upstream considered a partial lock and declined it, on the grounds that working
out which source wins and surfacing it clearly gets tricky
([discussion #12408](https://github.com/immich-app/immich/discussions/12408)).

## The API path is open

Drop `IMMICH_CONFIG_FILE` and the whole Immich UI works. Bloud then configures
what it owns through the API:

| Fact | Where |
|---|---|
| `GET` and `PUT /api/admin/config` | `config-admin.controller.js:38,64,79` |
| `PUT` needs `adminConfig.update` and admin | `config-admin.controller.js:64`, `enum.js:161` |
| API keys are created at `/api/api-keys` | `api-key.controller.js:178` |
| A config write applies live, through `ConfigUpdate` events | `storage-template.service.js:338`, `database-backup.service.js:365` |
| The ML server address is re-checked every 30s | `config.dto.js:557-561`, `availabilityChecks.interval` |

`Bloud already has the hard half of this.` `PostStart` creates the bootstrap
admin and logs in. Adding one `PUT` after it is the same code path.

## The three problems this creates, and their answers

### A partial PUT destroys the operator's other settings

`updateConfig` (`utils/config.js:27-42`) filters the incoming DTO down to keys
that differ from Immich's defaults, then **replaces** the stored row:

```js
await metadataRepo.set(SystemMetadataKey.SystemConfig, partialConfig);
```

So a `PUT` that carries only Bloud's two keys deletes every value the operator
set. The fix is read-merge-write: `GET /api/admin/config` returns the full merged
config including the operator's non-default keys, Bloud applies only its own
keys to that object, and `PUT`s the whole thing back. Round-trip safe.

### A resync that always writes is churn

The self-healing pass runs every `BLOUD_RECONCILE_INTERVAL` (default 60s). A
`PUT` on every pass rewrites the row and emits a `ConfigUpdate` every minute,
which fills the audit log and restarts the cron and backup schedulers for no
reason. Bloud must diff first: read the effective config, apply its own keys,
and `PUT` only when the result differs from what is stored. That is the same
"no-op path is a read, never a write" rule that fixed Authentik's resync cost;
see [apps/authentik/integration.md](../../apps/authentik/integration.md).

### Bloud needs a credential that survives its own hardening

The config `PUT` cannot ride the password session on the second and later
passes if a pass closes it. It shipped a different way than this plan first
wrote: `apps/immich` now mints an API key for the bootstrap admin, stores it in
the secrets provider (`AppSecretsProvider.SetAppSecret`), verifies it on every
pass, and publishes it under the `appApi` contract for machine companions
(`apps/immich-mcp` consumes it). Immich API keys carry permissions, and the
admin account holds `adminConfig.update`.

The mint needs `/api/auth/login`, the only programmatic sign-in path Immich
has, so Bloud no longer sets `passwordLogin.enabled: false`: the internal admin
is the only account with a password, SSO users sign in through the provider,
and the login endpoint being open is Immich's own default. See
[apps/immich/INTEGRATION.md](../../apps/immich/INTEGRATION.md#the-companion-api-key)
for the mint, the verification rule, and the revocation path.

## What Bloud should own, and what it should not

The narrow list is the whole design. Bloud owns what Bloud created:

| Key | Why Bloud owns it |
|---|---|
| `oauth.*` | Bloud registered the client with the identity provider |
| `passwordLogin.enabled` | Bloud decides the sign-in policy it can support |
| `machineLearning.urls` | Bloud created the container the address names |

Everything else belongs to the operator, in the Immich UI, with no Bloud code.
That is the point of this plan: the list stays three keys, not a mirror of
Immich's config schema.

`machineLearning.urls` needs a merge rule, not an assignment. Immich's own
guidance for a remote GPU box is to **add** a URL so jobs fall back to the local
container when the remote one is down
([remote machine learning](https://docs.immich.app/guides/remote-machine-learning)).
So Bloud should ensure its URL is present and never remove another. If an
operator wants remote-only, that is a Bloud setting, not a deletion Bloud
overlooks.

## What this costs

- A first-boot window with no OIDC configured, between container start and the
  `PUT`. This is not new exposure: admin sign-up is already open for that same
  window today, because Immich leaves it open until an admin exists. Bloud
  already races it in `PostStart`.
- Immich's onboarding wizard returns, because the `configFile` flag no longer
  marks onboarding complete. `e2e/tests/immich.spec.ts` already clicks through
  it, so the suite is ready.
- One more persisted secret per app (the API key), and one more failure mode: a
  rotated or revoked key parks the app in `ERROR`.
- `PreStart` no longer writes Immich's config at all, so Immich joins the smaller
  set of apps whose configuration is API-driven rather than file-driven.

## Options not taken

**Config file plus an operator overlay.** Bloud keeps the file and deep-merges an
optional operator YAML from the app data dir. It covers every Immich key in one
merge and it is small. It is rejected here because it keeps the Immich UI locked,
which is the thing this plan exists to remove. It stays the fallback if the API
path turns out to be worse in practice.

**Write the file on first boot, then drop it.** Circular. The API refuses every
write while the file is present, so there is no way to seed the database row
first.

**Ask Immich for a partial lock.** Already declined upstream, twice.

## Open questions

1. Does a `PUT /api/admin/config` that carries an unchanged value still emit a
   `ConfigUpdate`? If it does, the diff must happen in Bloud before the call,
   which is the plan above. If it does not, the diff is optional. Needs a live
   check with an admin token.
2. Should the API key be visible in the dashboard, or held only by the host
   agent? Client credentials already have a declare-reveal-rotate-revoke
   surface; this is the same shape pointed at a third-party app.
3. Does an operator ever need to change `oauth.issuerUrl` by hand? Under a
   reverse proxy with a different external scheme, maybe. If so it needs a
   Bloud setting rather than Bloud forcing its value back every pass.

## Verification plan

Nothing here is done until these pass on a real install:

1. Fresh install, no `IMMICH_CONFIG_FILE`. OIDC sign-in works on first try.
2. Set a non-default value in the Immich UI (for example
   `machineLearning.facialRecognition.minFaces`). Wait past two reconcile
   intervals. The value survives.
3. Add a second `machineLearning.urls` entry in the UI. Bloud keeps both.
4. Remove Bloud's URL from the list. Bloud adds it back and logs why.
5. Revoke the API key. The app parks in `ERROR` with a message that names the
   credential.
6. `GET /api/server/features` reports `"configFile":false`.
