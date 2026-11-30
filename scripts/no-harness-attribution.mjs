// SPDX-License-Identifier: AGPL-3.0-only
//
// no-harness-attribution: fail a commit message that credits a coding agent.
// The constraint and the rules are in docs/guides/validation.md.
//
//   node scripts/no-harness-attribution.mjs                 # the range this branch carries
//   node scripts/no-harness-attribution.mjs <range>         # an explicit git range
//   node scripts/no-harness-attribution.mjs --all           # every commit reachable
//   node scripts/no-harness-attribution.mjs --message-file <path>  # one message, before it commits

import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';

// HARNESS is the table rule 1 and rule 2 read. A new agent on the market is one
// entry, and the entry carries its own pattern so a name that is a common word
// (`pi`) is matched only where a credit would put it.
const HARNESS = [
  { name: 'Claude', pattern: /claude|anthropic/i },
  { name: 'Copilot', pattern: /copilot/i },
  { name: 'Cursor', pattern: /cursor/i },
  { name: 'Codex', pattern: /\bcodex\b/i },
  { name: 'ChatGPT', pattern: /chatgpt|openai/i },
  { name: 'Gemini', pattern: /\bgemini\b|\bbard\b/i },
  { name: 'Windsurf', pattern: /windsurf|codeium/i },
  { name: 'Aider', pattern: /\baider\b/i },
  { name: 'Devin', pattern: /\bdevin\b/i },
  { name: 'opencode', pattern: /opencode/i },
  { name: 'Amazon Q', pattern: /amazon[\s-]?q\b/i },
  { name: 'Tabnine', pattern: /tabnine/i },
  { name: 'Sourcegraph', pattern: /sourcegraph|codegraph|\bamp\b/i },
  { name: 'pi', pattern: /\bpi\b|pi-coding-agent|pi-subagents/i },
  { name: 'Zed', pattern: /\bzed\b/i },
];

// CREDIT_KEYS is rule 1's scope: the trailers that name a second author. It
// carries the hyphenated spellings git itself writes and the prose ones a
// hand-written message tends to use.
const CREDIT_KEYS = /^(co-authored|co-developed|co-authored-by|co-developed-by|co-authoredby|signed-off-by|contributed-by|authored-by|co-written-by|also-by)\s*:\s*(.+)$/i;

// GENERATION is rule 2's frame: a line that says something made this commit.
// The frame is required, so `Settings → AI: point Bloud at an OpenAI-compatible
// server` stays legal while `Generated with Claude Code` does not.
const GENERATION = /generated with|created with|written with|made with|authored with|assisted by|powered by|produced by|scaffolded with|co-authored by|written by|implemented by/i;

// ROBOT is the signature block an agent appends with no words at all.
const ROBOT = /🤖|🦾/u;

function git(args) {
  const out = spawnSync('git', args, { encoding: 'utf8' });
  return { ok: out.status === 0, out: out.stdout.trim(), err: out.stderr.trim() };
}

// defaultRange is what this branch carries: everything the default branch does
// not already have. A push to that branch leaves nothing, so the check falls
// back to the commit being pushed, which is the only one that changed.
function defaultRange() {
  for (const base of ['origin/main', 'origin/master', 'main', 'master']) {
    const probe = git(['rev-parse', '--verify', '--quiet', base]);
    if (!probe.ok) continue;
    const count = git(['rev-list', '--count', `${base}..HEAD`]);
    if (count.ok && count.out !== '0') return `${base}..HEAD`;
    const previous = git(['rev-parse', '--verify', '--quiet', 'HEAD~1']);
    if (previous.ok) return 'HEAD~1..HEAD';
    return 'HEAD';
  }
  const previous = git(['rev-parse', '--verify', '--quiet', 'HEAD~1']);
  return previous.ok ? 'HEAD~1..HEAD' : 'HEAD';
}

// commits returns { sha, subject, body } for every commit in the range. The
// two NUL separators are safe: a commit message cannot contain one.
function commits(range) {
  const format = '--format=%H%x00%s%x00%B%x00';
  const out = git(['log', '--no-merges', format, range]);
  if (!out.ok) {
    // A range with no commits is a valid, empty answer: `git log` exits 0 and
    // prints nothing. A failure here is a bad range, and silence would hide it.
    throw new Error(`git log ${range} failed: ${out.err}`);
  }
  const fields = out.out.split('\u0000');
  const found = [];
  for (let i = 0; i + 2 < fields.length; i += 3) {
    const sha = fields[i].trim();
    if (!sha) continue;
    found.push({ sha, subject: fields[i + 1], body: fields[i + 2] });
  }
  return found;
}

// offences returns every line in one message that breaks a rule.
function offences(message) {
  const found = [];
  for (const raw of message.split('\n')) {
    const line = raw.trim();
    if (!line) continue;

    const credit = line.match(CREDIT_KEYS);
    if (credit) {
      const value = credit[2];
      for (const agent of HARNESS) {
        if (agent.pattern.test(value)) {
          found.push({ line, agent: agent.name, rule: 'a credit trailer names a coding agent' });
          break;
        }
      }
      continue;
    }

    if (ROBOT.test(line)) {
      found.push({ line, agent: 'robot emoji', rule: 'a signature block credits a tool' });
      continue;
    }

    if (!GENERATION.test(line)) continue;
    for (const agent of HARNESS) {
      if (agent.pattern.test(line)) {
        found.push({ line, agent: agent.name, rule: 'a line announces that a tool generated this commit' });
        break;
      }
    }
  }
  return found;
}

function report(failures, range) {
  console.error(`no-harness-attribution: ${failures.length} commit message(s) credit a coding agent in ${range}`);
  for (const { sha, subject, offence } of failures) {
    console.error(`  ${sha.slice(0, 7)}  ${subject}`);
    console.error(`    line: ${offence.line}`);
    console.error(`    rule: ${offence.rule} (${offence.agent})`);
  }
  console.error('  A commit names the person who stands behind it. Remove the credit and the');
  console.error('  signature block; the work is the same commit without them.');
}

function main(argv) {
  const args = argv.slice(2);
  const messageAt = args.indexOf('--message-file');
  if (messageAt >= 0) {
    const path = args[messageAt + 1];
    if (!path) {
      console.error('no-harness-attribution: --message-file needs a path');
      return 2;
    }
    let message;
    try {
      message = readFileSync(path, 'utf8');
    } catch (err) {
      console.error(`no-harness-attribution: cannot read ${path}: ${err.message}`);
      return 2;
    }
    const found = offences(message);
    if (found.length === 0) {
      console.log('no-harness-attribution: the message credits no coding agent');
      return 0;
    }
    report([{ sha: '0000000', subject: path, offence: found[0] }], path);
    for (const extra of found.slice(1)) console.error(`    line: ${extra.line}`);
    return 1;
  }

  const range = args.includes('--all') ? '--all' : args[0] || defaultRange();
  let found;
  try {
    found = commits(range);
  } catch (err) {
    console.error(`no-harness-attribution: ${err.message}`);
    return 2;
  }

  const failures = [];
  for (const commit of found) {
    for (const offence of offences(commit.body)) {
      failures.push({ sha: commit.sha, subject: commit.subject, offence });
    }
  }

  if (failures.length > 0) {
    report(failures, range);
    return 1;
  }
  console.log(`no-harness-attribution: ${found.length} commit(s) in ${range} credit no coding agent`);
  if (process.env.BLOUD_HARNESS_VERBOSE === '1') {
    console.log(`  refuses: ${HARNESS.map((a) => a.name).join(', ')}`);
  }
  return 0;
}

process.exit(main(process.argv));
