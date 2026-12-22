// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The client-access load-error contract for #93: a failed list request must
 * show an error, not a blank panel, because an admin has to tell "this app
 * publishes no client credentials" from "the request failed".
 *
 * Asserted against the source, like the dialog and loading contracts: the
 * load failure paths set `error`, the error box renders whenever there is an
 * error, announces itself with `role="alert"`, and is not nested inside the
 * descriptor branch where a second copy could render.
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
