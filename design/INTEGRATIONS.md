# Real integration relationships (from apps/*/metadata.yaml)

Use these in the app detail "Integrations" section. Do not invent links.

- `mediaServer` is provided by Jellyfin and Navidrome. Seerr and Arr MCP use
  Jellyfin. Navidrome MCP uses Navidrome.
- `pvr` is provided by Sonarr, Radarr, and Lidarr. Prowlarr, Seerr, and Arr MCP
  use it.
- `requestManager` is provided by Seerr and used by Arr MCP.
- `prowlarr` is provided by Prowlarr and used by Arr MCP.
- `downloadClient` is provided by qBittorrent and used by Sonarr, Radarr, and
  Lidarr.
- `appApi` pairs each companion app with its provider: Immich MCP uses Immich,
  AFFiNE MCP uses AFFiNE, Home Assistant MCP uses Home Assistant, and DAV MCP
  uses Radicale.
- `caldav` is provided by Radicale. AFFiNE and DAV MCP use it.
- `icsFeed` is provided by Sonarr, Radarr, and Lidarr. Radicale uses it.
- `agentApi` is provided by Hermes and used by Hermes Web UI.
- `mcp` is provided by the MCP helper apps and Penpot. Hermes uses it.
- `memory` is provided by Hindsight and used by Hermes.
- `matrixBot` is provided by Tuwunel and used by Hermes. `matrixHomeserver` is
  provided by Tuwunel and used by Cinny.
- `inference` is consumed by AFFiNE, Hermes, Hindsight, and Podly.
  `transcription` is consumed by Hermes and Podly. `tts` is consumed by Hermes.
  `embeddings` is consumed by Hindsight. These contracts use the instance
  setting as the provider and add no app relationship.
- Every app with `integrations.proxy` uses Traefik. Apps with `integrations.sso`
  use Authentik for single sign-on.

A good app detail shows two groups, with each app clickable to open its sheet:

- **Used by** (apps that consume what this app provides). Example Jellyfin:
  Arr MCP, Seerr.
- **Works with** / **Depends on** (apps this app consumes or is wired to).
  Example Seerr: Jellyfin (media server), Radarr, Sonarr (PVR).

Keep system plumbing (Traefik, Authentik) out of the end-user Integrations
list. Those belong in the plain "What Bloud sets up" list (web address, single
sign-on). Only name apps a person installed or can install.
