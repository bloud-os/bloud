// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readChatQuery, readChatSession } from '../chatQuery';

describe('readChatQuery', () => {
	it('decodes and trims the prompt the top search passes', () => {
		expect(readChatQuery('?q=What+is+installed%3F')).toEqual({
			prompt: 'What is installed?',
			found: true,
			clearedSearch: ''
		});
		expect(readChatQuery('?q=%20What%20is%20degraded%3F%20')).toEqual({
			prompt: 'What is degraded?',
			found: true,
			clearedSearch: ''
		});
	});

	it('reports no query when the parameter is absent', () => {
		expect(readChatQuery('')).toEqual({ prompt: '', found: false, clearedSearch: null });
		expect(readChatQuery('?ui=next')).toEqual({
			prompt: '',
			found: false,
			clearedSearch: null
		});
	});

	it('clears an empty prompt parameter too', () => {
		expect(readChatQuery('?q=')).toEqual({ prompt: '', found: true, clearedSearch: '' });
	});

	it('drops the session parameter with a new prompt', () => {
		expect(readChatQuery('?session=s1&q=hello&ui=next')).toEqual({
			prompt: 'hello',
			found: true,
			clearedSearch: '?ui=next'
		});
	});

	it('keeps every other parameter while removing q', () => {
		expect(readChatQuery('?ui=next&q=hello&tab=one')).toEqual({
			prompt: 'hello',
			found: true,
			clearedSearch: '?ui=next&tab=one'
		});
	});

	it('reads the first value when the query repeats q', () => {
		expect(readChatQuery('?q=first&q=second').prompt).toBe('first');
	});
});

describe('readChatSession', () => {
	it('reads the session id and trims it', () => {
		expect(readChatSession('?session=s1')).toBe('s1');
		expect(readChatSession('?session=%20s2%20&ui=next')).toBe('s2');
		expect(readChatSession('')).toBe('');
	});
});
