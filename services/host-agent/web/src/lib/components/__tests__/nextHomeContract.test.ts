// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The next-look Home screen's source contract: the route branches on the UI
 * mode, the attention banner links to the app's logs, a running tile opens
 * the app in a new tab while a right-click opens the app sheet, and every
 * component reads theme tokens instead of literal colours.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const SCREEN = read('lib/components/NextHome.svelte');
const LAUNCHER = read('lib/components/NextHomeLauncher.svelte');
const SERVER = read('lib/components/NextHomeServerCard.svelte');
const ACTIVITY = read('lib/components/NextHomeActivity.svelte');
const ROUTE = read('routes/+page.svelte');

describe('next-look Home route', () => {
	it('renders the next Home only when the home screen is in next mode', () => {
		expect(ROUTE).toContain("import NextHome from '$lib/components/NextHome.svelte'");
		expect(ROUTE).toContain("import HomeView from '$lib/components/HomeView.svelte'");
		expect(ROUTE).toContain("screenUiMode('home', uiMode.current)");
		expect(ROUTE).toMatch(/\{#if screenMode === 'next'\}\s*<NextHome \/>/);
		expect(ROUTE).toMatch(/\{:else\}\s*<HomeView \/>/);
	});
});

describe('next-look Home header', () => {
	it('greets the signed-in user, shows the address, and links to the catalog', () => {
		expect(SCREEN).toContain('greetingLine(new Date(), user.current?.username ?? \'\')');
		expect(SCREEN).toContain('const publicUrl = usePublicUrl()');
		expect(SCREEN).toContain('href={resolve(\'/catalog\')}');
		expect(SCREEN).toContain('Copy address');
	});

	it('shows the health chip and one attention banner per app', () => {
		expect(SCREEN).toContain('healthChip(attention.length)');
		expect(SCREEN).toContain('{#each attention as app (app.catalog_id)}');
		expect(SCREEN).toContain('needs a hand');
		expect(SCREEN).toContain('Take a look');
		expect(SCREEN).toContain("resolve('/logs')}?app=${encodeURIComponent(app.catalog_id)}");
	});
});

describe('next-look Home cards', () => {
	it('opens an app in a new tab and the shared sheet from a right-click', () => {
		expect(LAUNCHER).toContain('getAppUrl(app.catalog_id)');
		expect(LAUNCHER).toContain('target="_blank"');
		expect(LAUNCHER).toContain('oncontextmenu={(event) => openSheetFromContextMenu(event, app)}');
		expect(LAUNCHER).toContain('appSheet.open(app.catalog_id)');
		expect(LAUNCHER).toContain('title="Add an app"');
		expect(LAUNCHER).toContain('{apps.length} installed');
	});

	it('polls the Server card from the store and shows the empty activity state', () => {
		expect(SCREEN).toContain("startWidgetPoll('status')");
		expect(SCREEN).toContain("startWidgetPoll('storage')");
		expect(SCREEN).toContain("startWidgetPoll('health')");
		expect(SERVER).toContain('formatUptime(status.uptime)');
		expect(SERVER).toContain('formatRelativeTime(status.lastCheck, Date.now())');
		expect(SERVER).toContain('Storage for apps');
		expect(ACTIVITY).toContain('Nothing has changed yet.');
		expect(ACTIVITY).toContain('activityRows(history, live, Date.now())');
		expect(SCREEN).toContain('history={statusValue?.recentActivity ?? []}');
		expect(SCREEN).toContain('live={liveActivity.current}');
	});

	it('keeps every colour on a theme token', () => {
		for (const source of [SCREEN, LAUNCHER, SERVER, ACTIVITY]) {
			expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
			expect(source).toContain('var(--color-');
		}
	});
});
