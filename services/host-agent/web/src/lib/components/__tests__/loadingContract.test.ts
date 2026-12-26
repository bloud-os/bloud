// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The loading contract for #292.
 *
 * The initial load used to be a circular spinner on an empty canvas for two
 * seconds, and on a cold start four. Nothing about that state is caught by a
 * test that only looks at the settled page, and it is exactly the kind of thing
 * that comes back the next time a route grows a fetch: a loading branch, a
 * spinner, and a page that has no shape until the data lands.
 *
 * So the contract is asserted against the source, the same way the dialog
 * contract is. It checks that the bootstrapping state draws the shell, that the
 * blocks stay out of the accessibility tree while a real status stays in it.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const layout = read('routes/+layout.svelte');
const shell = read('lib/components/LoadingShell.svelte');

describe('the layout no longer has a bare spinner', () => {
	it('draws the shell while the session is being read', () => {
		expect(layout).toMatch(/session\.current\.status === 'bootstrapping'\}\s*<!--[\s\S]*?<LoadingShell \/>/);
	});

	it('draws the dashboard shell only for a route that is the dashboard', () => {
		// The shell is a top bar, a header, and a grid. Settings and the developer
		// graph are none of those, so they must not be shown one while they load.
		expect(layout).toMatch(/\{#if dashboardRoute\}\s*<LoadingShell \/>/);
	});

	it('keeps no spinner of its own', () => {
		expect(layout).not.toMatch(/class="spinner"/);
		expect(layout).not.toMatch(/\.spinner\s*\{/);
	});

	it('still gives the setup wizard the last word', () => {
		// The skeleton must not swallow the state the session read can answer
		// with. A route that rendered early would have read admin rights as "not
		// an admin" and bounced Settings to Home.
		expect(layout).toContain('session.current.setupRequired');
		expect(layout).toContain('{@render children()}');
	});
});

describe('LoadingShell', () => {
	it('hides the blocks and announces the wait', () => {
		// A skeleton is decoration: read out loud it is "image, image, image".
		// The status paragraph is the part a screen reader should hear.
		expect(shell).toContain('aria-hidden="true"');
		expect(shell).toMatch(/role="status"/);
		expect(shell).toMatch(/class="visually-hidden"/);
	});

	it('draws the three parts of the shell it claims to', () => {
		for (const part of ['next-topbar', 'page-header', 'LoadingGrid']) {
			expect(shell, `missing ${part}`).toContain(part);
		}
	});

	it('draws the narrow-screen tab bar instead of desktop navigation', () => {
		expect(shell).toContain('next-tabbar');
		expect(shell).toMatch(/@media \(max-width: 900px\)[\s\S]*\.next-navpill\s*\{\s*display: none;/);
	});
});

describe('skeleton primitives stay out of the accessibility tree', () => {
	it.each(['LoadingShell.svelte', 'LoadingGrid.svelte', 'Skeleton.svelte'])(
		'%s keeps its blocks out of the accessibility tree',
		(file) => {
			const source = read(`lib/components/${file}`);
			if (file === 'Skeleton.svelte') {
				// The primitive has no tree of its own; every caller wraps it in an
				// aria-hidden container. What it must not do is animate forever for a
				// reader who asked for no motion.
				expect(source).toContain('prefers-reduced-motion');
				return;
			}
			expect(source, `${file} must hide its skeleton`).toContain('aria-hidden="true"');
		}
	);
});
