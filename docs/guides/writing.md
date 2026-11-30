# Writing and checking prose

> Moved from [`../../AGENTS.md`](../../AGENTS.md). The rules live in [`../../.vale.ini`](../../.vale.ini) and [`../../.vale/`](../../.vale/).


Write prose in ASD-STE100 Simplified Technical English (STE). That covers every
tracked document (`docs/`, `README.md`, this file), the `description` text in
`apps/*/metadata.yaml`, the comments in source files, the commit message, and the
pull request title and description. STE comes from the aerospace industry, which
built it for aircraft maintenance documentation. Issue 9 (January 2025) is an
international standard: 53 writing rules and a dictionary of about 900 approved
words. The AeroSpace and Defence Industries Association of Europe (ASD) owns and
maintains the specification. See [Simplified Technical
English](https://en.wikipedia.org/wiki/Simplified_Technical_English) on Wikipedia
for the standard and its history. The reason is not style. The reader is often
not a native English speaker, and there is no author to ask.

The rules that change the most writing:

| Rule | Write this | Not this |
|---|---|---|
| Active voice, and name the actor | `The orchestrator writes the route file.` | `The route file is written.` |
| Simple tenses only: present, past, future | `The check found two errors.` | `The check has found two errors.` |
| One main point per sentence: 20 words in an instruction, 25 in a description | two short sentences | one 40-word sentence with three clauses |
| One word per idea, with no rotation for variety | `token` in every sentence | `token`, then `credential`, then `bearer` |
| The plainest common verb | `use`, `start`, `check`, `stop` | `utilize`, `commence`, `terminate` |
| A verb, not a noun made from a verb | `Install the app.` | `Perform an installation of the app.` |
| Fixed modality: `must` is required, `should` is recommended, `may` is allowed | `You must restart the service.` | `should` on something required |
| No idiom, and no vague phrasal verb | `start the service` | `spin up the service` |
| No marketing adjective | `It writes three files.` | `It is a robust, seamless writer.` |
| Three words maximum in a noun cluster | `app config file` | `public URL redirect URI allowlist` |
| Spell out an abbreviation once, then use only the short form | `Simplified Technical English (STE)`, then `STE` | an acronym nobody defined |
| Name the members instead of `etc.` | `for example A, B, and C` | `A, B, etc.` |

Four limits on that table:

- STE governs prose, not code. An identifier, a command, a config key, a file
  path, log output, or a quoted error stays verbatim. A rewrite of an exact
  string is a lie.
- Precision wins. If a short sentence would drop a condition, a scope qualifier,
  or a number, keep the longer sentence and say why in the pull request.
- The standard does not do the thinking. ASD states that STE works with other
  specifications and style guides, not on its own.
- Do not copy the ASD dictionary into this repository. ASD owns the copyright.
  Link to it at [asd-ste100.org](https://asd-ste100.org/).

A pull request carries the same standard. Name the area, then the change, in the
imperative: `docs: write prose in Simplified Technical English`. In the
description, state what changes and why, one behavior per sentence. Quote the
exact error, command, or string a reader must see. Do not recount the process
that got you there.

The house style keeps three relaxations, and this section records them so the
standard and the linter do not contradict each other. `.vale.ini` keeps the
semicolon, the parenthetical aside, and the contraction, because the whole tree
uses them. `Bloud.EmDash` is stricter than the standard: it rejects the em dash
everywhere. The checks cover a small part of STE. Vale enforces the house rules
(`npm run lint:prose`), and `npm run check:no-emdash` enforces the em dash ban.
Nothing checks sentence length, tense, or word choice, so the writer carries
those.



Vale checks everything in the repository that is written for humans: every
tracked `*.md` file, plus the comments, YAML text, and markup inside `*.go`,
`*.ts`, `*.js`, `*.svelte`, `*.yml`/`*.yaml`, `*.css`, `*.html`, and `*.sql`.
It is pinned in
`package.json` and run through `go run`, so there is no install step;
`npm run lint:prose:sync` re-installs the pinned style package after a bump.

- `.vale.ini` is the rule manifest: the styles in use, the Google rules switched
  off (each with its reason), the rules pinned to `error`, and the source-file
  sections (only the house `Bloud` style, plus the vocabulary-backed
  `Vale.Avoid` guard, runs on code).
- `.vale/styles/config/vocabularies/Bloud/accept.txt` is deliberately small.
  `Vale.Spelling` -- the built-in dictionary spell-checker -- is disabled in
  `.vale.ini`: with no domain dictionary it flags every technical word and
  product name, forcing an unbounded allowlist treadmill. So a new word is
  normally *not* added to `accept.txt`. What the list keeps is the exact-case
  `Vale.Terms` set (`Forgejo`, `OAuth`, `PostgreSQL`, `Tailscale`), which
  enforces a product's canonical spelling, plus a couple of deliberate
  exemptions another rule would clobber (e.g. `break-glass` vs `Google.Jargon`).
  `reject.txt` is the opposite list: identifiers of removed components
  (`front-proxy`, `internal/mdns`, `compose.yml`, `.air.toml`, `front.service`).
  `.vale.ini` switches that rule off for whole files, not for individual lines:
  AGENTS.md, every archived plan, and the dated 2026-09-19 review, which are the
  record of the removals and therefore quote the retired names legitimately.
  Vale matches vocabulary entries against
  whole words, so an entry must start and end on a word character and must not
  contain a word that `accept.txt` already accepts.
- `.vale/styles/Bloud/` holds the house rules. `Bloud.EmDash` rejects em dashes;
  write a colon, semicolon, comma, or parentheses instead.
- The prose standard these house rules serve is ASD-STE100: see [Write prose in
  Simplified Technical English](../../AGENTS.md#write-prose-in-simplified-technical-english).
- Vale exits nonzero only on `error`-severity alerts, which is why a rule can
  gate CI only when its level is `error` (see the pinning note in `.vale.ini`).

Two things Vale cannot do, both covered by standalone checks:

- It cannot read string literals or `.mjs`, so `npm run check:no-emdash`
  (`scripts/no-emdash.mjs`) enforces the em dash ban over every tracked file,
  including the code fences inside docs.
- It cannot resolve links, so `npm run check:docs-links`
  (`scripts/docs-links.mjs`) checks that every relative link and its `#anchor`
  points at something that exists. Plans move between `plans/` and
  `plans/archive/`, which is what breaks these.

`npm run lint:prose` (`scripts/prose-lint.mjs`) takes an optional file list, so
the hooks lint only what changed: `npm run lint:prose -- docs/plans/x.md`. With
no arguments it checks every tracked prose file. The Vale style package is not
committed, so the first run provisions it with `vale sync`.

Gotestsum is a pinned `tool` dependency in `services/host-agent/go.mod` and
`apps/go.mod`, not a `@latest` argument. `go run pkg@latest` resolves over the
network on every invocation and fails outright with `GOPROXY=off`, and an
upstream release makes the first commit after it pay a re-download and rebuild.
The `tool` directive pins the version in `go.mod` and resolves from the module
cache, so `go run gotest.tools/gotestsum` works offline.

