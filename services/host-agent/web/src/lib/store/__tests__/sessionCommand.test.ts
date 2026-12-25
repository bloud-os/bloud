// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getState } from '../kernel';
import { bootstrapSession } from '../commands/session';
import { FakeServer, jsonResponse, resetStore } from './harness';

/**
 * The session read, at the speed a first visit feels it.
 *
 * The setup read and the identity read are independent, so they go out together,
 * and the anonymous case - the one where there is no dashboard to draw at all -
 * lands in one round trip and hands the browser to the identity provider.
 */


interface Barrier {
	wait(): Promise<void>;
}

/** Resolves only once both reads have begun. */
function barrier(): Barrier {
	let started = 0;
	let release!: () => void;
	const both = new Promise<void>((resolve) => {
		release = resolve;
	});
	return {
		wait: async () => {
			started += 1;
			if (started >= 2) release();
			await Promise.race([
				both,
				new Promise((_, reject) => setTimeout(() => reject(new Error('the second read never started')), 200))
			]);
		}
	};
}

beforeEach(() => {
	resetStore();
	vi.stubGlobal('window', { location: { href: '' }, addEventListener: () => {}, removeEventListener: () => {} });
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('the session read', () => {
	it('asks the setup question and the identity question at the same time', async () => {
		const gate = barrier();
		const server = new FakeServer();
		server.on('GET /api/setup/status', async () => {
			await gate.wait();
			return jsonResponse({ setupRequired: false, authentikReady: true });
		});
		server.on('GET /api/auth/me', async () => {
			await gate.wait();
			return jsonResponse({ id: 1, username: 'admin', role: 'admin' });
		});
		server.install();

		await bootstrapSession();

		expect(getState().session.status).toBe('ready');
		expect(server.calls.map((call) => call.url).sort()).toEqual(['/api/auth/me', '/api/setup/status']);
	});

	it('hands an anonymous visitor to the identity provider', async () => {
		new FakeServer()
			.json('GET /api/setup/status', { setupRequired: false, authentikReady: true })
			.fail('GET /api/auth/me', 401, 'no session')
			.install();

		await bootstrapSession();

		expect(getState().session.status).toBe('anonymous');
		expect(window.location.href).toBe('/auth/login');
	});

	it('shows the setup wizard ahead of an anonymous session', async () => {
		new FakeServer()
			.json('GET /api/setup/status', { setupRequired: true, authentikReady: false })
			.fail('GET /api/auth/me', 401, 'no session')
			.install();

		await bootstrapSession();

		expect(getState().session.status).toBe('anonymous');
		expect(getState().session.setupRequired).toBe(true);
		expect(window.location.href).toBe('');
	});

	it('leaves the session unknown when the host agent cannot answer', async () => {
		new FakeServer()
			.fail('GET /api/setup/status', 503, 'starting')
			.fail('GET /api/auth/me', 503, 'starting')
			.install();

		await bootstrapSession();

		// Still bootstrapping, so the shell stays up rather than reading a failed
		// probe as "nobody is signed in" and bouncing a healthy instance to login.
		expect(getState().session.status).toBe('bootstrapping');
		expect(window.location.href).toBe('');
	});
});
