// SPDX-License-Identifier: AGPL-3.0-only
//
// no-bare-chmod: fail if Go code calls os.Chmod outside the helpers that own the
// foreign-uid tolerance. A container-owned directory refuses chmod forever, and a
// configurator that returns that error fails its pass and leaves the app's own config
// unwritten. pkg/managedfile owns both answers: EnsureWritable and EnsureDirMode.
// See AGENTS.md, "The chmod tolerance".
//
// The allowlist prints on every run, and an entry that matches nothing fails the run,
// so a rename cannot leave a stale hole. Same shape as the image-pin exceptions.

import { readFileSync } from 'node:fs';
import { workingFiles } from './checkTargets.mjs';

/**
 * Files allowed to call os.Chmod directly, with the reason. An entry that matches
 * nothing fails the run, so the list cannot rot.
 */
const ALLOWED = [
  { file: 'pkg/managedfile/writable.go', reason: 'EnsureWritable is the helper' },
  { file: 'pkg/managedfile/dirmode.go', reason: 'EnsureDirMode is the helper' },
];

const PATTERNS = ['apps/**/*.go', 'services/**/*.go', 'pkg/**/*.go', 'cli/**/*.go'];
const explicit = (process.argv.slice(2) ?? []).filter((arg) => !arg.startsWith('-'));
const files = explicit.length > 0 ? explicit : workingFiles(PATTERNS);

const CALL = /\bos\.(?:Chmod|Lchmod)\s*\(/;
const allowed = new Map(ALLOWED.map((entry) => [entry.file, entry]));
let problems = 0;

for (const file of files) {
  if (file.endsWith('_test.go') || !file.endsWith('.go')) continue;
  let source;
  try {
    source = readFileSync(file, 'utf8');
  } catch {
    continue;
  }
  const hit = source.split('\n').findIndex((line) => CALL.test(line));
  if (hit < 0) continue;
  if (allowed.has(file)) {
    allowed.get(file).seen = true;
    continue;
  }
  console.log(
    `${file}:${hit + 1}: calls os.Chmod directly. Use managedfile.EnsureWritable or ` +
      'managedfile.EnsureDirMode: a container-owned directory refuses chmod forever, ' +
      'and returning that error fails the pass.',
  );
  problems++;
}

for (const entry of allowed.values()) {
  if (entry.seen) continue;
  console.log(`stale entry: ${entry.file} no longer calls os.Chmod. Update the table.`);
  problems++;
}

console.log(`chmod is owned by: ${ALLOWED.map((entry) => `${entry.file} (${entry.reason})`).join(', ')}`);

if (problems > 0) {
  console.log(`\n${problems} problem(s). The foreign-uid tolerance lives in pkg/managedfile.`);
  process.exit(1);
}
