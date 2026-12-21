// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The removal confirmation asks what it is about to do with the data.
 *
 * It used to end with one sentence, "Its containers and its data directory
 * are deleted", while the request it sent carried no choice at all and the
 * server kept the data. The copy lied about the behavior. Now the dialog
 * offers keep and delete, and the sentence follows the selection, so the
 * Remove button always acts on what the sentence says.
 *
 * Checked against the source rather than a rendered DOM because the suite
 * has no DOM, and every one of these facts is a literal in the template.
 * Same reasoning as `modalContract.test.ts`.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const source = readFileSync(join(SRC, 'lib/components/UninstallConfirm.svelte'), 'utf8');

// The consequence paragraph, extracted so the copy assertions read against
// the sentence the operator actually sees.
const consequence = source.slice(
	source.indexOf('id="uninstall-consequence"'),
	source.indexOf('</p>', source.indexOf('id="uninstall-consequence"'))
);

describe('UninstallConfirm: the data choice', () => {
	it('defaults to keeping the data', () => {
		expect(source).toMatch(/let dataChoice = \$state<'keep' \| 'delete'>\('keep'\)/);
	});

	it('offers both choices', () => {
		expect(source).toMatch(/bind:group=\{dataChoice\} value="keep"/);
		expect(source).toMatch(/bind:group=\{dataChoice\} value="delete"/);
	});

	it('hands the selected choice to the uninstall callback', () => {
		expect(source).toMatch(/onuninstall\(appName, dataChoice === 'delete'\)/);
	});
});

describe('UninstallConfirm: the consequence copy', () => {
	it('says the data directory is deleted only under the delete choice', () => {
		expect(consequence).toMatch(/\{#if dataChoice === 'delete'\}/);
		expect(consequence).toMatch(/Its containers and its data directory are deleted\./);
	});

	it('says the data directory stays on disk under the keep choice', () => {
		expect(consequence).toMatch(/\{:else\}/);
		expect(consequence).toMatch(/Its data directory stays on disk\./);
	});

	it('never claims the data directory is deleted unconditionally', () => {
		// The old copy sat outside any branch. If the sentence moves back out
		// of the delete branch, this fails.
		const beforeBranch = consequence.slice(0, consequence.indexOf('{#if'));
		expect(beforeBranch).not.toMatch(/data directory/);
	});
});