# Changelog

## [v0.2.22] - 2027-01-02

### Fixed

- The assistant can now search, add, and manage your Bloopfeed podcasts. (#366)
- The Logs page now shows app logs on hosts where Podman defaults to the journald log driver. (#364)
- `./bloud logs` shows the dev loop logs on the native backend. (#364)

## [v0.2.21] - 2027-01-02

### Added

- An end-to-end test covers the Bloopfeed install and sign-in journey. (#359)

### Fixed

- Bloopfeed keeps season and episode numbers for podcasts that were already ingested, and its feeds now carry them. (#359)

## [v0.2.20] - 2026-12-31

### Changed

- Bloopfeed no longer uses a whitelist. You can choose to backfill existing episodes instead. (#357)

### Fixed

- The Bloopfeed RSS feed now includes episodes that were already processed. (#357)
- Hermes no longer restarts every minute when its memory configuration has not changed. (#356)
- The Settings overview now shows the number of accounts and configured AI endpoints instead of a fixed placeholder. (#355)

## [v0.2.19] - 2026-12-31

### Added

- The Bloopfeed app now gives the assistant a podcast tool namespace when both apps are installed. (#353)

### Fixed

- The Bloopfeed image now runs on both Intel and ARM machines. (#353)
- The Integrations section of an app now names the end app instead of an automatic helper app. (#352)

## [v0.2.18] - 2026-12-31

### Added

- Bloopfeed app that removes ads from podcasts and serves ad-free RSS feeds with Bloud single sign-on. (#349)

### Changed

- The demo video uses plain prompts that do not name an MCP server or tool. (#350)
- The demo video starts on the home screen, opens Chat, and shows its captions above the prompt field. (#348)
- The demo video now starts in dark mode after the model setup, installs Home Assistant from chat, and shows an automation built there. (#347)

### Fixed

- In Chat, a plain request such as "Install Home Assistant" now finds the Bloud app tools and asks for approval before it changes the instance. (#350)
- New Home Assistant installs include the default automation, script, and scene configuration, so automations load and appear in Home Assistant. (#347)
- A Hermes update no longer leaves the app stuck after a restart. Bloud now updates Hermes through the running app when the host cannot write its data directory. (#344)
- An update that changes the app catalog now takes effect on the next pass, without restarting Bloud. (#344)
- Tapping a text field on a phone no longer zooms the whole page in. (#346)

## [v0.2.17] - 2026-12-30

### Changed

- The home page greeting now capitalizes your account name. (#337)

### Removed

- The home page no longer shows the health pill or the copyable address pill under the greeting. (#337)

### Fixed

- An app that failed to start now recovers on its own when an update changes how its container is configured, instead of staying stuck until someone retries it by hand. (#340)
- Hermes now reaches the Bloud MCP endpoint directly on the Bloud machine, instead of dialing the public address through the deployment proxy. (#341)

## [v0.2.16] - 2026-12-29

### Added

- The Arr MCP server gains playback details and a read-only Tracearr adapter. (#335)
- Each chat conversation now has its own address, so you can reload, bookmark, or share it. (#331)

### Changed

- Vaultwarden 1.38.0 refuses sign-ins from clients that do not state their version. (#335)
- The Home Assistant, Paperless-ngx, Forgejo, Radicale, Tuwunel, Coder, Prowlarr, Lidarr, Sonarr, and qBittorrent images move to their newest stable releases. (#335)

### Fixed

- The Bloud MCP tools now appear in Hermes chat, so the agent can list and change the instance again. (#336)
- Vaultwarden moves to 1.38.0, which carries two upstream security fixes. (#335)
- Cinny moves to v5.0.3, which carries a crypto library security upgrade. (#335)

## [v0.2.15] - 2026-12-27

### Added

- The chat header now offers a Connect an agent menu with the endpoint, agent bearer, and write switch. (#330)
- The chat sessions pane can search conversations, and it overlays the conversation on a phone. (#330)
- The assistant can list and search the apps available to install. (#328)
- An admin checkbox under Connect an agent lets agents change the instance after approval. (#328)
- The chat page shows reasoning, commentary, and tool cards for each answer, and shows the same cards after you reload the conversation. (#305)
- The chat page shows when the assistant is starting, or when no AI endpoint is set, with a link to Settings. (#305)
- You can rename a chat conversation. (#305)
- Setting up an AI endpoint under Settings now installs Hermes by itself, and the MCP servers for your installed apps are installed with them. (#301)
- A new dashboard experience you can switch to from the account menu, with a compact Home launcher and health card, a full-page catalog, and a top search that finds apps or starts a Chat question. (#261)
- An app sheet that explains what Bloud sets up for an app and shows which apps use it or work with it, with links between connected apps. (#261)
- Settings is now a grouped list with its own pages for the host address and time zone, accounts, AI models, and advanced tools. (#261)
- An Advanced page that lists installed apps and keeps system services behind a toggle, plus dedicated Terminal and searchable Logs pages. (#261)
- AI settings shown as plain-language cards for Chat, speech to text, text to speech, and embeddings. (#261)
- Light and dark screenshots of every screen in the dashboard redesign mock, at phone, tablet, and desktop widths. (#249)
- The README now plays a short demo that installs apps, shows how they connect, and signs in to each app with the same Bloud account. (#227)
- The README now plays a short demo that installs Home Assistant, AFFiNE, their MCP servers, and Hermes, then shows the developer graph and one Bloud sign-in. (#211)
- The README now plays a short demo that installs Home Assistant, AFFiNE, their MCP servers, and Hermes, then shows the developer graph and one Bloud sign-in. (#209)

### Changed

- Tool calls in a reply group into one expandable list with their results and links. (#330)
- Reasoning blocks show a preview, and long conversations offer a Jump to latest button. (#330)
- The chat page fills the window on desktop and phones without scrolling the whole page. (#330)
- An upgrade that removes old chat history now writes the removed message and session counts to the server log. (#321)
- Hermes and these MCP servers no longer appear in the catalog, and you cannot install or remove them by hand. They appear in an Automatic group in the installed list. Clearing the AI endpoint removes them and keeps their data. (#301)
- The new dashboard look is now the default. You can switch back to the classic look from the account menu for this release. (#265)
- Chat has the new look, keeps suggested prompts, and explains when no AI endpoint is set up. (#261)
- A newer push to a branch now stops older CI runs for that branch, so superseded runs no longer spend runner minutes. (#256)
- Documentation now points to the current debt ledger instead of outdated review snapshots. (#173)

### Fixed

- Chat answers keep their spaces, and reasoning is a compact disclosure shown above the answer. (#328)
- The assistant can use the Bloud MCP tools again and asks for approval before it changes an app. (#328)
- Chat session titles and tool cards are easier to read. (#328)
- Automatic image cleanup now removes only old app images, so images you build or pull yourself stay on disk. (#318)
- An update no longer removes Hermes or an MCP app that you installed by hand while no AI endpoint is configured. (#319)
- Removing Home Assistant now completes when Home Assistant is stopped or its stored token is no longer accepted. (#320)
- The upgrade and rollback guides now state the backup and restore steps that a rollback needs. (#322)
- The new look is easier to use on a phone and with a keyboard, with larger tap targets, clearer status labels, and a terminal that does not trap Tab. (#261)
- Removing Home Assistant now finishes after Bloud has minted its companion token. (#211)
- Removing Home Assistant now finishes after Bloud has minted its companion token. (#209)
- The dashboard shows the image download percentage while an app installs on Podman 5. (#193)
- The install script no longer requires the GitHub CLI or a GitHub sign-in. (#105)

## [v0.2.14] - 2026-12-22

### Added

- An agent with your Bloud MCP key can now read your instance: the apps you have installed and their status, your instance settings, your users, and your external apps. The tools are read-only, and no response contains a stored credential. (#71)
- The uninstall dialog now lets you choose whether to delete the app's data or keep it. Keeping the data is the default. (#67)
- Every release artifact now carries a signed build attestation, so you can verify that a download was built by Bloud's official release process. (#72)
- Answers can be copied, and the last answer can be regenerated. (#40)
- The built-in assistant can now use the tools of installed apps that provide them, so you can ask it about your own data. With Navidrome MCP installed, for example, you can ask it to check the connection or search the library. (#39)
- The chat page has a "Connect an agent" panel for administrators. It shows the endpoint address and the access token for connecting your own agent to this instance. (#39)
- A built-in MCP endpoint that lets agents ask this Bloud instance what is installed, what is degraded, and which integrations are wired. Read-only in this version. (#38)
- bloud checks that network backend at install and at every startup, and warns with the fix when the system one has the known bug. (#37)
- A chat assistant in the dashboard. It answers questions about the instance and its apps, reads an app's recent container logs, and keeps sessions you can revisit or delete. (#36)

### Changed

- The app terminal on the developer page now offers user apps only in its picker. (#86)
- The chat page now lays out like the chat apps people already use: a session list tucked behind a header toggle, a centered readable conversation column, lighter message bubbles, and a composer that grows as you type with a send icon and a stop control. (#40)
- Every app in the catalog now installs its newest release; 24 apps moved off outdated versions. (#34)

### Fixed

- The Immich photo tools now see the library in the Immich instance automatically, without a separate key setting. (#87)
- Uninstalling an app now removes everything it created, so no leftover network or stored credential remains behind. (#67)
- If a step of an uninstall fails, Bloud keeps the app listed and retries, instead of leaving it half-removed. (#67)
- An expired or role-less session no longer counts as signed in. (#60)
- Apps that sign in with a public client are now set up correctly, so their sign-in works as intended. (#60)
- Bloud now shuts down cleanly: requests already in flight finish, and the database closes only after the server has stopped, so a restart does not lose work. (#59)
- An app is no longer shown as running if its routes failed to generate; Bloud retries on the next pass instead. (#59)
- The chat no longer scrolls sideways on a phone. (#40)
- The session title appears in the session list as soon as you send your first message, instead of staying blank until the answer arrives. (#39)
- On a phone, the composer stays pinned and visible while the connection panel is open. (#39)
- app containers no longer see random network timeouts while the host reaches the same services fine. The network backend that ships with Debian 13 has a known TCP bug that causes this; bloud now installs a fixed backend when the system one is too old. (#37)

### Security

- Dashboard sign-in is hardened: Bloud now verifies the identity provider's response and protects session cookies when you use HTTPS. (#60)
- The Home Assistant sign-in component updated to a release that fixes two published security advisories. (#34)

## [v0.2.13] - 2026-12-13

### Added

- The agent can search your Immich photo library, create and curate albums, fix photo metadata, and manage people and tags through a new Immich MCP app. (#26)
- Coder, a self-hosted platform for remote development environments, joins the app catalog and signs in with your Bloud account. Building workspaces is not wired up yet. (#32)

### Changed

- The home grid packs tiles upward, so a hole left by a moved or removed tile closes instead of staying open. (#20)
- An app's status change now updates just that tile instead of refreshing the whole grid, so the dashboard stays smooth while apps install, stop, or fail. (#20)

### Fixed

- The arr-mcp app now reaches a healthy state when its MCP server keeps the connection open after answering. The health check no longer stalls, and the app no longer looks broken while it serves. (#27)
- A slow identity provider no longer fails a test run with a false "app not installed" result; the test now waits for the sign-in page and completes the login. (#24)
- Immich no longer crash-loops on a new install: the database image is pinned to a version Immich supports. An Immich install that already updated its database to the new extension version needs a reinstall, because the database cannot downgrade that change. (#22)
- Changing the AI model in Settings now updates the model Hermes uses. (#19)
- Home screen tiles stay where you drop them. Moving a tile no longer snaps back to an old position when the page refreshes its data in the background. (#18)
- Uninstalling an app now removes its saved home screen position. Reinstalling the app places the tile fresh instead of returning it to an old spot. (#18)

## [v0.2.12] - 2026-12-07

### Changed

- Hermes runs on a newer release, so a spoken reply starts as soon as the first part of the answer is ready instead of after the whole answer. (#12)

### Fixed

- Tokens you created in the arr-mcp config page now survive a Bloud update or restart instead of being silently deleted. (#10)

## [v0.2.11] - 2026-12-02

### Changed

- The home screen shows each app as its icon and its name, without a card around it. (#3)
- One Add button on the home screen offers App, Widget, and External app. (#3)
- Bloud is open source. The engine, the app catalog, and the dashboard are published under AGPL-3.0, and the source of every release is in this repository. (#1)

### Fixed

- An app you move on the home screen now stays where you drop it, and the other tiles stay put. (#3)

## [v0.2.10] - 2026-11-10

### Added

- Settings is split into General, Users, and AI pages, each with its own address you can open or share directly. (#23)
- You add each AI server once and then choose which one fills each job: chat, speech to text, text to speech, and embeddings. (#23)
- Bloud reads the model list from an AI server by itself when you save it and when you open the page, so you pick a model from a list instead of typing its name. (#23)
- Hermes can transcribe a spoken message and speak its reply. Point the Speech to text and Text to speech rows in Settings → AI at a server, then turn voice replies on in the chat. (#24)

### Fixed

- An AI server that cannot be reached is still saved, and the page now tells you it could not reach it instead of discarding what you typed. (#23)
- An AI server that does not publish a model list now lets you type the model name. (#23)
- The developer graph no longer shows an AI server that no job uses. (#23)

## [v0.2.9] - 2026-11-09

### Added

- The agent can say what is in your music library, and can monitor an artist or an album for you. (#36)

### Fixed

- An app you stopped now reads Stopped on its tile. It only looked dimmer before, which said nothing. (#38)
- The dashboard stops animating when your device asks for reduced motion. (#38)
- The app catalog is in alphabetical order by the name you read, so Home Assistant and Home Assistant MCP now sit together. (#38)
- The developer graph opens at a readable zoom on every screen width, and you pan it to see the rest. (#38)

## [v0.2.8] - 2026-10-30

### Added

- Forgejo, a self-hosted Git forge, installs from the catalog and signs in with your Bloud account. It needs no separate database. (#35)
- A Bloud administrator is a Forgejo administrator too. You grant admin once, in Bloud. (#35)

### Fixed

- The sign-in page now follows your dark or light setting, and the sign-in button text stays readable in dark mode. (#33)
- The dashboard loads faster and no longer shows a blank page before it appears. (#33)
- The loading placeholder no longer promises the app grid on pages that are not the home page. (#33)
- The page no longer paints the wrong background color for a moment when it opens. (#33)

## [v0.2.7] - 2026-10-28

### Added

- Matrix (Tuwunel) is in the catalog. Bloud runs the chat server, signs it in through Bloud's single sign-on, and registers the account its agent speaks as. (#30)
- Cinny is in the catalog. It is the chat client you read these rooms in, and it opens on the chat server Bloud runs, so you sign in with your Bloud account. Installing it brings the chat server with it. (#31)
- The agent answers a private chat message even when the chat app encrypts it. It used to join the room and stay silent. (#31)
- The agent's chat account is named `bloud bot`, so it does not carry the name the chat server gives every new account. (#31)
- Only the accounts with the Bloud admin grant can give the agent orders in chat. Bloud reads that grant from the identity provider, and a message from anyone else gets no answer. (#30)

### Fixed

- The download installs on the x86_64 machines a home server usually is. The previous build was the wrong architecture, so `apt` refused it.
- The agent can list and change the download indexers through Prowlarr. It reported none, and it could not reach the service. (#29)
- Bloud no longer removes a chat connection you set up by hand when the chat server app is not installed. It deleted the password you typed. (#29)

### Security

- A tool server with no page of its own no longer publishes a sign-in password that nothing can show or use. (#29)

## [v0.2.6] - 2026-10-28

### Added

- Matrix (Tuwunel) is in the catalog. Bloud runs the chat server, signs it in through Bloud's single sign-on, and registers the account its agent speaks as. (#30)
- Cinny is in the catalog. It is the chat client you read these rooms in, and it opens on the chat server Bloud runs, so you sign in with your Bloud account. Installing it brings the chat server with it. (#31)
- The agent answers a private chat message even when the chat app encrypts it. It used to join the room and stay silent. (#31)
- The agent's chat account is named `bloud bot`, so it does not carry the name the chat server gives every new account. (#31)
- Only the accounts with the Bloud admin grant can give the agent orders in chat. Bloud reads that grant from the identity provider, and a message from anyone else gets no answer. (#30)

### Fixed

- The agent can list and change the download indexers through Prowlarr. It reported none, and it could not reach the service. (#29)
- Bloud no longer removes a chat connection you set up by hand when the chat server app is not installed. It deleted the password you typed. (#29)

### Security

- A tool server with no page of its own no longer publishes a sign-in password that nothing can show or use. (#29)

## [v0.2.5] - 2026-10-27

### Added

- Terminus is in the catalog. Bloud creates its first sign-in account and shows you the password. (#28)

### Changed

- The arr MCP tool server is the earlier provider again, so it answers what a household asked for in Seerr and what the Jellyfin library holds, beside Sonarr and Radarr. It no longer reaches Lidarr. (#27)

### Fixed

- A sign-in password that an app says can be shown at any time can now be shown again. It used to disappear after the first time, with no way to get it back for apps that cannot change the password. (#28)
- Terminus now starts instead of restarting in a loop on a rootless container host. (#28)

## [v0.2.4] - 2026-10-23

### Added

- Lidarr joins the catalog. It signs in through Bloud's single sign-on, syncs its indexers through Prowlarr, and shares the downloads and music libraries with the rest of the media stack. (#25)
- Hermes can work with a music library through Lidarr: search for artists and albums, read the release calendar, and add an artist. (#25)
- Each app tile has a menu button for renaming, client access, and removal. (#23)
- A filter button with a category menu in the app catalog, in place of the row of category buttons. (#24)
- `npm run screenshots` refreshes a screenshot of every Bloud screen at every breakpoint into `screenshots/`. (#22)

### Changed

- The tools for the arr stack now come from a different upstream server, so they reach Lidarr. They no longer reach Seerr, Jellyfin, Plex, qBittorrent, Transmission, Bazarr, Whisparr, or Profilarr. (#25)
- The app catalog keeps its search box and filters on screen while you scroll. (#23)
- The app catalog keeps one size while you search, so it no longer jumps around as you type. (#24)
- App cards are wide and short, so the catalog shows about twice as many apps at once. (#24)
- An app's own page opens at the size of its content instead of the full catalog window. (#24)
- A search that matches nothing now names what you searched for and offers a way back. (#24)

### Fixed

- Removing an app now asks for confirmation before it deletes anything. (#23)
- The developer graph is readable on a phone and follows the dark theme. (#23)
- App names in the developer graph are no longer crossed by connection lines. (#23)
- App icons and letter placeholders are readable in dark mode. (#24)
- The search icon sits in the middle of the search box. (#24)

## [v0.2.3] - 2026-10-22

### Fixed

- Immich's machine learning features work. The server now dials the machine learning container Bloud creates, so smart search, facial recognition, and People can load their models. (#17)

## [v0.2.2] - 2026-10-22

### Added

- `./bloud validate --tier pr` runs the whole gate before a pull request: the fast tier, the integration tier, and the e2e legs the change selects.
- `./bloud release check` and `./bloud release publish` build and publish a release from the machine that ran the gate. No pipeline ships a package.
- Every native-oidc app receives the `bloud_role` claim, so an app's own admin flag follows the Bloud account.

### Changed

- A settings save writes the row and asks for a convergence pass. The pass applies the change, so one path runs from a saved setting to a running container.
- Authentik's config resync costs about 2.2s instead of 6s.

### Fixed

- `GET /api/health` fails when the container runtime does not answer, so a missing podman socket is an unhealthy instance rather than an idle one.
- The orchestrator repairs a system container that died, and leaves the others alone.

## [v0.2.1] - 2026-10-18

### Added

- Hindsight's memory API key is revealable from the dashboard, so a client outside Bloud, such as pi with `@luxusai/pi-hindsight`, can use the hosted memory server. (#377)
- An app declares the redirect URIs its own clients use beyond `sso.callbackPath` with `sso.extraCallbackPaths` and `sso.extraRedirectURIs`. (#375)
- A targeted validation is one small file. `node harness/bin/browser.mjs run ./my-check.mjs` signs in, opens the target, prints one line per assertion, and exits nonzero when one failed. (#371)
- The browser harness answers what is installed, how the instance is, and any host-agent API call from the command line: `apps`, `status`, and `api`. (#371)
- Four checks ship with the harness: `app-health`, `dashboard`, `settings-roundtrip`, and `api-smoke`. (#371)

### Changed

- The fast validation tier runs the browser harness typecheck and unit tests, so a broken check contract fails CI instead of the next hand probe. (#371)

### Fixed

- A client credential no longer claims to log every device out when the app cannot end its sessions. (#377)
- The Immich mobile app can sign in with single sign-on. Its redirect URI was never registered with the identity provider, so every mobile sign-in stopped with a redirect URI error. (#375)

## [v0.0.0] - 2026-10-17

### Added

- Add an app from the dashboard, and Bloud sets up its reverse proxy route, single sign-on, and database for it.
- Apps declare what they provide and what they consume in `metadata.yaml`, and Bloud wires the two together: API keys, OIDC clients, and LDAP accounts reach the apps that need them.
- One login covers the catalog through Authentik. An app joins with one of four strategies: `native-oidc`, `ldap`, `forward-auth`, or `none`.
- The instance ships as a Debian package. `./bloud package` builds it, and `install.sh` installs the newest published one and checks it against the published checksum.
- The orchestrator reconciles every installed app on a timer, so the instance makes itself match what you asked for after a crash or a reboot.
