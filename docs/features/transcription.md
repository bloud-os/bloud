# Transcription: the endpoint the instance declares

Some apps turn speech into text and have no opinion about where the model
lives. They call an OpenAI-compatible `/v1/audio/transcriptions` endpoint and
need three things: an address, a key, and optionally a model id.

Bloud holds those as one instance-level setting and hands them to whichever
apps ask. This is the `transcription` contract.

## Why a contract rather than an environment variable

The obvious implementation is a `BLOUD_WHISPER_*` variable forwarded into every
container that wants it. That breaks on three things this repository already
treats as settled:

- **The credential has to live in the secret store.** An env var copied into a
  container spec is visible in `podman inspect` and in every backup of the
  container definition. The contract resolves the key at reconciliation time
  and hands it to the configurator, which decides where it goes.
- **A change has to propagate.** When the operator edits the endpoint, every
  consumer has to be reconfigured. That is what the orchestrator's reset is
  for, and it only knows about things the graph can see. A variable has no
  graph.
- **Not every app wants it.** An app that transcribes declares that; an app
  that does not, does not. A global variable is a global opinion.

## The shape

```yaml
# apps/podly/metadata.yaml
integrations:
  transcription:
    required: false
    requires:
      - apiKey
    compatible:
      - source: setting
```

`source: setting` is the part that makes this different from every other
contract. The provider is not a catalog app: it has no container, no node, and
no graph edge, because the thing that serves it is a row the operator filled in
under Settings → AI. The binding still arrives in
`state.Integrations.Transcription`, with `Installed` meaning "the operator
filled the role in" rather than "a container is running".

The contract is defined once, in
`services/host-agent/internal/catalog/contracts.go`: one secret (`apiKey`) and
one optional value (`model`). A consumer that declares `requires: [apiKey]`
gets the key; one that declares the contract without it gets the address and
nothing else, which is invariant 15's least-privilege rule applied to a
credential a human typed.

## Settings

Settings → AI holds a pool of endpoints and four capability rows. The operator
adds each OpenAI-compatible server once: a base URL (path included, so
`https://api.openai.com/v1` and `https://groq.com/v1` are both written exactly
as an SDK would want them), a display name, and an optional key. Then the
transcription row names which of those servers transcribes, and with which
model.

| Endpoint | What it does |
|---|---|
| `GET /api/settings/ai` | The pool and the four rows, with each key reported as present or absent, never as a value |
| `POST /api/settings/ai/endpoints` | Adds a server, dials its `/models`, then asks for a convergence pass |
| `PUT /api/settings/ai/endpoints/{id}` | Edits one server; an empty `apiKey` leaves the stored key alone |
| `DELETE /api/settings/ai/endpoints/{id}` | Removes a server, its key, and every row that pointed at it |
| `POST /api/settings/ai/discover` | Re-dials one server's `/models` after the operator fixed an address |
| `PUT /api/settings/ai/capabilities/{capability}` | Points one row at a server and model, then asks for a convergence pass |

Discovery is part of the save, so there is no separate "test this" step. A save
that cannot reach the server still stores the endpoint and records why the model
list is empty, because an unreachable server is a fact about the server and not
a reason to refuse what the operator typed. A row whose server reported no
models offers a typed model field instead of an empty picker: `/models` is
optional in the OpenAI-compatible world.

Clearing an endpoint removes the record and its credential together, and clears
every capability row that pointed at it, so a key is never left behind under a
record nothing points at.

Saving is a direct write. The handler parses the endpoint, stores the record and
its credential, and submits an empty `ReconcileIntent`; the pass is what reaches the
apps, because the orchestrator is the single writer of lifecycle state. The stored
value is the canonical form, so a save that only changed capitalisation, a trailing
slash, or whitespace writes the same string and renders the same output, and no
consumer is re-driven for a cosmetic edit.

## What a consumer does with it

The contract promises that whatever answers `Endpoint` transcribes. It does
not promise the app can be told about it, and that is the part each app's
configurator owns.

Podly is the reference consumer, and its case is instructive: the app has no
local model in the image Bloud ships, it accepts a remote endpoint through its
own `PUT /api/config`, and its config API returns the stored key as a preview
of the first four and last four characters. So Bloud cannot ask the app whether
it already holds the key it is about to send. It keeps a digest of what it last
delivered and writes only when that digest changes. See
[`apps/podly/INTEGRATION.md`](../../apps/podly/INTEGRATION.md).

Hermes is the second consumer, and its case is the opposite shape: the app has no
config API, so Bloud writes the two sections into the file the app reads at boot
(`stt:` and `tts:`), and it writes the provider selection beside them because
Hermes would otherwise try its own local Whisper and its free Edge voice. Hermes
also needs a non-empty key on any non-private address, so a capability row with no
key fills the row and leaves the app refusing the turn. See
[`apps/hermes/INTEGRATION.md`](../../apps/hermes/INTEGRATION.md#the-voice-chat-contract-stt-tts).

Two rules fall out of that and apply to any future consumer:

- **No binding means no write, not a reset.** An operator who configured the
  app directly before Bloud had an opinion keeps it. A pass that cleared a
  working configuration because nothing happened to be wired in Bloud would be
  a pass that broke an install.
- **Gate the write on what Bloud applied, not on what the app holds.** The app
  cannot answer the interesting question about a credential it masks, and a
  consumer that re-delivered on every resync would overwrite a human's edit on
  a timer.

## Why this is not the `inference` contract

They look alike: both are OpenAI-compatible, both are operator-declared, both
carry an endpoint and a key. They are separate contracts because an endpoint
that completes text is not an endpoint that transcribes audio. `/v1/chat/
completions` and `/v1/audio/transcriptions` are different surfaces, and a
provider that serves one routinely does not serve the other. A single contract
would mean every consumer of "AI" had to guess which half it was talking to,
which is the same mistake as one contract for "HTTP API".

The `inference` contract also carries model lists and a gateway path because
Bloud can enumerate what a chat provider offers. Transcription keeps its model
as a plain id for the same reason inference's default model does: the server
behind the address has no Bloud-side name translation in front of it.
