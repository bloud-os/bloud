// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The settings slice and its views.
 *
 * The slice holds confirmed values only, and that is the property a settle
 * predicate depends on. The views are the other half of the split: they return
 * the pending claim, and they report `pending` for a write rather than for a
 * background read, so a refresh never disables a form.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { dispatch, getState } from '../kernel';
import { settingsLoaded, settingsReadFailed, settingsReadStarted } from '../actions';
import { commandStarted } from '../actions';
import { commandKey } from '../reducers/commands';
import { initialSettings } from '../reducers/settings';
import { aiView, publicUrlView, timezoneView } from '../selectors';
import { resetStore } from './harness';
import type { AISettings } from '$lib/clients/settingsClient';

beforeEach(() => {
	resetStore();
});

describe('the settings slice', () => {
	it('starts with every resource idle and empty', () => {
		expect(initialSettings.publicUrl).toEqual({ phase: 'idle', value: null, error: '', readAt: 0 });
		expect(initialSettings.ai.value).toBeNull();
	});

	it('records a loaded value as confirmed', () => {
		dispatch(settingsLoaded({ field: 'publicUrl', value: 'https://bloud.example.com', at: 42 }));

		expect(getState().settings.publicUrl).toEqual({
			phase: 'ready',
			value: 'https://bloud.example.com',
			error: '',
			readAt: 42
		});
	});

	it('keeps the last good value while a read runs and when it fails', () => {
		dispatch(settingsLoaded({ field: 'timezone', value: 'Europe/Berlin', at: 1 }));

		dispatch(settingsReadStarted({ field: 'timezone' }));
		expect(getState().settings.timezone.phase).toBe('loading');
		expect(getState().settings.timezone.value).toBe('Europe/Berlin');

		dispatch(settingsReadFailed({ field: 'timezone', error: 'network down' }));
		expect(getState().settings.timezone.phase).toBe('error');
		expect(getState().settings.timezone.value).toBe('Europe/Berlin');
		expect(getState().settings.timezone.error).toBe('network down');
	});

});

/** Put a pending claim on a resource without running an operation. */
function claim(key: string, optimistic: Parameters<typeof commandStarted>[0]['optimistic']): void {
	dispatch(commandStarted({ key, kind: 'convergence', at: Date.now(), optimistic }));
}

afterEach(() => {
	vi.useRealTimers();
});

describe('the settings views', () => {
	it('shows the claim over the confirmed value while a write is pending', () => {
		dispatch(settingsLoaded({ field: 'publicUrl', value: 'https://old.example', at: 1 }));
		claim(commandKey('settings', 'publicUrl'), {
			kind: 'settings.publicUrl',
			key: 'instance',
			value: { url: 'https://new.example' }
		});

		const view = publicUrlView(getState());
		expect(view.value).toBe('https://new.example');
		expect(view.confirmed).toBe('https://old.example');
		expect(view.pending).toBe(true);
	});

	it('is not pending for a read, only for a write with a claim', () => {
		dispatch(settingsReadStarted({ field: 'timezone' }));

		expect(timezoneView(getState()).pending).toBe(false);
	});

	it('stops showing a claim that confirmed state already carries', () => {
		dispatch(settingsLoaded({ field: 'timezone', value: 'Europe/Berlin', at: 1 }));
		claim(commandKey('settings', 'timezone'), {
			kind: 'settings.timezone',
			key: 'instance',
			value: { zone: 'Europe/Berlin' }
		});

		const view = timezoneView(getState());
		expect(view.value).toBe('Europe/Berlin');
		expect(view.confirmed).toBe('Europe/Berlin');
	});

	it('projects a capability claim over the confirmed pool', () => {
		const before: AISettings = {
			endpoints: [{ id: 'ep-1', name: 'Main', baseUrl: 'https://a.example/v1', hasApiKey: false }],
			capabilities: { inference: {}, transcription: {}, embeddings: {}, tts: {} }
		};
		const after: AISettings = {
			...before,
			capabilities: { ...before.capabilities, embeddings: { endpointId: 'ep-1', model: 'm' } }
		};
		dispatch(settingsLoaded({ field: 'ai', value: before, at: 1 }));
		claim(commandKey('settings', 'ai:capability:embeddings'), {
			kind: 'settings.ai',
			key: 'instance',
			value: { settings: after, write: 'capabilities' }
		});

		expect(aiView(getState()).value?.capabilities.embeddings.model).toBe('m');
		expect(aiView(getState()).confirmed?.capabilities.embeddings).toEqual({});
	});

	it('never writes a claim into the slice a settle predicate reads', () => {
		dispatch(settingsLoaded({ field: 'ai', value: ai('gpt'), at: 1 }));
		claim(commandKey('settings', 'ai:capability:inference'), {
			kind: 'settings.ai',
			key: 'instance',
			value: { settings: ai('gpt-claimed'), write: 'capabilities' }
		});

		expect(getState().settings.ai.value?.capabilities.inference.model).toBe('gpt');
	});

	it('returns the confirmed value once the claim is dropped', () => {
		dispatch(settingsLoaded({ field: 'publicUrl', value: 'https://confirmed.example', at: 1 }));

		expect(publicUrlView(getState()).value).toBe('https://confirmed.example');
		expect(publicUrlView(getState()).pending).toBe(false);
	});
});

function ai(model: string): AISettings {
	return {
		endpoints: [{ id: 'ep-1', name: 'Main', baseUrl: 'https://ai.example/v1', hasApiKey: false }],
		capabilities: {
			inference: { endpointId: 'ep-1', model },
			transcription: {},
			embeddings: {},
			tts: {}
		}
	};
}
