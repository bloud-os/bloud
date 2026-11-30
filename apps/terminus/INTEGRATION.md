# Terminus Integration

## Status: installed and signed in on a live instance

Bloud installs Terminus, brings up its four containers, creates the first account,
and hands the sign-in address and password to the operator.

This ran against `ghcr.io/usetrmnl/terminus:0.78.0`. Two claims that came from
reading the source were wrong, and each is recorded where it landed: the
registration confirm param is `login-confirm`, not `confirm_login`, and the `/up`
health path redirects to the sign-in page instead of reporting health. A third
problem came from Bloud's own side: the image runs as uid 1000, so the bind-mounted
directories had to be opened before the app could start. Section "What a live
install settled" keeps the record.

## Why `none` is the honest strategy

Terminus has one credential path: a Rodauth session for the browser, and the JWT
that same Rodauth mints for the device API. It has no OIDC client, no LDAP, and no
trusted-header or proxy-auth hook. Bloud cannot delegate an authentication it has
no way to hand over, so `sso.strategy: none` states the app's real capability.

`forward-auth` would make things worse rather than different. Forward-auth gates a
request, and it signs anyone in only when the app reads the identity header the
proxy adds. Terminus does not. The feature list in
`slices/authentication/middleware.rb` is `active_sessions`, `audit_logging`,
`change_login`, `change_password`, `create_account`, `disallow_common_passwords`,
`hanami`, `jwt_refresh`, `login`, `logout`, `remember`, and `recovery_codes`, and
none of them is a trusted-header hook. Navidrome can use `forward-auth` because it
ships a proxy-header option; Terminus has no equivalent, so the operator would meet
two login walls instead of one.

The only mechanism that could sign the operator in without a password is forging
Rodauth's session cookie, because Bloud generates `APP_SECRET` and Rodauth's
`hmac_secret` is that same value. Bloud does not do that. It would depend on a
versioned internal cookie format, `rodauth 2.48.0` today, and it would mean Bloud
can mint sessions for an app it does not own.

The device API is also the reason to leave Terminus's own accounts switched on. Each
display authenticates every poll with a per-device token Terminus mints from its
account system. That token exists only because Terminus has accounts to mint it
from, so removing the account system removes the displays' door.

## The first registrant is the only administrator

Terminus opens registration to anyone, and its Rodauth hook decides who is
verified:

```ruby
# slices/authentication/middleware.rb, after_create_account
status_id = db[:user].one? ? VERIFIED_ID : UNVERIFIED_ID
```

`db[:user].one?` asks whether the user table holds exactly one row, and it runs
after the new user is inserted. So the first account to be created is verified and
every later one is not. Terminus's `after_login` hook then logs an unverified
account straight back out with "Your account requires verification before
proceeding. Please contact administration for access."

Two consequences drive the whole configurator.

**A second registration is not a retry.** It succeeds, creates a user row, and
produces an account that can never sign in. An install that registers twice ends up
with two user rows and one usable account, and nothing in the app says which is
which.

**Whoever opens the page first owns the install.** Between the container becoming
healthy and the operator opening the dashboard there is a window in which any
reachable client can take the verified account. Bloud's PostStart closes that window
by registering immediately, on the same pass that promotes the node.

Bloud therefore registers the first account itself, with a password it mints and
stores, and publishes that password under the `clientPassword` contract so the
operator can read it back.

### The registration payload

`POST /register` takes four fields, and the fourth is not optional:

| Field | Why it is there |
| --- | --- |
| `login` | Rodauth's login param. Terminus labels it "Email" and stores it in the user's email column. |
| `login-confirm` | Rodauth reads the confirmation from the param named by `login_confirm_param`, which its `login_password_requirements_base` feature sets to `login-confirm`. Terminus does not turn `require_login_confirmation?` off, so a post without that key is refused with 422 "logins do not match" before anything is written. |
| `password` | Rodauth's password param. No confirmation is required: Terminus sets `require_password_confirmation? false`. |
| `name` | Terminus's own field, copied onto the user row beside Rodauth's account row. Without it the account has no display name. |

The param name is the part that cannot be guessed. An earlier version of this
integration sent `confirm_login`, which Rodauth ignores, and every registration came
back 422 with `{"field-error":["login","logins do not match"]}` while the reason sat
in a message about a field Bloud believed it had filled in.

Bloud sends the login twice. There is nothing to mistype, and the field is the only
one the app checks that way.

### Why the sign-in check follows the registration

A created account is not yet a usable one. Terminus gives no unauthenticated signal
that says whether a user row already existed, and depending on how its
`after_create_account` redirect renders, the refusal can arrive on the registration
response or be left for the next sign-in attempt. So Bloud asks the only question
the app answers honestly: can this credential sign in?

That gives three settled outcomes, recorded in
`<appDataDir>/config/accounts.state`:

| Outcome | Meaning |
| --- | --- |
| `created` | Bloud registered the account and the app signed in with it. |
| `existing` | The app already accepted Bloud's stored credential, so the state file was gone but the account was not. |
| `blocked` | The app holds an account Bloud cannot own. No credential is published. |

`blocked` is the honest answer to a database Bloud did not create: a restored
backup, or a hand-made account from before Bloud got there. Bloud cannot take such
an account over, because Terminus sets a password only for a request that already
proves the caller can sign in. So Bloud withdraws the password it minted, rather
than leaving a reveal surface that shows a password opening nothing, and logs what
the operator must do instead.

Any other refusal is returned as an error. The app understood the request and said
no for a reason Bloud cannot guess at, and an install with no account is not an
install to mark as converged.

### Why the outcome is recorded rather than re-derived

Rodauth runs a password hash over every credential it checks. An unguarded probe
would spend a bcrypt run every reconciliation on an install that has nothing to
change, in front of every install queued behind it. The state file makes a settled
pass read one small host file and make no request at all.

A lost state file is not a hazard: the login probe runs, succeeds, and re-settles as
`existing`. It never registers, which is the outcome that would actually damage the
install.

## Config delivery: a host-only env file

Two values cannot live in `metadata.yaml`, so `PreStart` writes them to
`<appDataDir>/config/terminus.env` and both Terminus containers name that file as
their `envFile`.

| Value | Why it is generated |
| --- | --- |
| `API_URI` | The address a TRMNL display dials. Terminus puts it into the image URLs it hands the device, so the server and the display must agree on it exactly. It is read from the instance's public URL on every pass. The app declares no default, so an unset value stops the app at boot. |
| `APP_SECRET` | Terminus derives its session cookie secret, its Rodauth HMAC secret, and its JWT signing key from this one value. The app's default is a random value regenerated at every boot, which would log out every session and invalidate every device token on every restart. |

The app constrains `APP_SECRET` to at least 64 characters
(`config/settings.rb`, `min_size: 64`), so Bloud mints 64 bytes and renders them as
64 base64url characters or more.

The signing key is read back out of the file the install already has, never
regenerated. That is what makes a steady-state `PreStart` a read-only diff, and it
is what keeps one key for the life of the install.

### The recreate decision is per node

Two containers are created from one file, so the recreate signal has to be per node
rather than the file's own changed flag. `managedfile.Write` reports `changed=false`
to whoever writes second, so a shared flag would restart the first writer and tell
the second that nothing happened while its own container still ran the previous
bytes. Each node stamps the bytes its own container was created from, in
`config/<node>.env-stamp`.

The worker needs this on its own. When the instance address changes, the web node
can only ask for its own container to be replaced, and a worker left on the old
`APP_SECRET` mints tokens the web process will not accept.

## Why rotation is `none`

The `clientPassword` contract publishes `rotate: none`, and that is a statement
about Terminus, not a gap in Bloud.

Terminus can set a password only through a request that already proves the caller
can sign in: Rodauth's `change_password` route needs the current password, and the
admin user form at `/users/:id/edit` renders an htmx fragment rather than a JSON
API. Once the old password is gone from Bloud's store there is no path for a new one
into the app.

Two changes would make rotation real, and neither is Bloud's to make:

- Terminus exposing an administrative API that sets a password for another account.
- Terminus accepting a Bloud-signed identity, which would retire this contract
  entirely and move the app to `native-oidc`.

Until then a lost password has two recoveries, and both are named in the log line
Bloud writes: sign in with the account and change the password inside Terminus, or
clear the app's database and let Bloud register again.

Because rotation is none, the reveal policy has to be `always`. A `reveal: once`
credential that cannot be rotated is a trap. The panel's advice after the single
reveal is spent is to rotate for a value that can be shown, and Terminus cannot
rotate. The first live install spent its one reveal before the operator saw the
account name, and the password came back only from the secret store on disk.

## What Bloud leaves alone

Bloud writes two environment values and one account. It does not touch anything
else in the app's state.

- No device, screen, playlist, firmware, or extension is created or modified.
- No file under the app's own trees is edited. The uploads, fonts, log, and tmp
  directories are mounted so the app can write them, not so Bloud can.
- The account Bloud creates is an ordinary one. An operator can rename it, change
  its password inside Terminus, or add more users at `/users/new`. A password
  changed inside Terminus makes the published value stale, and Bloud will not
  notice, because the state file says the account is settled.

That last point is the cost of the state file. It buys a steady-state pass that makes
no request, and it pays for that with a credential that can go stale without Bloud
seeing it. The alternative, probing every pass, was rejected for the bcrypt cost
above.

## The four containers

| Node | Image | Why it is its own node |
| --- | --- | --- |
| `apps-terminus-postgres` | `docker.io/library/postgres:18` | Terminus declares its own database, per invariant 3. |
| `apps-terminus-valkey` | `docker.io/valkey/valkey:9.1.3-alpine` | Sidekiq's broker. Valkey speaks the Redis protocol; upstream's own compose runs Valkey, so Bloud runs what upstream tests. |
| `apps-terminus` | `ghcr.io/usetrmnl/terminus:0.78.0` | The web process, and the only routed node. |
| `apps-terminus-worker` | same image | Sidekiq. Without it the app serves and every display keeps the last screen it was given, which looks like a working install that has simply stopped refreshing. |

The worker is ordered after the web node because the migrations that create the
tables its jobs write run in the web container's entrypoint. Upstream's compose
orders it the same way, behind `service_healthy`.

Only the web container sets `APP_SETUP: true`. The image's entrypoint runs
`hanami assets compile` and `hanami db migrate` under that flag. Upstream sets it on
the worker too, which races two containers over the same migration; Bloud does not,
and the worker has no assets to compile.

`HANAMI_PORT` is set on the web container only, and it is required: `config/puma.rb`
reads it with `ENV.fetch` and no default, so an unset value exits the container at
once rather than starting a misconfigured app.

The worker's health check reads `/proc/1/cmdline` instead of using `pgrep`, which is
what upstream's compose uses. The image ships curl but not procps, so `pgrep` is not
there. The image has no `tini`, and its entrypoint ends in `exec(*ARGV)`, so PID 1 in
the worker really is sidekiq.

The web probe is `/login`, not `/up`. Terminus declares a health slice at `/up`, but
its authentication mount answers that request first with a 302 to `/login`, so `/up`
proves only that a socket is open. A 200 from `/login` means Hanami booted and Rodauth
can render. Migrations run in the entrypoint before puma binds, so a process that can
answer already has its schema.

Valkey has no password. The container sits on the app's internal network only, so
nothing outside this install can open the port, and a shared secret with no peer to
share it with is one more value to rotate for no change in reach.

## The bind mounts had to be opened

The image ends in `USER 1000:1000`. Bloud creates every bind-mount source with
`os.MkdirAll(source, 0755)` in `ensureMountDirs`, owned by the user running
host-agent, and under rootless podman the container's uid 1000 is not that user. The
app could read `/app/tmp` and could not create a directory inside it, so it died at
boot with `Errno::EACCES: Permission denied @ dir_s_mkdir - /app/tmp/mini_magick` and
restarted 43 times before anything named the mount behind it.

`ensureWritableDirs` in `dirs.go` creates the four writable trees and opens them with
`managedfile.EnsureWritable(dir, 0o777)`, which is what Authentik already does for the
same reason. postgres and valkey are left alone: both images start as root and set up
their own directory before they drop privileges.

## Icon

`icon.png` is `trmnl.png` from [selfh.st/icons](https://selfh.st/icons/), fetched
from the jsDelivr mirror and committed unchanged. Terminus is the server for TRMNL
displays, and the icon set carries the device rather than the server.

## Testing

`apps/terminus/configurator_test.go` runs the configurator against
`apps/terminus/fake_test.go`, a fake built from the app's own routes and its own
feature specs. It covers:

- the first registration creates the account whose password Bloud published, and
  the app treats it as verified;
- the payload carries `login-confirm` by wire name, because Rodauth ignores any
  other key and answers 422;
- a settled pass makes no request at all;
- a lost state file re-settles as `existing` and registers nothing;
- an install whose account Bloud cannot own withdraws its credential and settles
  `blocked`, by way of the sign-in check and by way of a refusal on the registration
  itself;
- a server fault on either the registration or the probe is retried, and does not
  register a second account;
- the env file converges: first pass recreates, second pass reads;
- the address follows the instance and the signing key does not;
- the worker asks for its own recreate when the web node's stamp already matches.

`apps/conformance_test.go` runs both nodes through the shared harness.

## What a live install settled

The install ran on the native backend. These were the claims the fake could not
prove:

1. `0.78.0` starts with the declared environment. It does, once the bind mounts are
   writable. `HANAMI_PORT`, `API_URI`, `APP_SECRET`, `DATABASE_URL`, and
   `KEYVALUE_URL` are the names the app reads.
2. The entrypoint completes `hanami assets compile` and `hanami db migrate` inside
   the health budget. It did, and the web node came up within its retries.
3. `POST /register` takes JSON. It does, and the confirm param is `login-confirm`.
   A wrong key answers 422 with a `field-error` array beside the `error` string.
4. A Rodauth JSON login failure answers 401. It does: the live log shows
   `POST 401 /login` for the probe against an account that did not exist yet.
5. `curl` is in the shipped image. It is, and both probes ran.

Still unproven:

- The estimated size in `metadata.yaml` is a computed figure from the compressed
  manifest, not a measurement.
- A `blocked` install, where the database already holds an account Bloud cannot own,
  has not been produced on a live instance. The fake covers that branch.
- Whether an account created by hand after Bloud's really does come out unverified,
  which the fake models from `after_create_account`.

## Validation strategy

- Fast tier: the app's unit tests, the conformance harness for both nodes, the image
  pin check, and the catalog-derived document checks.
- Integration tier (not run for this change): install through the real API, wait for
  convergence, then assert behaviourally that the app answers and that the published
  credential signs in.
- e2e: no spec ships with this change. The app's sign-in form is a server-rendered
  form with fields labelled "Email", "Confirm Email", and "Password" and a "Create"
  or "Login" button, which is enough to write the rung, but no run against a live
  instance has confirmed the dashboard tile and the reveal flow end to end.
