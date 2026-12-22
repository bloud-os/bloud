// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The client-access load-error contract for #93.
 *
 * The panel used to swallow every list failure: `load()` cleared the
 * descriptors and set no error, and the error box only rendered inside the
 * non-empty-descriptor branch. A failed request therefore left a blank
 * panel, and an admin could not tell "this app publishes no client
 * credentials" from "the request failed".
 *
 * The contract is asserted against the source, the same way the dialog and
 * loading contracts are: the load failure paths must set `error`, the error
 * box must render whenever there is an error (not only when credentials
 * exist), it must announce itself with `role="alert"`, and it must not be
 * nested inside the descriptor branch where a second copy could render.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const panel = read('lib/components/ClientAccessPanel.svelte');

const loadStart = panel.indexOf('async function load()');
const revealStart = panel.indexOf('async function reveal');
const loadBody = panel.slice(loadStart, revealStart);

describe('ClientAccessPanel load() reports every failure', () => {
	it('sets an error on a non-OK response', () => {
		// The list request can answer with an error body or a bare status;
		// either way the panel must say so instead of rendering nothing.
		expect(loadBody, 'load() must not exit without setting error on !res.ok').toMatch(
			/if \(!res\.ok\)\s*\{[\s\S]*?error =/
		);
		expect(loadBody).toContain('Could not load client credentials');
	});

	it('sets an error when the request or the JSON fails', () => {
		expect(loadBody, 'load() catch branch must set error').toMatch(
			/catch\s*\{[\s\S]*?error =/
		);
		expect(loadBody).toContain('Could not reach the host agent.');
	});

	it('clears the stale descriptors on a failure', () => {
		// A failed load must not leave the previous list on screen.
		expect(loadBody).toMatch(/!res\.ok\)\s*\{[\s\S]*?descriptors = \[\];/);
		expect(loadBody).toMatch(/catch\s*\{\s*descriptors = \[\];/);
	});
});

describe('ClientAccessPanel renders the error whenever it has one', () => {
	it('announces the error with role="alert"', () => {
		expect(panel).toMatch(/role="alert"/);
	});

	it('renders the error box before the loading and descriptor branches', () => {
		const errorIdx = panel.indexOf('{#if error}');
		const loadingIdx = panel.indexOf('{#if loading}');
		const descriptorsIdx = panel.indexOf('descriptors.length > 0');
		expect(errorIdx, 'the panel must have an {#if error} block').toBeGreaterThan(-1);
		expect(loadingIdx).toBeGreaterThan(-1);
		expect(descriptorsIdx).toBeGreaterThan(-1);
		// The error box sits above both content branches, so an empty list
		// with a failure still shows the message.
		expect(errorIdx).toBeLessThan(loadingIdx);
		expect(errorIdx).toBeLessThan(descriptorsIdx);
	});

	it('has exactly one error box, so it cannot render twice', () => {
		const blocks = panel.match(/\{#if error\}/g) ?? [];
		expect(blocks).toHaveLength(1);
	});
});