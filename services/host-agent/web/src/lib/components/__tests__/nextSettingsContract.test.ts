// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The General and Users settings screens' source contract: the routes render
 * the views, reuse the instance and user hooks, and read theme tokens instead
 * of literal colours.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const GENERAL_ROUTE = read('routes/settings/general/+page.svelte');
const USERS_ROUTE = read('routes/settings/users/+page.svelte');
const GENERAL = read('lib/components/NextGeneralSettings.svelte');
const USERS = read('lib/components/NextUsersSettings.svelte');

describe('settings routes', () => {
	it('renders the General view directly', () => {
		expect(GENERAL_ROUTE).toContain(
			"import NextGeneralSettings from '$lib/components/NextGeneralSettings.svelte'"
		);
		expect(GENERAL_ROUTE).toContain('<NextGeneralSettings />');
	});

	it('renders the Users view directly', () => {
		expect(USERS_ROUTE).toContain(
			"import NextUsersSettings from '$lib/components/NextUsersSettings.svelte'"
		);
		expect(USERS_ROUTE).toContain('<NextUsersSettings />');
	});
});

describe('General settings', () => {
	it('reuses the instance hooks, the time zone picker and the copy flow', () => {
		expect(GENERAL).toContain('const url = usePublicUrl()');
		expect(GENERAL).toContain('const zone = useTimezone()');
		expect(GENERAL).toContain('<TimeZonePicker');
		expect(GENERAL).toContain('zone.useSuggestion()');
		expect(GENERAL).toContain('Public address copied to the clipboard.');
	});

	it('shows the built-in names and the restart consent gates', () => {
		expect(GENERAL).toContain('Also reachable');
		expect(GENERAL).toContain('localhost');
		expect(GENERAL).toContain('bloud.local');
		expect(GENERAL).toContain('This restarts your apps');
		expect(GENERAL).toContain('I understand my apps will briefly restart.');
	});
});

describe('Users settings', () => {
	it('reuses the users hook, the row guards and the delete dialog', () => {
		expect(USERS).toContain('const users = useUsers()');
		expect(USERS).toContain('guardUserRow(');
		expect(USERS).toContain('demoteBlocked(guard)');
		expect(USERS).toContain('deleteBlocked(guard)');
		expect(USERS).toContain('<DeleteUserModal');
	});

	it('keeps the field ids and the role controls', () => {
		expect(USERS).toContain('id="new-username"');
		expect(USERS).toContain('id="new-password"');
		expect(USERS).toContain('id="new-role"');
		expect(USERS).toContain('Make Member');
		expect(USERS).toContain('Make Admin');
		expect(USERS).toContain('Create User');
	});
});

describe('settings keep colours on theme tokens', () => {
	it.each([
		['NextGeneralSettings', GENERAL],
		['NextUsersSettings', USERS]
	])('%s names no literal colour', (_name, source) => {
		expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
		expect(source).toContain('var(--color-');
	});
});
