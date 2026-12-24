#!/usr/bin/env node
// SPDX-License-Identifier: AGPL-3.0-only
//
// coverage: ratchet on unit-test line coverage for every Go module and TS
// workspace. Floors live in scripts/coverage.baseline.json.
//
//   node scripts/coverage.mjs                 # check every suite
//   node scripts/coverage.mjs --suite web     # check one suite
//   node scripts/coverage.mjs --update        # raise floors to current coverage
//   node scripts/coverage.mjs --list          # print current vs floor
//
// Floors rise, never fall: `--update` refuses to lower one. Go floors are per
// package; TS floors are per workspace. A floor looser than the tree is stale.

import { spawnSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = fileURLToPath(new URL('..', import.meta.url));
const BASELINE_PATH = join(ROOT, 'scripts', 'coverage.baseline.json');

const SUITES = {
  'host-agent': { kind: 'go', cwd: 'services/host-agent', tags: 'containers_image_openpgp,exclude_graphdriver_btrfs' },
  apps: { kind: 'go', cwd: 'apps' },
  cli: { kind: 'go', cwd: 'cli' },
  pkg: { kind: 'go', cwd: 'pkg' },
  pluginboundary: { kind: 'go', cwd: 'pluginboundary' },
  web: { kind: 'ts', cwd: 'services/host-agent/web' },
  harness: { kind: 'ts', cwd: 'harness' },
};

// hundredths returns the percentage rounded down to 0.01%, as an integer.
function hundredths(covered, total) {
  if (!total) return 0;
  return Math.floor((covered * 10000) / total);
}

// Timing-dependent tests and re-executed test binaries can move coverage by a
// fraction of a point between runs, so a floor allows this much slack.
const JITTER = 10;

// parseGoCoverProfile groups statement blocks by package directory, relative to
// `prefix` (the module path plus a trailing slash). A re-executed test binary
// writes the same blocks again, so duplicate locations merge before summing.
export function parseGoCoverProfile(text, prefix) {
  const blocks = new Map();
  for (const line of text.split('\n')) {
    if (!line || line.startsWith('mode:')) continue;
    const m = line.match(/^(.+):(\d+)\.(\d+),(\d+)\.(\d+) (\d+) (\d+)$/);
    if (!m) throw new Error(`unparsable Go coverage line: ${line}`);
    const file = m[1];
    if (!file.startsWith(prefix)) continue;
    const rel = file.slice(prefix.length);
    const slash = rel.lastIndexOf('/');
    const scope = slash === -1 ? '.' : rel.slice(0, slash);
    const loc = line.slice(0, line.lastIndexOf(' '));
    const stmts = Number(m[6]);
    const count = Number(m[7]);
    const prev = blocks.get(loc);
    if (prev === undefined) {
      blocks.set(loc, { scope, stmts, count });
    } else if (count > prev.count) {
      prev.count = count;
    }
  }
  const totals = new Map();
  for (const block of blocks.values()) {
    const row = totals.get(block.scope) ?? { total: 0, covered: 0 };
    row.total += block.stmts;
    if (block.count > 0) row.covered += block.stmts;
    totals.set(block.scope, row);
  }
  const out = {};
  for (const [scope, row] of totals) out[scope] = hundredths(row.covered, row.total);
  return out;
}

function run(command, args, cwd) {
  const result = spawnSync(command, args, { cwd, encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  if (result.error) throw new Error(`${command}: ${result.error.message}`);
  if (result.status !== 0) {
    if (result.stdout) process.stderr.write(result.stdout);
    if (result.stderr) process.stderr.write(result.stderr);
    throw new Error(`${command} ${args.join(' ')} exited ${result.status}`);
  }
  return result.stdout;
}

function measureGo(name, suite) {
  const dir = mkdtempSync(join(tmpdir(), `bloud-cov-${name}-`));
  try {
    const profile = join(dir, 'coverage.out');
    const args = ['test', `-coverprofile=${profile}`];
    if (suite.tags) args.push('-tags', suite.tags);
    args.push('./...');
    run('go', args, join(ROOT, suite.cwd));
    const prefix = `github.com/bloud-os/bloud/${suite.cwd}/`;
    const scopes = parseGoCoverProfile(readFileSync(profile, 'utf8'), prefix);
    if (Object.keys(scopes).length === 0) throw new Error(`no Go packages measured for ${name}`);
    return scopes;
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function measureTs(name, suite) {
  const dir = mkdtempSync(join(tmpdir(), `bloud-cov-${name}-`));
  try {
    run(
      'npm',
      [
        'test',
        '--',
        '--coverage',
        '--coverage.reporter=json-summary',
        `--coverage.reportsDirectory=${dir}`,
      ],
      join(ROOT, suite.cwd),
    );
    const summary = JSON.parse(readFileSync(join(dir, 'coverage-summary.json'), 'utf8'));
    const lines = summary.total.lines;
    return { total: hundredths(lines.covered, lines.total) };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function measureSuite(name) {
  const suite = SUITES[name];
  return suite.kind === 'go' ? measureGo(name, suite) : measureTs(name, suite);
}

function measureAll(names) {
  const out = {};
  for (const name of names) {
    process.stderr.write(`coverage: measuring ${name}...\n`);
    out[name] = measureSuite(name);
  }
  return out;
}

function readBaseline() {
  if (!existsSync(BASELINE_PATH)) return {};
  const raw = JSON.parse(readFileSync(BASELINE_PATH, 'utf8'));
  const out = {};
  for (const [suite, scopes] of Object.entries(raw)) {
    out[suite] = {};
    for (const [scope, pct] of Object.entries(scopes)) {
      out[suite][scope] = Math.round(pct * 100);
    }
  }
  return out;
}

function sortedObject(obj) {
  return Object.fromEntries(Object.entries(obj).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)));
}

function writeBaseline(baseline) {
  const out = {};
  for (const suite of Object.keys(baseline).sort()) {
    const scopes = {};
    for (const [scope, value] of Object.entries(sortedObject(baseline[suite]))) {
      scopes[scope] = value / 100;
    }
    out[suite] = scopes;
  }
  writeFileSync(BASELINE_PATH, `${JSON.stringify(out, null, 2)}\n`);
}

function fmt(value) {
  return `${(value / 100).toFixed(2)}%`;
}

function list(baseline, current) {
  for (const [suite, scopes] of Object.entries(current)) {
    for (const [scope, value] of Object.entries(scopes).sort()) {
      const floor = baseline[suite]?.[scope];
      const label = scope === 'total' ? suite : `${suite}/${scope}`;
      console.log(`${label.padEnd(56)} ${fmt(value).padStart(7)}  floor ${floor === undefined ? 'none' : fmt(floor)}`);
    }
  }
}

function check(selected) {
  const baseline = readBaseline();
  const current = measureAll(selected);
  const dropped = [];
  const raised = [];
  const fresh = [];
  const missing = [];

  for (const suite of selected) {
    const expected = baseline[suite] ?? {};
    const actual = current[suite];
    for (const [scope, value] of Object.entries(actual)) {
      const floor = expected[scope];
      if (floor === undefined) fresh.push(`${suite}/${scope}: ${fmt(value)} (no floor)`);
      else if (value < floor - JITTER) dropped.push(`${suite}/${scope}: ${fmt(floor)} -> ${fmt(value)}`);
      else if (value > floor + JITTER) raised.push(`${suite}/${scope}: ${fmt(floor)} -> ${fmt(value)}`);
    }
    for (const [scope, floor] of Object.entries(expected)) {
      if (actual[scope] === undefined) missing.push(`${suite}/${scope}: floor ${fmt(floor)}`);
    }
  }

  if (dropped.length) {
    console.error('coverage: coverage fell below a floor');
    for (const line of dropped) console.error(`  dropped  ${line}`);
    console.error('\n  Add tests. An intentional drop is edited into scripts/coverage.baseline.json by hand with a reason.');
    process.exit(1);
  }

  // A raised floor, a new scope, or a gone scope is an improvement or a
  // cleanup, not a regression, so the check reports it and passes. No job can
  // rewrite the baseline after merge: the repository ruleset lets every
  // change to main arrive as a pull request only. The author runs the update
  // command and commits the rewritten baseline with the change, so the
  // tightening stays a reviewed part of the diff.
  if (raised.length || fresh.length || missing.length) {
    console.log('coverage: baseline can ratchet:');
    for (const line of raised) console.log(`  raised   ${line}`);
    for (const line of fresh) console.log(`  new      ${line}`);
    for (const line of missing) console.log(`  missing  ${line}`);
    console.log('  Run `npm run check:coverage:update` and commit the rewritten');
    console.log('  scripts/coverage.baseline.json to ratchet the baseline down.');
  }

  const scopeCount = selected.reduce((n, s) => n + Object.keys(current[s]).length, 0);
  console.log(`coverage: ok. ${selected.length} suite(s), ${scopeCount} scope(s); every floor holds.`);
}

function update(selected) {
  const baseline = readBaseline();
  const current = measureAll(selected);
  const next = { ...baseline };
  const lowered = [];
  const raised = [];
  const added = [];
  const removed = [];

  for (const suite of selected) {
    const oldSuite = baseline[suite] ?? {};
    const nextSuite = {};
    const actual = current[suite];
    for (const [scope, value] of Object.entries(actual)) {
      const floor = oldSuite[scope];
      if (floor === undefined) {
        nextSuite[scope] = value;
        added.push(`${suite}/${scope}: ${fmt(value)}`);
      } else if (value < floor - JITTER) {
        nextSuite[scope] = floor;
        lowered.push(`${suite}/${scope}: ${fmt(floor)} -> ${fmt(value)}`);
      } else if (value > floor + JITTER) {
        nextSuite[scope] = value;
        raised.push(`${suite}/${scope}: ${fmt(floor)} -> ${fmt(value)}`);
      } else {
        nextSuite[scope] = floor;
      }
    }
    for (const [scope, floor] of Object.entries(oldSuite)) {
      if (actual[scope] === undefined) removed.push(`${suite}/${scope}: ${fmt(floor)}`);
    }
    next[suite] = nextSuite;
  }

  if (lowered.length) {
    console.error('coverage: refusing to lower existing floors; fix the tests first');
    for (const line of lowered) console.error(`  dropped  ${line}`);
    process.exit(1);
  }

  writeBaseline(next);
  console.log(`coverage: baseline rewritten with ${raised.length + added.length} change(s)`);
  for (const line of raised) console.log(`  raised   ${line}`);
  for (const line of added) console.log(`  added    ${line}`);
  for (const line of removed) console.log(`  removed  ${line}`);
}

function selfCheck() {
  const sample = [
    'mode: set',
    'example.com/mod/a/a.go:1.1,2.2 4 1',
    'example.com/mod/a/a.go:1.1,2.2 4 1',
    'example.com/mod/a/a.go:3.1,4.2 4 0',
    'example.com/mod/b/b.go:1.1,2.2 2 0',
  ].join('\n');
  const got = parseGoCoverProfile(sample, 'example.com/mod/');
  if (got.a !== 5000 || got.b !== 0) {
    throw new Error(`coverage self-check failed: ${JSON.stringify(got)}`);
  }
  if (hundredths(1, 3) !== 3333) {
    throw new Error(`coverage self-check failed: hundredths(1, 3) = ${hundredths(1, 3)}`);
  }
}

function main() {
  selfCheck();
  const args = process.argv.slice(2);
  const updateFlag = args.includes('--update');
  const listFlag = args.includes('--list');
  let selected = Object.keys(SUITES);

  const suiteIndex = args.indexOf('--suite');
  if (suiteIndex !== -1) {
    const name = args[suiteIndex + 1];
    if (!name || !SUITES[name]) {
      console.error(`coverage: unknown or missing suite: ${name ?? ''}`);
      console.error(`  suites: ${Object.keys(SUITES).join(', ')}`);
      process.exit(2);
    }
    selected = [name];
  }

  if (listFlag) {
    list(readBaseline(), measureAll(selected));
    return;
  }
  if (updateFlag) {
    update(selected);
    return;
  }
  check(selected);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  try {
    main();
  } catch (err) {
    console.error(`coverage: ${err.message}`);
    process.exit(1);
  }
}
