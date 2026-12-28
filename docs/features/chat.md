# Chat

**Status:** Shipped.
**Last updated:** 2026-12-27

The chat page is a thin proxy over the Hermes assistant. Host-agent keeps no
agent loop, no chat tools, no separate MCP client, and no chat store. Hermes owns
sessions, transcripts, runs, tool calls, and approvals. The browser talks only to
host-agent with the session cookie. Host-agent holds the Hermes `apiKey` and
resolves the `agentApi` binding as [agent-api.md](agent-api.md) describes.

## Service states

`GET /api/chat/state` reads the inference setting, the Hermes derived-install
state, the `agentApi` binding, and the cached `/v1/capabilities` response. It
returns one of four states:

| State | Condition | Page behavior |
| --- | --- | --- |
| `needs_ai` | The inference setting does not resolve. | Shows "Set up the AI endpoint in Settings" and links to the AI settings. Hermes is not installed. |
| `starting` | Inference resolves and Hermes is installing, starting, or its binding is not published yet. | Shows "Starting the assistant" with the app status and polls every 2 seconds. |
| `ready` | The binding resolves and Hermes offers every required capability flag. | Shows the sessions, transcript, and composer. |
| `error` | Hermes reports an error or a required capability flag is missing. | Shows the error text and a link to the Hermes logs. |

The required capability flags are `run_events_sse`, `run_approval_response`,
`session_resources`, and `session_chat_streaming`. A missing flag names the
Hermes version. The page polls `starting` and `error` until the state changes.

When the state is `ready` and the conversation is empty, the page shows an empty
state with suggestions for the next prompt. The classic and next views share one
controller, so a session switch keeps the same transcript state in both views.

The next-look page fills the viewport with one slim conversation header. The
header carries the sessions toggle, the current title, the New chat button, and
the Connect an agent menu. The sessions column starts closed, and the browser
remembers its open state in `localStorage`. The column offers chat search, and
each row shows rename and delete controls on hover or keyboard focus. Below the
900px breakpoint the column overlays the card with a scrim. Escape closes it
and returns focus to the toggle.

The transcript follows the bottom of the conversation while the reader stays
near it. A Jump to latest button appears when the reader scrolls away.

## Routes

The browser contract stays on host-agent. Each route maps to a Hermes call:

| Host-agent route | Hermes call |
| --- | --- |
| `GET /api/chat/state` | Reads local state and `GET /v1/capabilities`. |
| `POST /api/chat/turns` | Creates a session with `POST /api/sessions` when the body has no `session_id`, then streams `POST /api/sessions/{id}/chat/stream`. |
| `GET /api/chat/runs/{run_id}` | `GET /v1/runs/{run_id}`. Restores run status and a pending approval after reload. |
| `GET /api/chat/runs/{run_id}/events` | `GET /v1/runs/{run_id}/events` with `Last-Event-ID`. |
| `POST /api/chat/runs/{run_id}/approval` | `POST /v1/runs/{run_id}/approval`. |
| `POST /api/chat/runs/{run_id}/stop` | `POST /v1/runs/{run_id}/stop`. |
| `GET /api/chat/sessions` | `GET /api/sessions`, filtered to `source: api_server`. |
| `POST /api/chat/sessions` | `POST /api/sessions`. |
| `GET /api/chat/sessions/{id}` | `GET /api/sessions/{id}` and `GET /api/sessions/{id}/messages`. |
| `PATCH /api/chat/sessions/{id}` | `PATCH /api/sessions/{id}` for the title. |
| `DELETE /api/chat/sessions/{id}` | `DELETE /api/sessions/{id}`. |

The proxy takes one turn at a time per session. A second `POST /api/chat/turns`
for a session with an active run answers 409. The page has no regenerate control,
because Hermes has no regenerate call.

Each session has its own address, `/chat?session=<session_id>`. The address
opens that session, and a new session writes its id to the address after the
first turn. `/chat` starts an empty conversation. The page saves the active
run id in `sessionStorage` for each session. After a reload it calls
`GET /api/chat/runs/{run_id}`. A run in `waiting_for_approval` returns its
approval card again. A run in `running` reattaches to the event stream with
`Last-Event-ID`.

## Sessions and transcripts

Sessions live in Hermes. The host-agent database stores no chat rows. Migration
20 drops the old `chat_sessions` and `chat_messages` tables and does not
migrate old chats. When a table holds rows, the host-agent logs a warning with
the dropped row counts.

`GET /api/chat/sessions/{id}` converts the Hermes messages into the same blocks
that the live stream emits: user text, assistant text, commentary, reasoning,
tool cards, approval cards, and the recorded approval decision. A reload shows
the same cards as the live turn.

## Event translation

The proxy translates Hermes run events into the chat page's SSE contract. It adds
Bloud identity to tool events: the provider app id, display name, icon URL, bare
tool name, and for `bloud-mcp` the tier and the effect sentence with the arguments
substituted.

| Hermes event | Chat page event | Page content |
| --- | --- | --- |
| `run.started`, `run.queued` | `run_state` | Run status. |
| `assistant.delta`, `message.delta` | `delta` | Streamed answer text. |
| `assistant.commentary`, `message.interim` | `commentary` | Commentary block. |
| `reasoning.available`, `tool.progress` with `_thinking` | `reasoning` | Reasoning block. |
| `tool.started` | `tool_started` | Tool card with identity and preview. |
| `tool.completed` | `tool_completed` | Tool card with duration, error flag, and preview. |
| `tool.failed` | `tool_completed` | Tool card with the error flag. |
| `approval.request` | `approval` | Approval card with choices and identity. |
| `approval.responded` | `approval_answered` | Approval decision line. |
| `run.completed` | `done` | Final output, usage, and status. |
| `run.failed`, `error` | `error` | Error message. |
| `run.cancelled`, `run.interrupted` | `done` | Cancelled flag. |
| `replay.truncated` | `resync` | The page reloads the stored transcript. |

## Tool cards

Consecutive tool calls fold into one tool group. The group heading names the
count and the sum of the tool durations. Each tool call is a compact card with
the provider icon and display name, the tool name, the tier badge for `bloud-mcp`
tools, and its state icon. A running card shows a pulse. A completed card shows a
check mark. A failed card shows `failed`.

A card opens to show its effect sentence from the `pkg/mcp` tool table, with the
target substituted, its command or input, and links to the target app and logs
when the app is installed. A wrapper tool card shows the app identity and the
preview that Hermes sent. A native Hermes tool shows a plain label. The reasoning
summary shows a short preview of its text and a duration when one is present.

Hermes redacts secrets before egress. The proxy passes its previews and
descriptions through. The proxy does not add argument values from its own store.

## Approvals

Every `approval.request` renders one inline card at the tool call that waits. The
card shows the app icon and display name, the plain title, the effect sentence,
and the invocation as Hermes sent it. A command uses a monospace block. Another
invocation is collapsible. The card says that the approval covers only these
arguments. A wrapper card marks the server as untrusted.

The page filters the choices from the event:

- `once` shows as "Allow once".
- `session` shows as "Allow for this chat".
- `deny` shows as "Deny".
- `always` is never offered.
- A `destructive` tool offers only `once` and `deny`.

The first focus lands on Deny. Escape does not answer the request. While the
request waits, the composer shows "Waiting for your approval" and Stop stays
enabled. Stop cancels the run, and the card then shows "Run cancelled".

After an answer, the card collapses to one line: "Approved once", "Approved for
this chat", or "Denied". That line stays in the stored transcript. Cards are keyed
by `request_id`, so a run can show several requests in order.

The operator turns MCP writes on with the checkbox under "Connect an agent" in
the chat header menu. The same menu shows the endpoint address and the agent
bearer controls. When `mcp_write_enabled` is off, the proxy answers `deny` for a
`bloud-mcp` `change` or `destructive` tool. The card says agent changes are off
and points to the checkbox under "Connect an agent". The tool never runs. The
setting is the capability; the card is the consent.

The approval route accepts only a choice that the matching `approval.request`
offered, and it never adds `always`. Hermes enforces the ask rule, so a mode
such as yolo cannot answer it.

## Verification

The browser harness has two checks for the chat page:

- `chat-search` covers the live `needs_ai` and `starting` states, one MCP tool
  card in both color schemes, the stored transcript after reload, and the top
  search handoff.
- `chat-approvals` covers the approval cards, keyboard focus, both answers,
  destructive and capability-off states, and reload while an approval waits in
  both color schemes.

Run `./bloud validate --tier fast` for the Go and web checks.
