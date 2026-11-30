// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { canReveal, rotateAllowed, type Descriptor } from '../clientAccess';

/**
 * The reveal door, asserted as data.
 *
 * The panel used to gate its Reveal button on `!revealed` for every policy, so a
 * credential declared `always` that had already been shown once rendered no
 * button, no value, and no explanation. Terminus hit that: its password cannot
 * rotate, so the operator was left holding a secret the UI would not print and
 * nothing to click. The policy is a declaration the app makes, and the panel has
 * to honour all three values of it, not the two it happened to need first.
 */

function cred(over: Partial<Descriptor> = {}): Descriptor {
	return {
		secret: 'password',
		label: 'Sign-in password',
		reveal: 'once',
		rotate: 'bloud',
		reaches: 'the app',
		snippet: 'url-and-password',
		revealed: false,
		published: true,
		revokesSessions: false,
		...over
	};
}

describe('canReveal', () => {
	it('offers the reveal before the one window is spent', () => {
		expect(canReveal(cred())).toBe(true);
	});

	it('closes the door on a spent once reveal', () => {
		expect(canReveal(cred({ revealed: true }))).toBe(false);
	});

	it('keeps the door open on an always credential already revealed', () => {
		// The regression this file exists for.
		expect(canReveal(cred({ reveal: 'always', revealed: true }))).toBe(true);
	});

	it('never reveals a credential declared never', () => {
		expect(canReveal(cred({ reveal: 'never' }))).toBe(false);
		expect(canReveal(cred({ reveal: 'never', revealed: true }))).toBe(false);
	});

	it('reveals nothing the app stopped publishing', () => {
		expect(canReveal(cred({ published: false }))).toBe(false);
	});
});

describe('rotateAllowed', () => {
	it('offers rotation to Bloud-owned and provider-owned values', () => {
		expect(rotateAllowed(cred({ rotate: 'bloud' }))).toBe(true);
		expect(rotateAllowed(cred({ rotate: 'provider' }))).toBe(true);
	});

	it('offers no rotation for a fixed credential', () => {
		// Terminus: reveal always, rotate none. The reveal is the only door,
		// which is exactly why canReveal must not close it.
		expect(rotateAllowed(cred({ rotate: 'none' }))).toBe(false);
	});
});
