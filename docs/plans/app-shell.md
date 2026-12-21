> Status: draft

# Plan: a shell for each app

**Last updated:** 2026-12-20

## Why

An operator who debugs an app has two paths today, and neither fits. `./bloud
attach` opens a shell on the whole machine: a dev tool that reaches the host,
not the app. Reaching a container by hand means knowing the container name and
running `podman exec` on the host. The dashboard has no terminal at all.

This plan adds a terminal for each app in the dashboard. The admin opens the
app, gets a shell inside its container, and debugs what the app sees. The
[MCP exec tool](native-mcp-endpoint.md) is the agent-side sibling: one
command, no session. Both halves share one backend, because one path stays
one path.

## One backend, two surfaces

The container runtime today runs one-shot commands: `Runtime.Exec` returns an
error, and the health check uses it. An interactive session needs more: a
streaming exec method that carries stdin, stdout, and a resize event, and
ends when the command ends or the session closes.

The runtime interface gains that method. The MCP exec tool calls it for one
command and returns the output. The dashboard bridges it to the browser over
a WebSocket. One method, two clients, and the audit story stays consistent
because both go through the same door.

## The route and the gate

The shell is a route on the host-agent listener, under the admin tier that
already guards settings, the AI routes, and client-credential reveal
(`adminMiddlewareFn`, `user.IsAdmin()`). A non-admin gets a 403 and nothing
else.

The route sits on the dashboard origin, so it is as reachable as the
dashboard itself, and a public install exposes it to the internet. The admin
gate is the protection. The plan states this limit instead of inventing a
second network boundary. Traefik passes WebSocket upgrades, so the browser
connects on the origin it already has.

## The session

A session is one WebSocket, one exec, one container. The rules:

- Only managed app containers are targets. The handler resolves the container
  from the app name, `apps-<name>` or `apps-<name>-<component>` (invariant
  12), so the caller cannot name an arbitrary container. System containers,
  Traefik and Authentik included, are allowed under the same admin gate.
- A container that is not running is refused with a clear message. The
  handler does not start it: starting a container is an orchestrator job
  (invariant 1).
- A cap on concurrent sessions per instance, and an idle timeout that closes
  a session with no traffic. A leaked terminal holds an exec attach on the
  runtime forever otherwise. The numbers start small and get tuned from real
  use.

## Audit

The session manager writes an activity event at session start and end: the
app, the user, and the duration. It does not record the command stream. A
full transcript would store every secret that passed through the session, and
an operator who wants a transcript runs one. The plan states this limit
instead of implying command-level audit. The MCP exec tool logs its command;
that decision lives in the MCP plan.

## Drift

A shell can change what the container holds, and the reconciler repairs it:
the resync (invariant 2) and drift repair reset the node on the next pass.
That is the system working, not a bug. The terminal carries a line that says
so, so an operator does not read the repair as a failure.

## Build order

1. **The runtime method.** The streaming exec method on the container
   runtime, with a fake for tests. Unit tests cover start, stream, resize,
   and close. This unblocks both surfaces.
2. **The session manager.** The WebSocket handler under the admin tier, the
   session cap, the idle timeout, and the activity events. Tested with a
   fake runtime.
3. **The terminal.** A terminal panel in the dashboard, an admin-only view,
   built on xterm.js, a new npm dependency for `web/`. The panel can be
   built against a fake runtime while the handler lands.
4. **The live check.** A harness check that opens the terminal on a running
   app and runs one command. A change a person can see is not done until it
   is looked at in the browser.

## Open questions

1. **Where the terminal lives.** The app's page or the developer page. The
   app page is the natural home; the developer page is where the status
   snapshot lives. Decide when the frontend work starts.
2. **The session numbers.** The concurrency cap and the idle timeout start
   small and get tuned from real use.
3. **A host shell.** This plan covers app containers. A shell on the host
   itself is a bigger question with a bigger blast radius, and it is not
   proposed here.

## Related

- [plans/native-mcp-endpoint.md](native-mcp-endpoint.md): the exec tool and
  the write posture the tool sits in.
