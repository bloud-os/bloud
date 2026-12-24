# Real integration relationships (from apps/*/metadata.yaml)

Use these in the app detail "Integrations" section. Do not invent links.

- Contract `mediaServer` (provided by Jellyfin) is used by: Seerr (requests),
  Navidrome (music server), Navidrome MCP, Arr MCP.
- Contract `pvr` (provided by Sonarr, Radarr, Lidarr) is used by: Prowlarr,
  Seerr, Arr MCP.
- Contract `requestManager` (provided by Seerr) is used by: Arr MCP.
- Contract `agentApi` (provided by Hermes) is used by: Hermes Web UI.
- Contract `appApi` and `caldav` pairs: Immich ↔ Immich MCP; AFFiNE ↔ AFFiNE
  MCP (and DAV MCP reads CalDAV/Radicale); Home Assistant ↔ Home Assistant MCP;
  Radicale provides `caldav`, Sonarr/Radarr/Lidarr provide `icsFeed` calendars.
- Contract `mcp` is provided by the MCP helper apps and used by Hermes, Bloud
  MCP, and the chat assistant.
- `inference` (chat/models) is consumed by AFFiNE, Hermes, Hindsight, Podly.
- `transcription` is consumed by Hermes and Podly.
- Every app with `integrations.proxy` uses Traefik; apps with `integrations.sso`
  use Authentik's single sign-on.

A good app detail shows two groups, with each app clickable to open its sheet:

- **Used by** (apps that consume what this app provides). Example Jellyfin:
  Seerr, Navidrome, Arr MCP.
- **Works with** / **Depends on** (apps this app consumes or is wired to).
  Example Seerr: Jellyfin (media server), Sonarr, Radarr (PVR), Prowlarr.

Keep system plumbing (Traefik, Authentik) out of the end-user Integrations
list; those belong in the plain "What Bloud sets up" list (web address,
single sign-on). Only name apps a person installed or can install.
