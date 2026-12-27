> Status: draft

# Plan: the Bloud core MCP surface

**Last updated:** 2026-12-26

## Goal

`bloud-mcp` is the only surface for tools about Bloud. The tool table has one
definition, Hermes consumes it, and child apps keep their own tools. No child
tool ever runs behind a Bloud identity.

## Context

- `bloud-mcp` provides an `mcp` contract on the host-agent listener. It serves
  the tools about Bloud behind the published bearer.
- Hermes is the agent runtime. It consumes `bloud-mcp` as the `bloud` namespace
  and consumes child apps through their own `mcp` contracts.
- Child apps each provide their own `mcp` contract. The contract system wires
  them to in-Bloud consumers such as Hermes, with namespacing and graph edges.
- The chat page is a proxy over Hermes. Host-agent keeps no agent loop, no
  chat tools, and no direct MCP client, so the old parallel tool set is gone.

An aggregating gateway inside `bloud-mcp` was considered and rejected. A gateway
that proxies child tools puts child-app capability behind Bloud's identity and
Bloud's bearer. That crosses the concern line: each app owns its own tools, and
cross-app wiring belongs to typed contracts.

## Decision

1. **`bloud-mcp` owns tools about Bloud only.** The wiring picture, installed
   apps, catalog, and container logs. Never a child tool.
2. **One tool table.** `pkg/mcp` defines every `bloud-mcp` tool with its tier
   and effect text. Host-agent registers the tools from it, and Hermes writes its
   approval policy from it.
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
surfaces, and the tool table in `pkg/mcp` stays the single definition of the
Bloud core tools.

## Non-goals

- Child tools inside `bloud-mcp`, now or later.
- An aggregating gateway.
- A rename of `bloud-mcp`.

## Slices

1. Register the core tools under `bloud-mcp`. Tests pin the surface: tool
   names, read-only behavior, bearer gate.
2. Point Hermes at the core surface through the contract system.
3. Decide the external-agent story for child providers (per-provider
   `clientAccess` disclosure) as its own slice.

## Open questions

- Should container logs be part of the external-facing core surface, or stay
  internal because logs can hold secrets?
- Does the core surface grow a read-only settings view later, or stop at state?
