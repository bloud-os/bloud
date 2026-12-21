// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The terminal panel keeps the contract the session manager serves: the frame
 * shapes, the selectors the browser harness reads, and the admin gate.
 *
 * Checked against the source, not a rendered DOM, because the suite has no DOM
 * and every fact here is a literal in the component. Same reasoning as
 * `uninstallConfirm.test.ts`.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const source = readFileSync(join(SRC, 'lib/components/AppTerminal.svelte'), 'utf8');

describe('AppTerminal', () => {
	it('TestAppTerminalExposesTheHarnessSelectors', () => {
		expect(source).toMatch(/data-testid="terminal-app-select"/);
		expect(source).toMatch(/data-testid="terminal-surface"/);
		expect(source).toMatch(/data-testid="terminal-status"/);
		expect(source).toMatch(/data-testid="terminal-drift-notice"/);
	});

	it('TestAppTerminalDriftNoticeNamesTheReconciler', () => {
		expect(source).toMatch(/The reconciler repairs container changes on the next pass\./);
	});

	it('TestAppTerminalIsAdminOnly', () => {
		// The panel renders nothing for a non-admin: the whole markup sits behind
		// the store's admin gate.
		expect(source).toMatch(/const admin = select\(isAdmin\)/);
		expect(source).toMatch(/\{#if admin\.current\}/);
	});

	it('TestAppTerminalUsesTheSessionManagerProtocol', () => {
		// The socket carries no token: the session cookie authenticates it.
		expect(source).toMatch(/\/api\/apps\/\$\{encodeURIComponent\(appName\)\}\/terminal/);
		expect(source).not.toMatch(/token=/);

		// Binary frames are the byte streams, and a text frame carries stdin.
		expect(source).toMatch(/socket\.send\(new TextEncoder\(\)\.encode\(data\)\)/);
		expect(source).toMatch(/binaryType = 'arraybuffer'/);

		// The resize frame matches the server's shape.
		expect(source).toMatch(
			/\{ type: 'resize', cols: term\.cols, rows: term\.rows \}/
		);

		// Exit and error frames drive the status line.
		expect(source).toMatch(/frame\.type === 'exit'/);
		expect(source).toMatch(/frame\.type === 'error'/);
	});

	it('TestAppTerminalFitsOnOpenAndOnResize', () => {
		// The fit runs when the session opens, and the surface size change fits
		// and sends a resize frame after it.
		expect(source).toMatch(/requestAnimationFrame\(doFit\)/);
		expect(source).toMatch(/ws\.onopen[\s\S]*?doFit\(\)/);
		expect(source).toMatch(/new ResizeObserver\(\(\) => doFit\(\)\)/);
		expect(source).toMatch(/function doFit[\s\S]*?fitAddon\.fit\(\);\s*\n\tsendResize\(\)/);
	});

	it('TestAppTerminalClosesAndDisposesOnChange', () => {
		// The session effect cancels or tears down the open session, so an app
		// change or an unmount ends it.
		expect(source).toMatch(/openSession\(appName\)\.then\(/);
		expect(source).toMatch(/cancelled = true;/);
		expect(source).toMatch(/teardown\?\.\(\);/);
		expect(source).toMatch(/return \(\) => \{/);
		expect(source).toMatch(/ws\.close\(\)/);
		expect(source).toMatch(/term\?\.dispose\(\)/);
	});

	it('TestAppTerminalKeepsTimersOutOfTheComponent', () => {
		expect(source).not.toMatch(/setInterval\s*\(/);
		expect(source).not.toMatch(/setTimeout\s*\(/);
	});
});