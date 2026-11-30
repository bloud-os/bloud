# Work colors

> Status: accepted, and shipped. The settings example is implemented: the five
> settings values are direct writes, and a pass is the only thing that applies
> them.

Bloud runs more than one kind of work in one binary. Most architecture arguments
in this repository are really arguments about which kind a piece of work is. This
doc names the kinds, gives the test that separates them, and records the rules
that follow.

The name comes from graph coloring in compilers: adjacent things must not share a
value, and a wrong assignment does not crash. It smears. Two kinds of work get
welded together, and the result inherits the worst habits of both.

## The test

Ask these in order. The first two decide most cases on their own.

| # | Question | Why it discriminates |
|---|---|---|
| 1 | Is there a desired state to converge to? | Convergence asks "does reality match intent". Work with no intent has nothing to converge toward. |
| 2 | What is the correctness oracle? | Convergence can answer "are we done". Work with no oracle can never answer it, so it must not borrow the machinery that assumes it. |
| 3 | What triggers it? | An intent, a request, a save, a timer, or an outside clock. |
| 4 | What does failure mean? | Terminal and loud, or expected and retried per source. |
| 5 | What does slow mean? | A bug worth a watchdog, or normal load. |
| 6 | Does it grow? | Bounded by the catalog, or unbounded and in need of compaction. |
| 7 | Who owns the state it writes? | The orchestrator, an API module, or a foreign system. |

Question 1 is the sharpest. The orchestrator does plenty of I/O, so "it does I/O"
never separated anything. "It has no intent" does.

## The colors in Bloud today

| Color | Trigger | Direction | Oracle | Failure | Machinery that belongs to it |
|---|---|---|---|---|---|
| **Convergence** | typed intent, idle self-heal timer, empty nudge after a settings save | intent into reality | reality matches intent | terminal ERROR, loud, blocks dependents | intent queue, node phases, `AppPhaseBudget`, resync watchdogs, idempotent configurators |
| **Request/response** | an HTTP request | read state, or submit an intent | the response is correct | a status code | auth middleware, request timeouts, SSE streams |
| **Operator input** | a save in Settings or the dashboard | a value into a row | none: the value is true because someone typed it | rejected at the write boundary | validators, direct store writes (`settings`, `user_app_positions`, sessions), and an empty `ReconcileIntent` so the pass is not one interval late |
| **External observation** | a per-source ticker with jitter | reality into a record | none | expected, per source, backoff and retry | cursors, dedupe keys, staleness and per-source health, retention and compaction |

External observation is not built yet. It is the feed, and the second example
below carries the reasoning until that design is written up.

```mermaid
graph TB
  subgraph INPUT["Operator input"]
    SET["settings row: public URL, time zone, provider rows"]
    POS["user_app_positions"]
  end

  subgraph API["Request / response"]
    HANDLERS["API modules"]
  end

  subgraph CONV["Convergence"]
    IQ["intent queue"]
    ORCH["orchestrator"]
  end

  subgraph OBS["External observation, not built yet"]
    TICK["per-source pollers"]
    FSTORE[("feed store")]
  end

  TRAEFIK["Traefik: foreign process"]
  APPS["app containers"]

  HANDLERS -->|"submit an intent"| IQ
  IQ --> ORCH
  HANDLERS -->|"write directly"| SET
  HANDLERS -->|"write directly"| POS
  ORCH -->|"render routes"| TRAEFIK
  ORCH -->|"create and configure"| APPS
  ORCH ==>|"publish a snapshot, one way"| TICK
  APPS -.->|"polled over the network"| TICK
  TICK --> FSTORE
```

The thick arrow is the only edge between the two halves. It carries data out and
accepts nothing back.

## The rules

### 1. One color per subsystem

A subsystem with two colors is two subsystems. Give each its own state, its own
trigger, and its own name.

### 2. A cross-color boundary publishes; it does not call

The repository already has the shape. The orchestrator renders
`apps-routes.yml`, Traefik consumes it, Traefik never submits an intent, and the
orchestrator never reads Traefik's runtime state back. The artifact even carries
credentials across the boundary.

Copy that shape for any new foreign system: publish a versioned snapshot, never
accept a callback. Two prohibitions make it real. The foreign system never
submits an intent. The orchestrator never reads the foreign system's state.

### 3. Do not inherit another color's machinery

The machinery exists, so reuse is tempting and wrong. A poller wrapped in
`AppPhaseBudget` reports a slow library as a failing reconciler. A poller with a
terminal ERROR state turns one unreachable app into a red dashboard. A poller
that must be idempotent is a poller that cannot append.

The same rule runs the other way. Convergence must not adopt a poller's tolerance
for a slow pass. Invariant 2 of AGENTS.md exists because Authentik once spent 15.6
seconds of every pass re-provisioning itself, and `resync_cost.go` now warns when
a pass keeps costing seconds.

### 4. A loose color must never reach a strict color's state

A feed bug shows a wrong list. A reconciler bug deletes a container. That
asymmetry is why the loose colors may be loose, and it is why the boundary is an
import rule and a build failure rather than a comment. The app-SDK module
boundary in invariant 14 is the precedent: the rule holds because the compiler
checks it, not because the docs ask nicely.

## Core example: a setting is input, not an operation

Five intents used to carry a value: `SetPublicURLIntent`, `SetTimezoneIntent`,
`SetInferenceIntent`, `SetTranscriptionIntent`, and `SetEmbeddingsIntent`. Each
one moved a value from a browser into the orchestrator, and the orchestrator then
applied it by hand.

A value is not a request to do a thing. It is an input that convergence reads.
That single reclassification changes which subsystem owns the write.

### The shape it had

```mermaid
sequenceDiagram
  participant UI
  participant API as API module
  participant ORCH as Orchestrator
  participant LIVE as live hostset state
  participant NODES as SSO app nodes

  UI->>API: PUT /settings/public-url
  API->>ORCH: SetPublicURLIntent carries the value
  API-->>UI: 202 accepted
  Note over ORCH: step 1 persist the normalized origin
  ORCH->>LIVE: step 2 swap the live set
  ORCH->>NODES: step 3 reset SSO-dependent nodes
  ORCH->>API: step 4 notify, re-ensure the dashboard OAuth app
  Note over ORCH,NODES: a failure at step 3 leaves steps 1 and 2 applied,<br/>and the healing path is the same script
```

`applySetPublicURLIntent` numbered those steps in its own comments. It was an
omnibus handler: five imperative steps, run once, in order, with no way back.

Six things were wrong with it, and all six came from the same misread color.

- **The value travels as an operation.** The intent exists to ask for work, so the
  code that stores a fact lives inside the work queue.
- **Partial failure was reachable and unrecoverable.** Steps 1 and 2 could succeed
  and step 3 could fail. Nothing re-ran the script, so the difference persisted
  until the next save.
- **The blast radius was hand-maintained code.** The address handler named the SSO
  apps to reset. The timezone handler had no such list, so it reset every RUNNING
  node, which recreated containers that do not read the clock.
- **There are two paths to the same result.** One path applies the change, and the
  periodic resync path re-runs `PreStart` and `PostStart`. They must agree, and
  nothing checks that they do.
- **A mutable live copy had to be swapped by hand.** The code comment said the
  served port was "re-applied here rather than inherited, because the set is built
  from scratch", and invariant 9 repeated the warning. A stored value and a live
  copy that can disagree is the whole bug class, and it only existed because both
  were kept.
- **The no-op guard was per-handler.** Each handler re-invented the comparison that
  decided whether anything changed, and each one could get it wrong.

### The shape that fits

```mermaid
sequenceDiagram
  participant UI
  participant API as API module
  participant STORE as settings store
  participant ORCH as Orchestrator

  UI->>API: PUT /settings/public-url
  API->>API: validate at the write boundary
  API->>STORE: write the row
  API->>ORCH: ReconcileIntent (no value, no app named)
  API-->>UI: 200 saved
  ORCH->>STORE: read settings as an input
  ORCH->>ORCH: render each node's env, config, and routes
  ORCH->>ORCH: recreate only the nodes whose output changed
```

The write is the change, and the message only starts a pass. It carries no value and
names no app. `startSelfHealing` submits the same intent on the idle timer, so a
save and a timer differ only in when a pass begins.

What it buys:

- **One driver, not two.** For a setting, the only thing that applies the change is
  the pass. There is no change path distinct from the steady-state path, so the two
  cannot disagree. Operations such as install still start a pass on their own.
- **The blast radius is derived.** Each node's env, config files, and routes are
  rendered from settings during convergence, so only the nodes whose output
  actually differs get recreated. The list of which apps a setting affects stops
  existing. This is the same move that derived the debug port list and the
  validation registry from the catalog.
- **`HostSet` is derived.** `hostset.Resolver` computes it from the settings row
  plus the environment, on read. The live mutable copy is gone, and with it the
  class of bug where the two disagree. `timezone.Resolver` does the same for the
  clock.
- **Nothing can be lost.** There is no enqueue between the write and the apply, so
  there is no crash window, no duplicate delivery, and no dropped request that
  leaves a setting unapplied. A dropped intent used to mean the change never
  landed.
- **The no-op guard is gone.** A save that changes nothing has no effect to
  suppress, so no handler compares strings to avoid restarting apps for nothing.
  The cost is one no-op pass, which is what the diff is for.

What it costs:

- **Validation must be total at the write boundary.** After a direct write nothing
  is left to refuse. `ParsePublicURL` is the precedent: it rejects a path, a query,
  a fragment, credentials, an unknown scheme, and an out-of-range port, and every
  setting needs a gate that strict.
- **The PUT response changed meaning.** It reports "saved", not "applied". A value
  that is valid but cannot take effect surfaces as a node error rather than as a
  failed request. The dashboard already polls for convergence after a save, so it
  can say "saved, applies on the next pass" instead of pretending.

### The nudge, and what it costs

An earlier draft of this section rejected a nudge: write the row, then enqueue
`ReconcileIntent`. The implementation keeps the nudge, and the objection in that
draft still stands, so this section records both.

The objection is that a message which can say "a specific change arrived" eventually
carries the value too. That risk is real, and it is the reason the intent stays
empty. `ReconcileIntent` has no field beyond its identity, and the pass derives
everything from the row. Each settings handler asserts that the intent it submits is
a `ReconcileIntent` and nothing else, so a future field on it fails those tests.

Two reasons earned it.

**A person is blocked on the result.** A save that waits up to
`BLOUD_RECONCILE_INTERVAL` leaves the operator looking at a form that says "saved"
while the instance still runs the old value. The two cases that matter, first-run
address adoption and an address change in Settings, are both cases where the next
thing the person does is open the new address. The earlier draft allowed a "wake"
for exactly these cases; an empty intent that the timer already submits does the
same job with one mechanism instead of two.

**The timer stops being a correctness dependency.** Under a timer-only shape, a pass
is the only thing that applies a save, so `BLOUD_RECONCILE_INTERVAL=off` means a
save never takes effect. That is a setting nobody should be able to set. With the
nudge, `off` means what it says: the self-healing pass stops running, and a save
still converges.

What it costs, and where the line sits:

- **The nudge must stay empty.** It starts a pass. It never says what changed, and it
  never carries a value. The moment it names an app or a field, the omnibus handler
  this document exists to remove comes back through the side door.
- **Nothing about the apply changes.** The pass reads the row, renders each node's
  output, and recreates only what differs. A nudge that skipped the diff and applied
  the change directly would reintroduce every one of the six problems above.

### The prerequisite, and how it is met

A setting that alters a container environment becomes real only when something
compares the rendered spec with the running container. That is
`reconcileCatalogUpdates`, and it runs on every pass: `resetSpecChangedNode`
compares the rendered spec revision with the `io.bloud.spec-revision` label the
running container carries, and a mismatch resets the node to INITIALIZING. The
reset re-runs the full lifecycle, and `Ensure` inside it recreates the container
from the new spec.

So a time zone save needs no reset list. The zone is part of every container's
environment, the revision moves, and the diff names the nodes. The same path
carries a provider address that reaches an app through its environment.

What the diff cannot see is a value that reaches an app only through a config file
the configurator writes. The container spec does not change, so nothing resets.
Two things cover that case: invariant 2 makes every pass re-run `PreStart` for a
RUNNING node, and the address has its own diff, because the identity provider
holds it in its own database rather than in a file Bloud renders. See
`reconcileProvisionedAddress` in `pipeline_sso.go`: it compares the current address
with the address the provider was last provisioned with, resets the nodes that hold
it, and records the new one only once they report RUNNING. A failed re-provision
therefore stays open and the next pass retries it, which the intent it replaced
could not do.

### Where the line sits

If the value lives in a row and convergence reads it, it is a **setting**: write it
directly and tell no one. If it is a request with no durable value, it is an
**operation**: it keeps an intent.

That keeps install, uninstall, rename, clear-data, and revoke-sessions on intents.
Install is the instructive case. "Installed" is desired state, but the request also
carries an operation identity and needs an operation row for progress, so it is
both, and the operation half wins.

### The invariant amendment this requires

Invariant 1 of AGENTS.md reads "orchestrator is the single writer", and as written
it is the reason a value gets routed through an intent out of deference. It needs
narrowing to what it actually protects:

> The orchestrator is the single writer of **lifecycle state** and the only
> executor of **side effects**. Settings and user preferences are operator-authored
> inputs, and an API module writes them directly. The orchestrator reads them when a
> pass runs. A save submits `ReconcileIntent`, which starts a pass and says nothing
> about what changed.

`user_app_positions` and sessions already work that way. Without that sentence in
the invariant, the next contributor puts the next setting back into an intent.

## Second example: the feed is a new color

| Axis | Convergence | Feed |
|---|---|---|
| Trigger | typed intent, idle timer as a floor | per-source ticker with jitter |
| Direction | intent into reality | reality into a record |
| Steady state | converged, then a no-op diff | never converged, always polling |
| Failure | terminal, loud, blocks dependents | expected, isolated, backed off |
| Idempotency | required by invariant 2 | not meaningful; dedupe instead |
| Slow pass | a bug; `resync_cost.go` warns | normal for a large library |
| Growth | bounded by the catalog | unbounded, needs compaction |
| Restart | re-converge from intent | cursors must survive or history duplicates |

Different on every axis. The original proposal argued for separation on the grounds
that polling is I/O-bound. That reason is too weak: the reconciler calls podman,
app APIs, and Authentik. Rows 1 and 2 carry the argument.

Rule 1 splits the feed into three subsystems, not one. They share a store and do not
share a driver.

```mermaid
graph LR
  subgraph HA["host-agent process"]
    REC["reconciler<br/>convergence"]
    subgraph VIEW["feed read model<br/>operator input"]
      FEEDUI["per-user feed view"]
      USTATE[("seen cursor,<br/>suppressions")]
    end
    ATOM["Atom export<br/>request / response"]
  end

  subgraph INGEST["feed ingest<br/>external observation"]
    TICK["per-source tickers"]
    FSTORE[("feed store")]
  end

  APPS["app APIs"]

  REC ==>|"source snapshot, one way"| TICK
  APPS -.->|"polled"| TICK
  TICK -->|"append"| FSTORE
  FEEDUI --> FSTORE
  FEEDUI --> USTATE
  ATOM --> FSTORE
```

The read model is the color of `user_app_positions`: authenticated, per-user, and
written directly. The Atom export is a stateless projection, so it carries no read
state to an external reader. The ingest half holds no user, accepts no request, and
publishes nothing back.

## Bloud has refused to own a poller twice

Both refusals used the same move: find an app that already owns that color's timer,
and declare at it.

- [../plans/tls.md](../plans/tls.md) leaves certificate renewal to Traefik. Traefik
  renews its own certificates and the reconciler only declares.
- [../plans/radicale-calendar-aggregation.md](../plans/radicale-calendar-aggregation.md)
  rejects a Bloud-side sync daemon and delegates polling to Radicale's ics-sync
  storage.

The feed is the first case where the move is unavailable. No app polls every other
app for new items, because that is the thing Bloud itself is for. So the feed is not
"add a worker". It is Bloud accepting ownership of a timer-driven external observer
for the first time, and every later request of that shape will cite it. Say so out
loud in that design, and name the class it opens.

## What coloring does not decide

Coloring decides semantics: trigger, oracle, failure, and ownership. It does not
decide deployment. Two subsystems of one color may run as two processes, and two
subsystems of different colors may share one process. The usual answer for a
subsystem that runs on the same machine as host-agent is a separate module with its
own goroutine tree and its own storage file, because invariant 13 of AGENTS.md
earns a `services/<name>` directory only for code that ships to another machine.

Coloring also does not rank importance. A quiet color can hold the most important
subsystem in the tree.

## Using it in a review

```mermaid
flowchart TD
  Q1{"Does it have a desired state<br/>to converge to?"}
  Q1 -->|"no"| A["Not convergence work.<br/>It does not belong in the orchestrator."]
  Q1 -->|"yes"| Q2{"Can you say when it is done?"}
  Q2 -->|"no"| B["No oracle. Do not inherit budgets,<br/>watchdogs, or a terminal ERROR state."]
  Q2 -->|"yes"| Q3{"Who owns the state it writes?"}
  Q3 -->|"the orchestrator"| C["Keep it in the graph."]
  Q3 -->|"an API module or a foreign system"| D["It must not advance lifecycle state<br/>or submit an intent."]
```

## Limits

- This is a lens, not a proof. If a short classification would drop a condition,
  keep the longer description and say why in the pull request.
- Do not multiply colors. Two colors that always move together are one color.
- A genuinely new color is an event. Add it to the table in the same change that
  introduces it, or the next contributor reuses the wrong machinery.
- The tables describe today's code. If they contradict the code, the code wins and
  this doc is the thing to fix.
