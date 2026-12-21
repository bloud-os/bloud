# Handoff: the chat MCP UI work on `feat/chat-mcp-ui`

**Date written:** 2026-12-20
**Branch:** `feat/chat-mcp-ui`, pushed to `origin` (github.com/bloud-os/bloud). No pull request is open.
**Worktree used:** `/Users/daniel/Projects/bloud-chat-mcp-ui`. This file travels with the branch, so a fresh
clone of the branch carries both the code and this document. Delete this file before you open a pull
request if the maintainer does not want working context in the product repo.

## What the branch does

Four commits on top of `main` (merge commit e2a929be):

1. `d6c658d0` feat(chat): the built-in assistant gets the tools of every installed MCP provider.
   The chat module dials each installed provider over streamable HTTP with the bearer it publishes,
   the way the Hermes configurator does, lists the tools once per turn, and registers each tool as
   an agent tool under a namespaced name. The SSE tool event carries the provider's app identity.
   The transcript renders a chip with the app icon, or a letter avatar when the app ships no icon,
   plus the app display name and the tool name. `bloud-mcp` itself is excluded on purpose: its
   endpoint is host-agent's own listener, and its one tool answers a question the chat's own tools
   already cover. The same commit adds the "Connect an agent" panel on the chat page: the endpoint
   address with a Copy button, and the bearer behind the existing client-credentials reveal surface.
   `bloud-mcp` declares `clientAccess` on its `mcp` offer for that.
2. `cd030b5b` fix(chat): the session picker shows the minted session title as soon as the server
   creates the session, instead of painting blank until the answer lands.
3. `382a2f41` chore(chat): the same fix, split so the event handler stays inside the lint budget.
4. `fd602e1d` fix(chat): the answers to the UX review below. The connection panel body scrolls inside
   its own cap so the composer stays pinned on a phone. The chip shows humanized words with the raw
   tool name in a title attribute, and an outline instead of a fill. The endpoint note says the
   copied address is the loopback form. The bearer disclosure reads as a sentence.

**Provenance note:** commit `fd602e1d` was created by another session on this machine, not by the
session that wrote the three preceding commits. Its diff was verified to be exactly the intended
review fixes, and the fast validation tier passes on top of it. Several `pi` processes were running
on this machine during the work; one of them authored that commit.

## Decisions a maintainer must know about

- **The catalog loader rule changed.** The loader used to refuse a revealable `clientAccess`
  credential on a headless app, because the only reveal control was the tile context menu and a
  headless app draws no tile. arr-mcp shipped that way once. The maintainer approved relaxing it on
  2026-12-20: the chat page now hosts a reveal surface outside any tile, so the invariant moved from
  a loader check to review. The loader comment and `internal/catalog/clientaccess_test.go` record
  the new rule. If you disagree, the change is one block in `loader.go` plus that test.
- **The chat dials providers directly.** It does not go through the orchestrator's contract binders,
  because the chat is the instance itself and has no consumer declaration to honor. It mirrors the
  `mcp` binder's resolution: first published secret of the offer, static or runtime-published path,
  and `http://localhost:<app port>`. A provider that is down or has not published its bearer
  contributes no tools and logs why. One provider never fails the turn.
- **Tool names are `<app>__<tool>`**, sanitized to the function-name charset and capped at 64
  characters, which is the cap OpenAI-compatible endpoints impose. Truncation can only collide
  between two providers whose names share a 64-character prefix.
- **The SSE tool event is additive.** Built-in tools still send `{type, name}`. MCP-sourced tools add
  `app`, `display`, and `tool`. An older client ignores the extra fields.

## What was verified

- `./bloud validate --tier changed` passed 34/34 on the full change set, and `--tier fast` passed
  34/34 on the final tree. Go tests for every package, 520 web tests, svelte-check, and eslint pass.
- New Go tests pin the whole provider path over the wire: discovery, namespacing, a real tool call
  through the SDK client, an unreachable provider, an unpublished binding, and the tool-event shape.
- A live turn ran on the dev VM: the chip, the streaming bubble, and the finished answer were
  photographed in both palettes and at phone width. The built-in chip was photographed too.
- A UX reviewer subagent reviewed ten photographs and returned "OK with notes". Its must-fix finding
  (the open panel pushed the composer below a 390px viewport) is fixed and re-photographed.

## What was not verified

- No real model ever answered a turn. The dev instance has no inference provider, so a throwaway
  canned responder stands in for one. Judge the model-facing text with that in mind.
- Only one MCP tool was ever called: `navidrome-mcp__test_connection`. The 94-tool surface of
  immich-mcp was never sent through a real request, so prompt cost and model behaviour with a large
  tool list are unknown.
- The Copy button feedback state and the admin-only gating of the panel were exercised in code but
  not photographed. The enabled Send state was photographed only in the supplementary pass.
- The tool list is re-dialled on every chat turn. There is no cache. A provider that is up keeps the
  turn fast on loopback; this was observed, not benchmarked.

## State of the dev VM on this machine

The maintainer approved taking the dev VM over on 2026-12-20. Current state:

- The VM `bloud-dev` was reset, then run from this worktree with `./bloud dev`. The first admin is
  `admin` / `password`, created through `POST /api/setup/create-user`.
- Navidrome and Navidrome MCP are installed so a real MCP provider exists for the chat.
- A canned OpenAI-compatible responder runs inside the VM at `127.0.0.1:8099`
  (`/var/tmp/fake-llm.py`, started with the tool name it should call). It is registered under
  Settings, then AI as the endpoint named "canned", and the inference capability points at it.
  Remove it when you want the chat to answer "no AI provider" again.
- The instance holds several chat sessions from the screenshot runs.
- The Lima instance yaml (`~/.lima/bloud-dev/lima.yaml`) carries an extra mount for this worktree.
  The repo's own `dev/lima.yaml` was not changed.
- Sign-in automation notes, learned the hard way: the Authentik password input is a Lit component.
  `fill()` bypasses its state and the form submits an empty password. Click the field, type with the
  keyboard, and press Enter. Use `input[name="password"]:visible`; a hidden duplicate shares the
  name. The theme script reads `localStorage['bloud-theme']` at parse time, so set it with an init
  script before navigation instead of calling `emulateMedia` after load.

## How to continue

```bash
cd /Users/daniel/Projects/bloud-chat-mcp-ui
./bloud dev                          # the stack, http://localhost:8080
./bloud validate --tier changed      # the checks this change triggers
node harness/bin/browser.mjs review bloud   # look at a page you changed
```

The frontend is a static build in this dev loop: there is no vite hot reload. After a web edit, run
`npm run build` in `services/host-agent/web` and restart `./bloud dev`.

The UX review left three findings open, all outside the chat change itself or inside an existing
component: the reveal and rotate buttons stack vertically and a revealed token cannot be hidden
(both are `ClientAccessPanel` behaviour, shared with other apps), the native details triangle does
not match the dashboard chevron iconography, and the sidebar username truncates in dark shots.
The reviewer's verdict was "OK with notes", and the merge blocker was the mobile composer, which is
fixed.

## Suggested next steps

1. Decide whether `fd602e1d`'s provenance matters to you, or squash it into the review-fix commit of
   your choosing.
2. Exercise one real MCP tool call end to end when a real inference provider is available.
3. Consider a cache for the provider tool list if turn latency ever shows it.
4. Open the pull request when you are satisfied. The body needs a `## Changelog` section and a
   `## How this was verified` section, per the repository template.