# Documentation

The index for everything under `docs/`. [`../AGENTS.md`](../AGENTS.md) points here
rather than enumerating these files, so docs can move without leaving the agent
guide stale.

## Read for...

| Question | Read |
|---|---|
| What Bloud is, and which apps ship | [../README.md](../README.md) (the catalog list and login table are generated from the app metadata) |
| What is planned, and what is deliberately not | [ROADMAP.md](ROADMAP.md) |
| Runtime and release engineering policy | [specs/spec.md](specs/spec.md) |
| Orchestrator/reconciler design | [specs/reconciler-spec.md](specs/reconciler-spec.md) |
| Multi-container app model | [specs/app-spec.md](specs/app-spec.md) |
| Integration contracts: what each one carries, and why it is drawn there | [specs/contracts.md](specs/contracts.md) |
| Component overview + data flows | [architecture/overview.md](architecture/overview.md) |
| Which kind of work a change is, and which subsystem should own it | [architecture/work-colors.md](architecture/work-colors.md) |
| The host-agent HTTP API: routes, auth, and the readiness gate | [architecture/api.md](architecture/api.md) |
| The full app + container graph (generated from the catalog) | [../README.md#the-full-graph](../README.md#the-full-graph) |
| How to add an app | [guides/contributing-apps.md](guides/contributing-apps.md) |
| Run Bloud locally, hot-reload the engine and the dashboard | [guides/dev-loop.md](guides/dev-loop.md) |
| Look at a change you can see: drive the running stack in a browser | [guides/browser-harness.md](guides/browser-harness.md) |
| Which validation to run, and what each tier covers | [guides/validation.md](guides/validation.md) |
| The Playwright browser suite | [guides/e2e.md](guides/e2e.md) |
| Every `./bloud` subcommand | [guides/cli.md](guides/cli.md) |
| How prose is written and checked here | [guides/writing.md](guides/writing.md) |
| Backend debt + repayment plan | [operations/tech-debt.md](operations/tech-debt.md), the per-slice plan [plans/tech-debt-repayment.md](plans/tech-debt-repayment.md), and the closed-item record [operations/archive/tech-debt-history.md](operations/archive/tech-debt-history.md) |
| Build the .deb release package | [operations/packaging.md](operations/packaging.md) |
| Cut a release, and how its notes get written | [operations/releases.md](operations/releases.md) |
| Back up, restore, and update an install | [operations/backup-restore.md](operations/backup-restore.md) |
| Container network calls time out at random; the rootless network backend | [operations/network-backend.md](operations/network-backend.md) |
| How MCP servers work in Bloud | [features/mcp.md](features/mcp.md) |
| How the agent's long-term memory works (the `memory` contract) | [features/memory.md](features/memory.md) |
| Dashboard layout + widgets | [features/dashboard.md](features/dashboard.md) |
| Agent API + multi-port apps (`extraPorts`, the `agentApi` contract) | [features/agent-api.md](features/agent-api.md) |
| Speech-to-text: the instance's transcription endpoint and the `transcription` contract | [features/transcription.md](features/transcription.md) |
| The instance clock: the time zone every container gets | [features/timezone.md](features/timezone.md) |
| How Bloud ships app credentials to clients (declare, reveal, rotate, revoke) | [features/client-credentials.md](features/client-credentials.md) |
| Every dated review of this codebase, oldest first | [reviews/](reviews/) |

## Sections

- **[specs/](specs/)**: authoritative references. The release plan, the reconciler
  spec, the app spec, and the contract reference.
- **[architecture/](architecture/)**: system design: the component overview, the
  data flows, the API surface, and the vocabulary for classifying a change.
- **[guides/](guides/)**: how to do a task: add an app, run the dev loop, validate,
  drive a browser, cut a release of prose.
- **[features/](features/)**: one page per shipped feature, written for the person
  who uses or extends it.
- **[operations/](operations/)**: maintenance and DevOps, including the backend debt
  ledger. Closed debt narratives live in `operations/archive/`.
- **[plans/](plans/)**: designs someone intends to build. Every `plans/*.md` starts
  with `> Status: draft | accepted | in progress | open`. A plan that lands is
  deleted, and its behavior lives in the doc that owns it.
  [ROADMAP.md](ROADMAP.md) is the index.
- **[reviews/](reviews/)**: every dated review of this codebase, oldest first. A
  review is a snapshot of what was true on its date; each one carries a note of what
  has since been repaid. New findings never go in a review: they go in the ledger
  under [operations/](operations/).
