// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The uninstall confirmation offers a data choice, and the copy it shows is
 * the copy that runs.
 *
 * The dialog used to promise the data directory is deleted no matter what,
 * while the client sent no choice and the endpoint defaulted to keeping it.
 * Checked against the source, not a rendered DOM, because the suite has no
 * DOM and every fact here is a literal in the template. Same reasoning as
 * `modalContract.test.ts`.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const source = readFileSync(join(SRC, 'lib/components/UninstallConfirm.svelte'), 'utf8');

describe('UninstallConfirm', () => {
	it('TestUninstallConfirmCopyMatchesClearDataChoice', () => {
		// Both choices exist, bound to one state variable.
		expect(source).toMatch(/bind:group=\{clearData\}/);
		expect(source).toMatch(/value=\{true\}/);
		expect(source).toMatch(/value=\{false\}/);

		// The consequence text branches on the same variable, so the sentence
		// the operator reads is the behavior that runs.
		expect(source).toMatch(/\{#if clearData\}/);
		expect(source).toMatch(/Its containers and its data directory are deleted\./);
		expect(source).toMatch(/Its containers are deleted\. Its data directory is kept\./);

		// The choice travels with the uninstall call.
		expect(source).toMatch(/onuninstall\(appName, clearData\)/);
	});

	it('keeps the data directory as the default choice', () => {
		// Deleting data is the destructive half; an unchecked default must not
		// choose it.
		expect(source).toMatch(/let clearData = \$state\(false\)/);
	});
});