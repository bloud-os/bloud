// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { messageOf } from '../error';

describe('messageOf', () => {
	it('reads the message from an Error', () => {
		expect(messageOf(new Error('boom'))).toBe('boom');
		expect(messageOf(new Error(''))).toBe('');
	});

	it('uses the fallback for an Error with an empty message', () => {
		expect(messageOf(new Error(''), 'Failed to load developer graph')).toBe(
			'Failed to load developer graph'
		);
	});

	it('reads a message-bearing object', () => {
		expect(messageOf({ message: 'refused' })).toBe('refused');
	});

	it('uses the fallback for a plain value when one is given', () => {
		expect(messageOf('no', 'Could not load')).toBe('Could not load');
		expect(messageOf(null, 'Could not load')).toBe('Could not load');
	});

	it('stringifies a plain value when no fallback is given', () => {
		expect(messageOf('no')).toBe('no');
		expect(messageOf(404)).toBe('404');
	});
});
