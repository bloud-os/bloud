#!/usr/bin/env node
// SPDX-License-Identifier: AGPL-3.0-only

// A comment block longer than a screen is a block nobody reads. This check caps
// the consecutive comment lines one block may carry, and ratchets the cap down.
//
// A declaration carries what it does and the constraint a reader must not break.
// The design reasoning and the incident history belong in `docs/`. AGENTS.md
// ("Comment length") states why this gate exists, and why both of the tree's
// other size gates exclude comments on purpose.
//
// Files already over the cap are recorded in comment-length.baseline.json with
// their current longest block as a ceiling they may not exceed, so the check is
// green on a clean tree. The update command lowers a ceiling on every cleanup.

import { execSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

// The longest block a file with no baseline entry may carry.
const MAX_BLOCK = 12;

// Where the recorded ceilings live. It is a separate file rather than a block
// inside this script because the tree currently has enough of them that they
// would push this file past the very ratchet it enforces.
const BASELINE_PATH = fileURLToPath(new URL('./comment-length.baseline.json', import.meta.url));

const SELF = fileURLToPath(import.meta.url);

// The files the cap governs: the same set `check:file-length` measures, plus the
// `.mjs` tooling, because the worst blocks in this repository are the essays at
// the top of its own scripts. Go tests stay out for the reason already recorded
// in `.golangci.yml` for `funlen`.
const LANGS = [
  { name: 'go', match: (f) => f.endsWith('.go') && !f.endsWith('_test.go') },
  { name: 'ts', match: (f) => f.endsWith('.ts') },
  { name: 'svelte', match: (f) => f.endsWith('.svelte'), html: true },
  { name: 'js', match: (f) => f.endsWith('.js') || f.endsWith('.mjs') },
];

function langOf(file) {
  return LANGS.find((l) => l.match(file)) || null;
}

// commentRuns returns the length of every maximal run of consecutive comment
// lines in the source. The scan is line-anchored, the same accounting
// `scripts/file-length.mjs` uses: a line whose first non-space characters open a
// comment is a comment line, so a `//` inside a string mid-line is still code.
function commentRuns(src, { html = false } = {}) {
  const runs = [];
  let run = 0;
  let inBlock = false;
  let inHtml = false;
  for (const raw of src.split('\n')) {
    const line = raw.trim();
    let isComment = false;
    if (inBlock) {
      isComment = true;
      if (line.includes('*/')) inBlock = false;
    } else if (inHtml) {
      isComment = true;
      if (line.includes('-->')) inHtml = false;
    } else if (line.startsWith('/*')) {
      isComment = true;
      inBlock = !line.includes('*/');
    } else if (html && line.startsWith('<!--')) {
      isComment = true;
      inHtml = !line.includes('-->');
    } else if (line.startsWith('//') || line.startsWith('*')) {
      isComment = true;
    }
    if (isComment) {
      run += 1;
    } else if (run) {
      runs.push(run);
      run = 0;
    }
  }
  if (run) runs.push(run);
  return runs;
}

function longestBlock(file) {
  const lang = langOf(file);
  if (!lang || !existsSync(file)) return 0;
  const runs = commentRuns(readFileSync(file, 'utf8'), { html: !!lang.html });
  return runs.length ? Math.max(...runs) : 0;
}

function trackedSources() {
  const out = execSync('git ls-files', { encoding: 'utf8' }).trim().split('\n');
  return out.filter((f) => langOf(f) && existsSync(f));
}

function readBaseline() {
  if (!existsSync(BASELINE_PATH)) return {};
  return JSON.parse(readFileSync(BASELINE_PATH, 'utf8'));
}

function writeBaseline(map) {
  const sorted = Object.fromEntries(Object.entries(map).sort(([a], [b]) => a.localeCompare(b)));
  writeFileSync(BASELINE_PATH, `${JSON.stringify(sorted, null, 2)}\n`);
}

// update rewrites the baseline from the tree as it stands. It can only lower a
// ceiling or drop an entry, never raise one and never add one, so a new exemption
// has to be typed into the JSON by hand and shows up in the diff.
function update() {
  const baseline = readBaseline();
  const next = {};
  const lowered = [];
  const dropped = [];
  for (const [file, ceiling] of Object.entries(baseline)) {
    const actual = longestBlock(file);
    if (actual === 0 || actual <= MAX_BLOCK) {
      dropped.push(file);
      continue;
    }
    if (actual < ceiling) {
      lowered.push(`${file}: ${ceiling} -> ${actual}`);
      next[file] = actual;
      continue;
    }
    next[file] = ceiling;
  }
  writeBaseline(next);
  console.log(`comment-length: baseline rewritten with ${Object.keys(next).length} entries`);
  for (const d of dropped) console.log(`  dropped (now at or under ${MAX_BLOCK}): ${d}`);
  for (const l of lowered) console.log(`  lowered: ${l}`);
  if (!lowered.length && !dropped.length) console.log('  nothing moved');
}

// seed writes the baseline from the tree in full. It is for the first run only:
// after that `--update` maintains the file and cannot add to it.
function seed() {
  const map = {};
  for (const file of trackedSources()) {
    const actual = longestBlock(file);
    if (actual > MAX_BLOCK) map[file] = actual;
  }
  writeBaseline(map);
  console.log(`comment-length: seeded ${Object.keys(map).length} entries into ${BASELINE_PATH}`);
}

function check(listFlag) {
  const baseline = readBaseline();
  const files = listFlag ? listFlag.split(',').filter(langOf) : trackedSources();
  const errors = [];
  const notices = [];

  for (const file of files) {
    if (!langOf(file)) continue;
    const actual = longestBlock(file);
    const ceiling = baseline[file];
    if (actual > MAX_BLOCK && ceiling === undefined) {
      errors.push(
        `${file}: comment block of ${actual} lines exceeds the cap of ${MAX_BLOCK}. ` +
          'Move the reasoning into docs/ and leave the constraint here, or add an ' +
          'entry to scripts/comment-length.baseline.json by hand.',
      );
    }
    if (ceiling !== undefined && actual > ceiling) {
      errors.push(`${file}: comment block of ${actual} lines grew past its recorded ceiling of ${ceiling}`);
    }
  }

  for (const [file, ceiling] of Object.entries(baseline)) {
    const actual = longestBlock(file);
    if (actual === 0) {
      notices.push(`${file}: entry guards nothing: the file is gone or no longer governed`);
      continue;
    }
    if (actual <= MAX_BLOCK) {
      notices.push(
        `${file}: entry guards nothing: its longest block is ${actual}, ` +
          `at or under the cap of ${MAX_BLOCK}`,
      );
      continue;
    }
    if (actual < ceiling) {
      notices.push(`${file}: entry is looser than the file it guards (${ceiling} recorded, ${actual} actual)`);
    }
  }

  if (errors.length) {
    console.error(`comment-length: ${errors.length} problem(s)`);
    for (const e of errors) console.error(`  ${e}`);
    process.exit(1);
  }
  if (notices.length) {
    // A stale entry is an improvement, not a regression. No job can rewrite
    // the baseline after merge: the repository ruleset lets every change to
    // main arrive as a pull request only. The author runs the update command
    // and commits the rewritten baseline with the change, so the tightening
    // stays a reviewed part of the diff.
    console.log(`comment-length: ${notices.length} entry(ies) can ratchet:`);
    for (const n of notices) console.log(`  ${n}`);
    console.log('  Run `npm run check:comment-length:update` and commit the rewritten');
    console.log('  scripts/comment-length.baseline.json to ratchet the baseline down.');
  }
  const exempt = Object.keys(baseline).length;
  console.log(
    `comment-length: ok. ${files.length} file(s) checked, cap ${MAX_BLOCK} lines per block, ` +
      `${exempt} recorded exemption(s) (see ${BASELINE_PATH.split('/').pop()}).`,
  );
  if (exempt) {
    console.log('  The exemptions are the tree\'s remaining long blocks. Each cleanup should lower one.');
  }
}

const args = process.argv.slice(2);
if (args.includes('--seed')) seed();
else if (args.includes('--update')) update();
else {
  const i = args.indexOf('--files');
  check(i >= 0 ? args[i + 1] : process.env.BLOUD_CHECK_FILES);
}
