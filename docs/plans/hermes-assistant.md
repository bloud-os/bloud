> Status: draft

# Plan: the Bloud assistant, powered by Hermes

**Last updated:** 2026-12-25

## Goal

Bloud has one agent runtime, one tool surface, and one chat page.

- The chat page talks to Hermes. Host-agent keeps no agent loop and no chat store.
- `bloud-mcp` is the one MCP surface about this instance. Hermes consumes it.
- MCP wrappers are derived installs. They do not appear in the catalog.
- An operator who sets up the AI endpoint gets Hermes. An installed app that has agent tools gets its wrapper while an inference endpoint resolves.
- Every state change that the assistant starts asks a person for approval. The approval appears in the chat page.

This plan replaces the chat half of [plans/core-mcp-surface.md](core-mcp-surface.md) and changes the write posture of [plans/native-mcp-endpoint.md](native-mcp-endpoint.md).

## Decisions

| # | Decision |
|---|---|
| 1 | Configured inference installs Hermes. A target app that has agent tools installs its MCP wrapper. Both are derived installs. |
| 2 | The chat page is a thin proxy over Hermes' agent API. The host-agent agent loop, the chat tools, the chat store, and the direct MCP dialing are deleted. |
| 3 | Hermes consumes `bloud-mcp`. Host-agent wire only. |
| 4 | Every `bloud-mcp` tool declares a tier in one table: `read`, `change`, or `destructive`. That table sets the MCP annotations, the Hermes approval policy, and the approval card text. |
| 5 | The `confirm` argument on destructive tools is removed. A model cannot consent to its own action. A person approves the call in the chat page. |
| 6 | MCP wrapper servers are `trust: untrusted` in Hermes. Every wrapper tool call asks for approval the first time that tool is used in a chat. |
| 7 | The chat page renders every approval Hermes raises, including terminal commands and wrapper tools. |

## Today

The code has three parallel paths that this plan merges:

- **Chat.** `services/host-agent/internal/api/chat_module.go` runs an agent loop over the inference endpoint. It has its own Go tools for instance state, its own MCP client in `chat_mcp.go`, its own SSE event schema, and its own `chat_sessions` and `chat_messages` rows in the store.
- **Hermes wiring.** `apps/hermes/metadata.yaml` declares `integrations.mcp.compatible` with the wrappers and Penpot. `bloud-mcp` is not on the list. The Hermes configurator writes `mcp_servers` from those bindings and nothing else.
- **Bloud MCP.** `services/host-agent/internal/api/mcp_module.go` and its sibling files register 19 tools on host-agent's listener: 9 read, 7 change, and 3 destructive. Write tools refuse until `mcp_write_enabled` is on. Destructive tools also require a `confirm` argument equal to the target.
- **Wrappers.** `affine-mcp`, `arr-mcp`, `dav-mcp`, `ha-mcp`, `immich-mcp`, and `navidrome-mcp` are headless catalog apps. A person installs each one by hand. The dependency graph runs from consumer to provider only, so installing Immich installs nothing else.

The pinned Hermes image in `apps/hermes/metadata.yaml` is `docker.io/nousresearch/hermes-agent:v0.23.6`. It already serves every endpoint this plan uses:

- `POST /v1/runs`, `GET /v1/runs/{run_id}`, `GET /v1/runs/{run_id}/events`
- `POST /v1/runs/{run_id}/approval`, `/stop`, `/steer`
- `GET/POST/PATCH/DELETE /api/sessions`, `/messages`, `/fork`, `/chat/stream`
- `GET /v1/capabilities`

The proxy reads `/v1/capabilities` at startup. It requires `run_events_sse`, `run_approval_response`, and `session_resources`. A missing flag is an error that names the Hermes version, not a silent fallback.

## Architecture

```
browser ──session cookie──▶ host-agent (/api/chat/*)
                               │  agentApi binding: endpoint + apiKey
                               ▼
                            Hermes (/v1/runs, /api/sessions)
                               │
             ┌─────────────────┼──────────────────────┐
             ▼                 ▼                      ▼
        bloud-mcp        immich-mcp ...          terminal, memory,
        (host-agent)     (wrappers)              workspace tools
             ▲
    tools, tiers, approvals.tools policy
```

- The browser never holds the Hermes `apiKey` and never dials Hermes. Host-agent resolves the `agentApi` contract binding the same way `hermes-webui` does: the routed origin, the model name, and the published key.
- Host-agent translates Hermes run events into the chat page's SSE contract and adds Bloud identity to each event: the app icon, the display name, the tool tier, and the effect text. The browser has no MCP knowledge.
- The orchestrator computes which apps are installed from declared state. Hermes and the wrappers are derived installs. No handler writes lifecycle state.

## 1. The `bloud-mcp` tool model

### Tier table

Every registered tool has one entry: name, tier, and an effect phrase with placeholders for the target.

| Tier | Tools |
|---|---|
| `read` | `bloud_wiring`, `bloud_app_logs`, `bloud_list_apps`, `bloud_app_status`, `bloud_get_settings`, `bloud_list_users`, `bloud_list_external_apps`, `bloud_get_app_config_schema`, `bloud_get_app_config` |
| `change` | `bloud_install_app`, `bloud_rename_app`, `bloud_refresh_catalog`, `bloud_set_app_config`, `bloud_set_setting`, `bloud_create_user`, `bloud_add_external_app` |
| `destructive` | `bloud_uninstall_app`, `bloud_delete_user`, `bloud_app_exec` |

An example entry:

```go
{
    Name:    "bloud_uninstall_app",
    Tier:    TierDestructive,
    Effect:  "Removes {{app}} and its containers. Its data stays on disk.",
    EffectClearData: "Removes {{app}} and deletes its data.",
}
```

The table lives in `pkg/` because two modules read it and invariant 14 forbids `apps/` from importing host-agent. One package holds the entries. Host-agent registers the MCP tools from it. `apps/hermes` writes the approval policy from it. A test fails if the registered tools and the table differ in either direction.

### One table, three outputs

1. **MCP tool annotations.** `read` sets `readOnlyHint: true`. `destructive` sets `readOnlyHint: false` and `destructiveHint: true`. `change` sets `readOnlyHint: false` and `destructiveHint: false`. The hints are explicit because the MCP default for `destructiveHint` is true.
2. **Hermes approval policy.** The Hermes configurator writes one `approvals.tools` rule for every `change` and `destructive` tool:

   ```yaml
   approvals:
     tools:
       mcp__bloud__bloud_install_app: ask
       mcp__bloud__bloud_uninstall_app: ask
       mcp__bloud__bloud_app_exec: ask
   ```

   Hermes enforces `ask` with `require_human`. Yolo mode, `approvals.mode: off`, and unattended approve modes do not answer it. Only a person answers, or the call blocks. A grant binds to a digest of the exact arguments, so an approval for `bloud_uninstall_app{app: immich}` never covers another app. `approvals.tools` is the global policy and also covers MCP tools with the `mcp__<server>__<tool>` name.

   The configurator merges its keys and preserves every operator rule. When it removes a key, it removes only a key from the table, never an operator entry that names the same tool.

3. **Approval card text.** The proxy reads the same entry to turn `bloud_uninstall_app` with `{"app": "immich"}` into "Uninstall Immich" and the effect sentence. The live and stored transcripts use the same text.

### Wrapper trust

Bloud writes `trust: untrusted` on every wrapper and third-party MCP server entry in Hermes `mcp_servers`, except `bloud-mcp`. On an untrusted server, Hermes asks approval for every tool call before it runs and ignores the server's own `readOnlyHint`. A session grant covers one tool for the rest of the chat; it never covers the other tools of that server. This is the fail-closed default for servers Bloud does not control.

`bloud-mcp` stays `trust: full`. Its read tools do not ask. Its change and destructive tools ask through `approvals.tools`.

### Capability and consent are separate

- **Capability** is `mcp_write_enabled`. An external agent that holds the bearer and has no approval surface cannot change the instance while this is off.
- **Consent** is the approval surface. Hermes asks; the person answers.

The AI setup flow offers one choice: "Allow the assistant to change this instance. Each change asks for approval first." The flow sets `mcp_write_enabled` when the operator accepts, and the default is on. With the setting off, the chat proxy answers an approval for a `bloud-mcp` change or destructive tool with `deny`, and the card shows the reason with a link to the setting. The tool never runs.

### Removed

- The `confirm` argument and `requireConfirmation`. The input schemas of `bloud_uninstall_app`, `bloud_delete_user`, and `bloud_app_exec` lose the field. The tool descriptions no longer mention it.
- The write-gate error stays, because the setting stays.

The activity-event audit stays: each call records the tool name and the target, and `bloud_app_exec` records the command.

## 2. Hermes consumes `bloud-mcp`

### Wiring

- Add `bloud-mcp` to `integrations.mcp.compatible` in `apps/hermes/metadata.yaml`.
- `bloud-mcp` is a zero-container app. It publishes no port, so `providerRef` leaves `BaseURL` and `LocalURL` empty and the Hermes entry is skipped. The resolver must give a zero-container provider the agent listener address. The rule: `LocalURL` is `http://localhost:<BLOUD_PORT>`, which Hermes reaches because it runs on `network: host`. `BaseURL` is the host-gateway form for a bridge-network consumer, with the same `extra_hosts` pin the other routed addresses use.
- The bearer is the existing `httpToken` secret of `bloud-mcp`. The Hermes configurator already writes any `mcp` binding as an `url` and an `Authorization: Bearer` header. The `serverName` from metadata is `bloud`, so the tools appear as `mcp__bloud__bloud_uninstall_app`.

### Test

The Hermes config test asserts the `mcp_servers.bloud` entry with the resolved URL and the bearer header. A resolver test pins the zero-container address rule for a host-network consumer.

## 3. Derived installs

### Declaration

Two metadata fields on an app:

| Field | Meaning |
|---|---|
| `agentRuntime: true` | The app is installed while the inference setting resolves. |
| `agentToolsFor: [catalog ids]` | The app is installed while the inference setting resolves and any named app is installed. |

Assignments:

| App | Field |
|---|---|
| `hermes` | `agentRuntime: true` |
| `immich-mcp` | `agentToolsFor: [immich]` |
| `affine-mcp` | `agentToolsFor: [affine]` |
| `dav-mcp` | `agentToolsFor: [radicale]` |
| `ha-mcp` | `agentToolsFor: [homeassistant]` |
| `navidrome-mcp` | `agentToolsFor: [navidrome]` |
| `arr-mcp` | `agentToolsFor: [seerr, sonarr, radarr, lidarr, prowlarr, jellyfin]` |

`bloud-mcp` has neither field. It stays a system app and is always installed. `penpot` provides `mcp` itself, so it needs no derived wrapper.

The loader rejects an empty `agentToolsFor` list and an ID that is not in the catalog.

### The inference condition

"Configured inference" is the same question the `inference` contract binder answers for Hermes. One resolver function answers both: the inference selection names an endpoint, the endpoint exists in the external app pool, and the endpoint has a model source. The derived-install pass calls that function. The trigger and the binding cannot disagree.

### Lifecycle

- **Desired set.** Each converge pass computes the desired derived set from the catalog, the installed rows, and the inference condition.
- **Install.** A missing derived app becomes a normal install intent. The recorded row carries a derived flag. The graph ordering already holds: Hermes depends on its `mcp` providers, and each wrapper depends on its target app through its integration contracts.
- **Uninstall.** When the condition becomes false, the pass submits the uninstall intent with keep-data. Hermes' memory, sessions, and workspace stay on disk. A wrapper's config stays on disk. Data returns when the condition becomes true again.
- **Adoption.** A manual install from before this change becomes a derived install on the first pass.
- **Refusal.** The install and uninstall API routes, the CLI, and the MCP tools refuse a derived app with a message that names the condition. The dashboard hides the install and uninstall controls for it.
- **Visibility.** The catalog listing and search hide apps with `agentRuntime` or `agentToolsFor`. The installed list shows them in an "Automatic" group with their state and why they are installed. The developer graph keeps showing them.

### Provider MCP tool names

The Hermes configurator already writes one `mcp_servers` entry per installed provider. With this plan it also writes `trust: untrusted` for each one except `bloud-mcp`.

## 4. The chat proxy

### Routes

Host-agent keeps the browser contract and removes the agent loop.

| Route | Hermes call |
|---|---|
| `GET /api/chat/state` | none. Reads the inference condition, the Hermes derived-install state, the `agentApi` binding, and the cached `/v1/capabilities` map. |
| `POST /api/chat/turns` | creates a session with `POST /api/sessions` when the body has no `session_id`, then streams `POST /api/sessions/{id}/chat/stream` with `{"message": message}` as enriched SSE. A retried turn with the same `Idempotency-Key` attaches to the stored frames. |
| `GET /api/chat/runs/{run_id}/events` | reattaches to `GET /v1/runs/{run_id}/events` with `Last-Event-ID`. |
| `GET /api/chat/runs/{run_id}` | `GET /v1/runs/{run_id}`. Used after a page reload to learn the run status and any pending approval. |
| `POST /api/chat/runs/{run_id}/approval` | `POST /v1/runs/{run_id}/approval` with `{"request_id": id, "choice": choice}`. |
| `POST /api/chat/runs/{run_id}/stop` | `POST /v1/runs/{run_id}/stop`. |
| `GET /api/chat/sessions` | `GET /api/sessions`, filtered to `source: api_server`. |
| `POST /api/chat/sessions` | `POST /api/sessions`. |
| `GET /api/chat/sessions/{id}` | `GET /api/sessions/{id}` and `/messages`. |
| `PATCH /api/chat/sessions/{id}` | `PATCH /api/sessions/{id}` for the title. |
| `DELETE /api/chat/sessions/{id}` | `DELETE /api/sessions/{id}`. |

The routed origin forwards the `/v1` prefix only. The proxy sends `/api/*` calls
to the gateway loopback listener (`127.0.0.1:8642`), which serves the whole
agent API.

`GET /api/chat/state` answers one of four states:

| State | Condition | Page behavior |
|---|---|---|
| `needs_ai` | inference does not resolve | Empty state: "Set up the AI endpoint in Settings" with a link. Hermes is not installed. |
| `starting` | inference resolves and Hermes is installing, starting, or the binding is not published yet | "Starting the assistant" with the app status. The page polls this route. |
| `ready` | the binding resolves and Hermes answers the required capability flags | The chat page works. |
| `error` | Hermes reports an error, or a required capability flag is missing | The error text and a link to the app's logs. |

Other rules:

- The proxy takes one turn at a time per session. A second `POST /api/chat/turns` for a session with an active run returns 409. Hermes queues one run per session the same way.
- Regenerate is removed in this version. Hermes has no regenerate call. Fork and resend is a later slice.
- The approval route accepts only a choice that the matching `approval.request` event offered. It never adds `always`.

### Event enrichment

Hermes run events arrive with an event name, `run_id`, `seq`, `timestamp`, and event fields. The proxy translates them into the chat page's SSE contract:

| Hermes event | Chat page event | Fields the page uses |
|---|---|---|
| `run.started`, `run.queued` | `run_state` | status |
| `assistant.delta`, `message.delta` | `delta` | text, message id |
| `assistant.commentary`, `message.interim` | `commentary` | text |
| `reasoning.available`, `tool.progress` with `tool_name: _thinking` | `reasoning` | text |
| `tool.started` | `tool_started` | tool_call_id, tool name, preview |
| `tool.completed` | `tool_completed` | tool_call_id, duration, error flag, preview |
| `tool.failed` | `tool_completed` | error flag |
| `approval.request` | `approval` | request_id, description, command, effect, choices, tool identity |
| `approval.responded` | `approval_answered` | request_id, choice |
| `run.completed` | `done` | output, usage, status |
| `run.failed`, `error` | `error` | message |
| `run.cancelled`, `run.interrupted` | `done` | cancelled flag |
| `replay.truncated` | `resync` | the page reloads the stored transcript |

The pinned `approval.request` event carries no tool name and no arguments. The
proxy takes the tool identity from the `tool.started` event of the same run.
The `run.completed` event carries the stored messages. The proxy reads their
reasoning text and sends the full text after a truncated preview.

Tool identity is added for every `tool_*` and `approval` event:

- A tool name of the form `mcp__<server>__<tool>` maps `<server>` to the provider app through the catalog. The event gains the app ID, the display name, the icon reference, and the bare tool name. The page shows the app icon and "Immich: search photos".
- For `server` equal to `bloud`, the event also gains the tier and the effect sentence from the tool table, with the arguments substituted. `bloud_app_exec` also gains its command.
- A Hermes native tool (terminal, file, memory) has no app. The page shows a plain label.

The proxy passes Hermes previews and descriptions as they arrive. Hermes redacts secrets before egress. The proxy does not add argument values from its own store.

### Sessions and transcripts

- Sessions live in Hermes. Host-agent stores no transcript, and the session list comes from Hermes filtered to `source: api_server`.
- `GET /api/chat/sessions/{id}` converts `/messages` into the same blocks the live stream produces: user text, assistant text, commentary, reasoning, tool cards, approvals, and the recorded decision. A reload shows the same cards as the live turn.
- An approval card shows the decision next to the tool call after the run resolves.
- Legacy `chat_sessions` and `chat_messages` data is dropped in a schema migration. Old chats are not migrated. The chat tables and `store/chat.go` are deleted.

### Deleted code

- `services/host-agent/internal/agent` (the loop and tool types).
- `internal/api/chat_module.go` tool definitions and streaming loop.
- `internal/api/chat_mcp.go` (the MCP client and tool namespacing).
- `internal/store/chat.go` and the chat tables.
- The chat regenerate handler and its UI.

## 5. Approval UX

### The card

- **Placement.** Inline in the transcript at the tool call that waits. The run status is `waiting_for_approval` while it is open.
- **Header.** App icon and display name of the tool's server, or the Bloud icon for `bloud-mcp`. Plain title: "Uninstall Immich", "Run a command inside Immich", "Immich wants to run search photos". A tier badge for Bloud tools: Change or Destructive. Wrapper prompts say the server is untrusted.
- **Body.** The effect sentence, the invocation as Hermes sent it (redacted, collapsible, monospace for commands), and the rule that the approval covers only these arguments.
- **Choices.** From the event's `choices`, filtered:
  - `once` shows as "Allow once".
  - `session` shows as "Allow for this chat".
  - `deny` shows as "Deny".
  - `always` is never offered in the Bloud chat.
  - A destructive tier tool offers only once and deny.
- **While pending.** The composer shows "Waiting for your approval". Stop stays enabled and cancels the run; the card then shows the run as cancelled.
- **Answering.** The page posts the choice, shows a busy state, and waits for `approval_answered`. The card then collapses to one line: "Approved once", "Approved for this chat", or "Denied". That line stays in the stored transcript.
- **Several requests.** Cards are keyed by `request_id`. A run may raise another request after the first resolves. The page does not drop a request it already showed.
- **Reload.** The page stores the active `run_id` per session in `sessionStorage`. On reload it calls `GET /api/chat/runs/{run_id}`. A run in `waiting_for_approval` carries its approval event on the status, so the card returns. A run in `running` reattaches to the event stream with `Last-Event-ID`.
- **Capability off.** When `mcp_write_enabled` is off, an approval request for a `bloud-mcp` change or destructive tool is answered `deny` by the proxy. The card shows "Agent changes are off" and a link to Settings.
- **Default focus and keyboard.** Focus moves to the card and lands on Deny. The two other buttons are focusable. Escape closes nothing and does not answer the request.

### Copy examples

The tool table supplies the text. The proxy substitutes the target.

| Call | Title | Effect |
|---|---|---|
| `bloud_uninstall_app{app: immich}` | Uninstall Immich | Removes Immich and its containers. Its data stays on disk. |
| `bloud_uninstall_app{app: immich, clearData: true}` | Uninstall Immich and delete its data | Removes Immich and deletes its data. |
| `bloud_install_app{app: immich}` | Install Immich | Installs Immich and the apps it requires. |
| `bloud_delete_user{username: alice}` | Delete user alice | Deletes the user account. |
| `bloud_app_exec{app: immich, command: ...}` | Run a command inside Immich | Runs a command in the app container. |

### Generic approvals

The same card renders every `approval.request` Hermes raises:

- A terminal command approval uses the `command` field in a monospace block.
- A wrapper trust prompt shows the server name and tool.
- An MCP consent form prompt shows its description.
- An approval for an ordinary write shows its description and effect.

The Bloud layer adds identity and wording. It does not add a second approval system.

## 6. Slices

| # | Slice | Result |
|---|---|---|
| 1 | Tool model | The table in `pkg/`, registration from the table, explicit annotations, `confirm` removed. The MCP surface stays the same shape. |
| 2 | Hermes config | `bloud-mcp` in Hermes `mcp.compatible`, zero-container address in the resolver, `approvals.tools` rules from the table, `trust: untrusted` on wrapper entries. Operator rules are preserved. |
| 3 | Derived installs | Metadata fields, loader validation, the converge pass, the derived flag, catalog hiding, route and CLI refusals, the "Automatic" group in the installed list. |
| 4 | Chat proxy and read path | Route proxy, state endpoint, sessions, transcript conversion, event enrichment, tool cards, reasoning and commentary blocks. The chat page reads through the proxy. |
| 5 | Approvals | Approval events, the card, the answer route, stop, reload recovery, the capability-off path. |
| 6 | Switch-over and deletion | Remove the old agent loop, chat tools, chat MCP client, chat store, regenerate, and chat tables. Update `docs/features/mcp.md`, add a chat feature page, regenerate the OpenAPI document, and retire the superseded plan text. |

Each slice runs the fast tier. Slices 4, 5, and 6 need the live stack and the browser harness: the chat page in both color schemes, the empty states, a turn with a tool card, and an approval answered both ways.

## 7. Testing and verification

- **Unit.** Table versus registered tools; annotation per tier; Hermes `approvals.tools` merge and prune with operator entries present; the inference condition equals the inference binding decision; the derived desired set for each combination of installed target, runtime, and condition; event translation for each Hermes event; transcript conversion; choice filtering per tier; zero-container address resolution.
- **Contract.** A test reads the pinned Hermes capability list and asserts the event names and endpoints the proxy requires. A Hermes image change that drops one fails the build with a clear message.
- **Integration.** Install Hermes through the API with an inference endpoint configured, and assert that the derived pass installs Hermes and the wrappers for the installed targets. Assert that clearing the endpoint removes them and keeps the data.
- **Browser.** Use the harness on a running stack: the `needs_ai` page, the `starting` page, a read-only turn with an MCP tool card, a write turn that shows the approval card, both answers, the stored transcript after reload, and the capability-off card.

## 8. Non-goals

- Per-user chat sessions, per-user agent identity, or a per-user approval grant.
- Migration of old chat history.
- A model picker in the chat page. The inference setting chooses the model.
- Media and image rendering in the chat (see open questions).
- Regenerate, steer, and session fork in the first version.
- A per-app "do not give the agent tools" switch. Derived apps follow the condition; removing a target app or clearing inference removes its wrapper.
- Child tools inside `bloud-mcp`, an aggregating gateway, or a second MCP namespace for Bloud.

## 9. Open questions

- **Media.** Hermes responses can name images and other media. The v1 page renders text and the preview string. Rendering media needs an authenticated host-agent route over Hermes' resources. Confirm the endpoint and the file boundary before the first version.
- **Clarify requests.** Hermes has a clarify tool and a `POST /v1/runs/{run_id}/clarify` route. A run that asks a question waits for an answer. Either the first version renders clarify questions as a card, or Bloud hides the clarify tool in the Hermes config. Decide before slice 5.
- **Wrapper prompt volume.** `trust: untrusted` asks once per tool per chat. If that reads as too heavy on a common chat, the fix belongs inside the wrapper contract: wrappers can declare their dangerous tools, and Bloud writes rules for those only. That is a later change.
- **Pinned image.** The event names and fields in this plan come from the pinned v0.23.6 source. The contract test pins them to the image tag.
