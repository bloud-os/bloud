// SPDX-License-Identifier: AGPL-3.0-only
//
// no-component-fetch: fail if a component or component module calls fetch directly.
//
//   node scripts/no-component-fetch.mjs [file ...]
//
// Shared reads belong in the store, behind a client module and a command. A
// component or its module that calls fetch bypasses the store phase, the error
// contract, and every other surface that reads the same endpoint. The table
// prints on every run, and an entry that matches nothing fails the check so the
// list cannot rot.

import { readFileSync } from 'node:fs';
import { workingFiles } from './checkTargets.mjs';

const FRONTEND = 'services/host-agent/web/src';

// Every component or component module that may call fetch, why, and the
// narrower pattern when a file also needs to be checked for other calls.
const EXCEPTIONS = [
  {
    file: `${FRONTEND}/lib/components/chatController.svelte.ts`,
    pattern: "fetch\\('/api/chat/turns'",
    reason:
      'chat turns stream and need an Idempotency-Key header; the generated postChatTurns client cannot send it.',
  },
  {
    file: `${FRONTEND}/lib/components/chatRunFlow.ts`,
    pattern: '/api/chat/runs/.*\\/events',
    reason:
      'run events stream from SSE and need a Last-Event-ID header; no generated client function covers it.',
  },
];

const FETCH = /\bfetch\s*\(/g;
const PATTERNS = [
  `${FRONTEND}/**/*.svelte`,
  `${FRONTEND}/**/*.svelte.ts`,
  `${FRONTEND}/lib/components/*.ts`,
];
const explicit = (process.argv.slice(2) ?? []).filter((arg) => !arg.startsWith('-'));
const files =
  explicit.length > 0
    ? explicit.filter((file) => file.startsWith(FRONTEND))
    : workingFiles(PATTERNS);

const seen = new Set();
let problems = 0;

for (const file of files) {
  let source;
  try {
    source = readFileSync(file, 'utf8');
  } catch {
    continue;
  }

  for (const match of source.matchAll(FETCH)) {
    const lineStart = source.lastIndexOf('\n', match.index ?? 0) + 1;
    const lineEnd = source.indexOf('\n', match.index ?? 0);
    const line = source.slice(lineStart, lineEnd === -1 ? source.length : lineEnd);
    const excused = EXCEPTIONS.find(
      (entry) =>
        entry.file === file &&
        (entry.pattern === undefined || new RegExp(entry.pattern).test(line))
    );
    if (excused) {
      seen.add(`${excused.file}#${excused.pattern ?? 'any'}`);
      continue;
    }
    console.log(
      `${file}:${lineNumber(source, match.index ?? 0)}: calls fetch directly. ` +
        'Reads belong in the store, behind a client module and a command.'
    );
    problems++;
  }
}

for (const entry of EXCEPTIONS) {
  const key = `${entry.file}#${entry.pattern ?? 'any'}`;
  if (seen.has(key)) continue;
  console.log(`unused exception: ${key} (${entry.reason})`);
  problems++;
}

console.log(
  `component fetch: ${EXCEPTIONS.map((entry) => entry.file).join(', ') || 'none'}`
);

if (problems > 0) process.exit(1);

function lineNumber(source, index) {
  return source.slice(0, index).split('\n').length;
}
