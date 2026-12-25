# Roadmap

This is the index of the design plans under [`plans/`](plans/). Each plan is one
file, and it states its own status on the first line.

A plan is a design someone intends to build. It is not a changelog, a backlog, or a
wish list. A plan that lands stops being a plan: the shipped behavior moves to the
doc that owns it (a page under [`features/`](features/), [`specs/`](specs/), or
[`operations/`](operations/)), and the plan file is deleted. The commit history
keeps the reasoning. There is no `plans/archive/` directory, because an archive of
superseded plans is a place where stale documents go unread.

## Status legend

| Status | Meaning |
|---|---|
| draft | The design is written; nothing is built. |
| accepted | The design is agreed and the work is sequenced. |
| in progress | Part of the design is merged. |
| open | A specific question needs an answer before the work can start. |

## Plans

### Delivery and address

| Plan | Status | What it decides |
|---|---|---|
| [plans/apt-repository.md](plans/apt-repository.md) | draft | Ship Bloud as a signed apt repository, so `apt upgrade` updates the engine. |
| [plans/catalog-update-reconciliation.md](plans/catalog-update-reconciliation.md) | in progress | How a new catalog version reaches a running install: delivery, selection, application. Case C is shipped. |
| [plans/tls.md](plans/tls.md) | draft | HTTPS with publicly trusted certificates. |
| [plans/domain-automation.md](plans/domain-automation.md) | draft | Give the instance a domain and a certificate: Traefik inside Bloud, or Nginx Proxy Manager as a catalog app. |
| [plans/storage-roots.md](plans/storage-roots.md) | draft | Move the media library off the system disk, and mount a NAS root without privileges. |

### Extension surface

| Plan | Status | What it decides |
|---|---|---|
| [plans/configurator-executables.md](plans/configurator-executables.md) | draft | Configurators as signed out-of-process executables: the RPC boundary, signing, permissions. A proof of concept works. |
| [plans/native-mcp-endpoint.md](plans/native-mcp-endpoint.md) | draft | A native MCP endpoint: read-only diagnostics, a control plane that mirrors the dashboard, and a per-app target config the reconciler holds. |
| [plans/core-mcp-surface.md](plans/core-mcp-surface.md) | draft | The boundary of the native MCP surface: bloud-mcp owns tools about Bloud only, chat and core share one implementation, child apps keep their own tools, and no aggregating gateway. |
| [plans/app-shell.md](plans/app-shell.md) | draft | A terminal for each app in the dashboard: admin-only, over the streaming exec backend the MCP exec tool shares. |
| [plans/hermes-assistant.md](plans/hermes-assistant.md) | draft | The assistant runs on Hermes: derived installs for Hermes and MCP wrappers, `bloud-mcp` tool tiers and approvals, and a chat proxy over Hermes. |

### Dashboard and install experience

| Plan | Status | What it decides |
|---|---|---|
| [plans/frontend-fsm.md](plans/frontend-fsm.md) | in progress | One frontend store, modeled as state machines. |
| [plans/install-experience.md](plans/install-experience.md) | draft | Show what an install will do before it happens. |

### Calendar and messaging

| Plan | Status | What it decides |
|---|---|---|
| [plans/per-user-calendars.md](plans/per-user-calendars.md) | accepted | A personal calendar for each user, and what the agent then needs. |
| [plans/radicale-calendar-aggregation.md](plans/radicale-calendar-aggregation.md) | draft | One CalDAV endpoint that aggregates the calendars the apps publish. |
| [plans/matrix.md](plans/matrix.md) | in progress | A Matrix homeserver Bloud runs, and the bot it publishes. The homeserver is built. |
| [plans/immich-config-ownership.md](plans/immich-config-ownership.md) | open | Who owns Immich's config, now that its file locks the admin UI. |

### Integration graph and conformance

| Plan | Status | What it decides |
|---|---|---|
| [plans/edge-revisions.md](plans/edge-revisions.md) | draft | Keep a desired and applied revision for each integration edge, and add the gate that skips a clean edge. |
| [plans/edge-status.md](plans/edge-status.md) | draft | Give each integration edge a state and an age stamp on the developer graph. |
| [plans/resync-verification.md](plans/resync-verification.md) | draft | Make the no-op resync a read, and report the read-backs the catalog already does. |
| [plans/contract-conformance.md](plans/contract-conformance.md) | draft | Pin each configurator's output, gate conformance over the catalog, and defer contract versions. |

### Engineering health

| Plan | Status | What it decides |
|---|---|---|
| [plans/tech-debt-repayment.md](plans/tech-debt-repayment.md) | in progress | The per-slice plan for the items in [operations/tech-debt.md](operations/tech-debt.md). |
| [plans/ci-flakiness-reduction.md](plans/ci-flakiness-reduction.md) | draft | The measured root causes behind red runs, and the fix order. |

## What is not on the roadmap

Some ideas were built and then removed, and some were never scheduled. Bloud does
not plan them, and a pull request that assumes one of them exists will be closed:

- **Multi-instance trust and sharing.** Bloud is one instance for one household.
  There is no plan for sharing an app with another instance.
- **A hosted or fleet control plane.** Nothing coordinates a fleet of Bloud
  installs, and no Bloud service sits between an install and the internet.
- **A mobile app.** The dashboard is a web page and works in a phone browser.
