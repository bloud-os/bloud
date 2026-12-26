// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

/**
 * Source contracts for the next-look primitives.
 *
 * The web unit suite runs without a DOM, so these assert the behavior written
 * into each component: the sheet's dialog semantics and focus lifecycle, the
 * segmented control's selection, and that every primitive draws from tokens.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const NEXT = join(SRC, 'lib/next');
const read = (name: string) => readFileSync(join(NEXT, name), 'utf8');

const PRIMITIVES = [
	'Panel.svelte',
	'Chip.svelte',
	'StatusDot.svelte',
	'Sheet.svelte',
	'Segmented.svelte',
	'EmptyState.svelte',
	'NextAppSheet.svelte',
	'NextSearch.svelte'
].sort();


describe('shared primitives', () => {
	it('adds the icon names the next-look screens need', () => {
		const source = readFileSync(join(SRC, 'lib/components/Icon.svelte'), 'utf8');
		for (const name of ['logs', 'chevron-right', 'chevron-down', 'chevron-up', 'download']) {
			expect(source).toContain(name);
		}
	});

	it('offers the reference button variants and block width', () => {
		const source = readFileSync(join(SRC, 'lib/components/Button.svelte'), 'utf8');
		for (const variant of ['primary', 'accent', 'ghost', 'soft', 'danger']) {
			expect(source).toContain(`variant === '${variant}'`);
		}
		expect(source).toMatch(/block\?: boolean/);
	});
});

describe('next-look primitives', () => {
	it('ships the shared component set', () => {
		expect(readdirSync(NEXT).filter((f) => f.endsWith('.svelte')).sort()).toEqual(PRIMITIVES);
	});

	it.each(PRIMITIVES)('%s reads theme tokens and has no literal colours', (file) => {
		const source = read(file);
		expect(source).toContain('var(--color-');
		expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
	});
});

describe('Sheet', () => {
	const source = read('Sheet.svelte');

	it('exposes dialog semantics and names itself from the body heading', () => {
		expect(source).toMatch(/role="dialog"/);
		expect(source).toMatch(/aria-modal="true"/);
		expect(source).toMatch(/aria-labelledby=\{labelledBy\}/);
		expect(source).toMatch(/aria-hidden=\{!open\}/);
	});

	it('closes from Escape, the close button, and the scrim', () => {
		expect(source).toMatch(/function handleKeydown/);
		expect(source).toContain("event.key === 'Escape'");
		expect(source).toMatch(/addEventListener\('keydown', handleKeydown\)/);
		expect(source).toMatch(/onclick=\{onclose\}/);
		expect(source).toMatch(/onclick=\{\(event\) => event\.target === event\.currentTarget && onclose\(\)\}/);
		expect(source).toMatch(/aria-label="Close"/);
	});

	it('lands focus inside on open and returns it to the trigger on close', () => {
		expect(source).toMatch(/const trigger = document\.activeElement/);
		expect(source).toMatch(/focusFirstControl/);
		expect(source).toMatch(/\[data-autofocus\]/);
		expect(source).toMatch(/trigger\.focus\(\)/);
		expect(source).toMatch(/focusableWithin/);
		expect(source).toMatch(/function trapTab/);
	});

	it('locks page scroll while open and releases it on close', () => {
		expect(source).toMatch(/document\.body\.style\.overflow = 'hidden'/);
		expect(source).toMatch(/document\.body\.style\.overflow = ''/);
	});

	it('fits a phone width without horizontal overflow', () => {
		expect(source).toContain('width: min(500px, calc(100vw - 28px))');
		expect(source).toMatch(/@media \(max-width: 900px\)/);
		expect(source).toMatch(/width: 100%/);
	});
});

describe('Segmented', () => {
	const source = read('Segmented.svelte');

	it('marks the selected option and exposes the group label', () => {
		expect(source).toMatch(/role="group"/);
		expect(source).toMatch(/aria-label=\{label\}/);
		expect(source).toMatch(/aria-pressed=\{option\.value === value\}/);
	});

	it('selects an option and reports the change', () => {
		expect(source).toMatch(/value = \$bindable/);
		expect(source).toMatch(/function select/);
		expect(source).toMatch(/onchange\?\.\(next\)/);
		expect(source).toMatch(/onclick=\{\(\) => select\(option\.value\)\}/);
	});

	it('keeps a 44px tap target on phone widths', () => {
		expect(source).toMatch(/min-height: 38px/);
		expect(source).toMatch(/@media \(max-width: 900px\)/);
		expect(source).toMatch(/min-height: 44px/);
	});
});

describe('Chip, StatusDot, and EmptyState', () => {
	it('Chip renders a button that states its pressed state and has a phone tap target', () => {
		const source = read('Chip.svelte');
		expect(source).toMatch(/type = 'button'/);
		expect(source).toMatch(/aria-pressed=\{active\}/);
		expect(source).toMatch(/@media \(max-width: 900px\)/);
		expect(source).toMatch(/min-height: 44px/);
	});

	it('StatusDot is hidden from assistive technology and names every tone', () => {
		const source = read('StatusDot.svelte');
		expect(source).toMatch(/aria-hidden="true"/);
		for (const tone of ['ok', 'warn', 'bad']) {
			expect(source).toContain(`.dot.${tone}`);
		}
	});

	it('EmptyState shows its optional description only when one is given', () => {
		const source = read('EmptyState.svelte');
		expect(source).toMatch(/\{#if description\}/);
		expect(source).toMatch(/\{title\}/);
	});
});

describe('interactive primitives', () => {
	it.each(['Chip.svelte', 'Segmented.svelte', 'Panel.svelte', 'EmptyState.svelte'])(
		'%s stays inside a narrow viewport',
		(file) => {
			expect(read(file)).toMatch(/max-width|width: 100%|calc\(100vw/);
		}
	);
});

describe('derived app presentation', () => {
	const advancedList = readFileSync(join(SRC, 'lib/components/AdvancedAppList.svelte'), 'utf8');
	const installModal = readFileSync(join(SRC, 'lib/components/AppInstallModal.svelte'), 'utf8');
	const sheet = read('NextAppSheet.svelte');

	it('shows the installed empty state only when every app list is empty', () => {
		expect(advancedList).toContain('{#if apps.length === 0}');
		expect(advancedList).toContain('{apps.length} {apps.length === 1');
	});

	it('does not offer a direct install retry for a derived app', () => {
		expect(sheet).toMatch(
			/\{#if admin\.current && !installed\?\.derived\}\s*<div class="foot-row">\s*<Button variant="accent" onclick=\{handleInstall\}>Try again<\/Button>/,
		);
	});

	it('loads metadata for an installed derived app that the catalog hides', () => {
		expect(sheet).toContain("import { fetchAppMetadata } from '$lib/clients/catalog'");
		expect(sheet).toContain('sheetApp(appId, catalogData.current.byId, fetchedMeta)');
		expect(sheet).toMatch(/installedApps\.current\.some\(\(entry\) => entry\.catalog_id === id\)/);
		expect(sheet).toContain('fetchAppMetadata(id)');
	});

	it('replaces the retry action for a derived app with the automatic message', () => {
		expect(installModal).toMatch(
			/\{#if app\.derived\}\s*<p class="derived-note">Bloud tries again automatically\.<\/p>\s*\{:else\}/,
		);
	});
});
