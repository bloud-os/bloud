> Status: draft

# Plan: the Bloud core MCP surface

**Last updated:** 2026-12-21

## Goal

`bloud-mcp` becomes the only surface for tools about Bloud. Instance tools are
defined once, the chat and `bloud-mcp` share one implementation, and child apps
keep their own tools. No child tool ever runs behind a Bloud identity.

## Context

Today three things hold instance knowledge, and they drift:

- `bloud-mcp` provides an `mcp` contract on the host-agent listener. It serves
  one tool, the wiring picture, behind a bearer.
- The chat module hand-writes three instance tools (installed apps, catalog,
  container logs) and dials each installed provider directly for the rest.
- Child apps each provide their own `mcp` contract. The contract system wires
  them to in-Bloud consumers such as Hermes, with namespacing and graph edges.

The chat is the instance itself, so it never dials `bloud-mcp`. Its tools and
the `bloud-mcp` tool are therefore two parallel hand-written sets that answer
the same questions.

An aggregating gateway inside `bloud-mcp` was considered and rejected. A gateway
that proxies child tools puts child-app capability behind Bloud's identity and
Bloud's bearer. That crosses the concern line: each app owns its own tools, and
cross-app wiring belongs to typed contracts.

## Decision

1. **`bloud-mcp` owns tools about Bloud only.** The wiring picture, installed
   apps, catalog, and container logs. Read-only. Never a child tool.
2. **One implementation.** The instance tools live in one package. The chat
   built-ins and the `bloud-mcp` tools call the same code, so the core surface
   is defined once. The chat still does not dial `bloud-mcp`, because the chat
   is the instance.
3. **Child providers stay where they are.** Each provider exposes its own MCP
   surface with its own bearer. The contract system remains the seam that wires
   them to in-Bloud consumers. An external agent that needs child tools gets a
   per-provider connection, not a Bloud-issued all-access token.
4. **Hermes gets the core surface** through the contract system, as a namespaced
   connection like any other provider. It keeps its per-provider wiring for
   child tools.

## Relationship to the native endpoint plan

[plans/native-mcp-endpoint.md](native-mcp-endpoint.md) is the broader design: a
control plane, per-app target config, and a diagnostic set that spans apps.
This plan is the boundary decision inside it. It fixes what the native endpoint
must not become: a proxy for child-app tools. The child wrappers keep their own
surfaces, and the native endpoint stays the single definition of the Bloud core
tools that the chat and `bloud-mcp` share. Where the two plans touch the same
tool, this plan's read-only scope and shared-implementation decision apply
first; the broader plan's control-plane writes remain a separate later decision.

## Non-goals

- Child tools inside `bloud-mcp`, now or later.
- An aggregating gateway.
- Writes from the core surface. This slice is read-only.
- A rename of `bloud-mcp`.

## Slices

1. Extract the instance tools from the chat module into a shared package and
   rewire the chat to it. No behavior change; the fast tier and the existing
   chat tests pin it.
2. Register the same tools under `bloud-mcp`. Tests pin the surface: tool
   names, read-only behavior, bearer gate.
3. Point Hermes at the core surface through the contract system.
4. Decide the external-agent story for child providers (per-provider
   `clientAccess` disclosure) as its own slice.

## Open questions

- Should container logs be part of the external-facing core surface, or stay
  internal because logs can hold secrets?
- Does the core surface grow a read-only settings view later, or stop at state?