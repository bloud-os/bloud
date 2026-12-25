// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The client-access load-error contract for #93: a failed list request must
 * show an error, not a blank panel, because an admin has to tell "this app
 * publishes no client credentials" from "the request failed".
 *
 * The requests now go through the store command and the hook, so the failure
 * paths live there and the panel renders the single error box above the list.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const panel = read('lib/components/ClientAccessPanel.svelte');
const hook = read('lib/store/hooks/clientAccess.svelte.ts');

const loadStart = hook.indexOf('async load(');
const revealStart = hook.indexOf('async reveal(');
const loadBody = hook.slice(loadStart, revealStart);

describe('the client-access hook reports every load failure', () => {
	it('sets an error and clears descriptors on a failed result', () => {
		expect(loadBody).toMatch(/if \(!result\.ok\)\s*\{[\s\S]*?descriptors = \[\];[\s\S]*?error = result\.error;/);
	});

	it('uses no raw fetch in the panel', () => {
		expect(panel).not.toMatch(/\bfetch\s*\(/);
		expect(panel).toMatch(/useClientAccess/);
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
		expect(errorIdx).toBeLessThan(loadingIdx);
		expect(errorIdx).toBeLessThan(descriptorsIdx);
	});

	it('has exactly one error box, so it cannot render twice', () => {
		const blocks = panel.match(/\{#if error\}/g) ?? [];
		expect(blocks).toHaveLength(1);
	});
});
