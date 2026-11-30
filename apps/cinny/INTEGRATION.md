# Cinny

Cinny is a Matrix web client. Bloud runs it as a static bundle: the image is
nginx with the built app baked in, so the app has no database and no state on the
server. A person's session lives in their own browser.

## What the configurator writes

The image ships a `config.json` that lists public homeservers and opens on one of
them. A person who installs Cinny through Bloud does not want to choose from that
list, and should not have to type an address Bloud already knows. So the
configurator renders that file and metadata.yaml mounts it read-only over the copy
in the image:

| Field | Value | Why |
|---|---|---|
| `homeserverList` | the one installed `matrixHomeserver` provider | the sign-in screen offers one server, and the client opens on it |
| `defaultHomeserver` | `0` | Cinny indexes into the list rather than holding its own default |
| `allowCustomHomeservers` | `false` | the address is Bloud's to know |
| `featuredCommunities` | empty | the public explore panel advertises other people's servers |

The address is the provider's **public** URL, derived with
`AppState.AppExternalURL`. The binding's own `BaseURL` answers how a container
reaches the provider, and a person's browser is not a container.

With no homeserver installed the list is empty rather than defaulted. The client
then says it has no server, which is truer than offering a public server nobody
chose.

A change to this file needs no restart. nginx serves it as a static asset, so the
browser picks up new bytes on its next load, and `PreStart` reports
`NoRestart()` even when the bytes changed. Recreating the container would drop
every open session to notice something the browser could see by itself.

## How sign-in works

Cinny declares `sso.strategy: native-oidc` with `callbackPath: /`. The person meets
one identity provider: Cinny asks Tuwunel, Tuwunel redirects to Authentik, and the
browser arrives back at the Cinny origin holding a Matrix access token.

No forward-auth gate sits in front of this origin. The app holds its own session,
and a gate would ask for the same identity twice and still could not carry it into
the client, which holds a Matrix access token rather than a session with Bloud.

## The contract this needs

`matrixHomeserver` carries an address and no credential. The other Matrix contract,
`matrixBot`, also names the homeserver, and its payload is a bot's own bearer: a
client that declared it to learn an address could speak as the bot.

## What the image serves

`ghcr.io/cinnyapp/cinny` is `nginx:1.31.5-alpine` with the bundle at `/app`,
symlinked to the nginx root, and it listens on 80. The container publishes
`8282 -> 80`, because Traefik dials `http://localhost:<port>` and 80 is Traefik's
own port on this host. The health check is a `wget` of the root, which works
because the base image is Alpine and busybox provides `wget`.

Cross-origin calls need no wiring. Tuwunel answers the client API with
`Access-Control-Allow-Origin: *`, so the browser can talk to the homeserver from
the Cinny origin. Verified against the live instance with an `OPTIONS` preflight
on `/_matrix/client/v3/login`.

## Icon

selfh.st does not carry a Cinny icon, so this file is the record of where the
committed `icon.png` came from: the Cinny repository, path
`public/res/android/android-chrome-512x512.png` on the `dev` branch, fetched
2026-10-28 and committed unchanged.

## One limit worth knowing

Tuwunel 1.9.4 does not serve `POST /_matrix/client/v3/create_room`. It answers
`M_UNRECOGNIZED`, the same body it returns for a path that does not exist, and
it does so for both the bot account and an operator account, and over the
loopback port as well as through the proxy. So Cinny's Create Room action cannot
complete against Tuwunel. Rooms a person already belongs to, including invites,
work normally.
