// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Settings slice - the confirmed value of every writable instance setting.
 *
 * This slice holds what the server says, and nothing else. The optimistic value
 * the user is looking at lives in `commands` and a selector projects it over
 * this. That split is what makes the settle predicate honest: a command that
 * asks "has the address changed yet?" reads this slice, so it cannot answer yes
 * with the value it just invented.
 *
 * Each setting is a `Resource`: a phase, a value, an error, and the clock of the
 * last successful read. A failed read keeps the last good value and sets the
 * phase to `error`, because a settings page that blanks itself on a blip is
 * worse than one that shows a stale value and says so.
 */

import type { AISettings } from '$lib/clients/settingsClient';
import type { ManagedUserInfo as ManagedUser } from '$lib/clients/generated/types';
import { SETTINGS_LOADED, SETTINGS_READ_FAILED, SETTINGS_READ_STARTED } from '../actions';
import type { Action, SettingsReadFailedPayload, SettingsReadStartedPayload } from '../actions';
import type { Phase } from './phase';
import { readPayload } from './readPayload';

export type ResourcePhase = Exclude<Phase, 'stale'>;

export interface Resource<T> {
	phase: ResourcePhase;
	/** The confirmed value. Null means nothing has been read yet. */
	value: T | null;
	error: string;
	/** Wall clock of the last successful read. 0 means none. */
	readAt: number;
}

export function idleResource<T>(): Resource<T> {
	return { phase: 'idle', value: null, error: '', readAt: 0 };
}

/** Which resource a read or a load result belongs to. */
export type SettingsField = 'publicUrl' | 'timezone' | 'ai' | 'users';

export interface PublicUrlLoadedPayload {
	field: 'publicUrl';
	value: string;
	at: number;
}

export interface TimezoneLoadedPayload {
	field: 'timezone';
	value: string;
	at: number;
}

export interface AILoadedPayload {
	field: 'ai';
	value: AISettings;
	at: number;
}

export interface UsersLoadedPayload {
	field: 'users';
	value: ManagedUser[];
	at: number;
}

export type SettingsLoadedPayload =
	| PublicUrlLoadedPayload
	| TimezoneLoadedPayload
	| AILoadedPayload
	| UsersLoadedPayload;

export interface SettingsState {
	publicUrl: Resource<string>;
	timezone: Resource<string>;
	/** The AI endpoint pool and the four capability rows, read as one payload. */
	ai: Resource<AISettings>;
	users: Resource<ManagedUser[]>;
}

export const initialSettings: SettingsState = {
	publicUrl: idleResource<string>(),
	timezone: idleResource<string>(),
	ai: idleResource<AISettings>(),
	users: idleResource<ManagedUser[]>()
};

/** One resource, addressed by field, for the three read actions. */
function resourceOf(state: SettingsState, field: SettingsField): Resource<unknown> {
	switch (field) {
		case 'publicUrl':
			return state.publicUrl;
		case 'timezone':
			return state.timezone;
		case 'ai':
			return state.ai;
		default:
			return state.users;
	}
}

/** The same resource, replaced, back in its slice. */
function withResource(
	state: SettingsState,
	field: SettingsField,
	resource: Resource<unknown>
): SettingsState {
	switch (field) {
		case 'publicUrl':
			return { ...state, publicUrl: resource as Resource<string> };
		case 'timezone':
			return { ...state, timezone: resource as Resource<string> };
		case 'ai':
			return { ...state, ai: resource as Resource<AISettings> };
		default:
			return { ...state, users: resource as Resource<ManagedUser[]> };
	}
}

export function settings(state = initialSettings, action: Action): SettingsState {
	switch (action.type) {
		case SETTINGS_READ_STARTED: {
			const { field } = readPayload<SettingsReadStartedPayload>(action);
			// A read keeps the last good value while it runs: a settings page that
			// empties its fields on every refresh is a page that cannot be typed into.
			return withResource(state, field, { ...resourceOf(state, field), phase: 'loading', error: '' });
		}
		case SETTINGS_LOADED: {
			const payload = readPayload<SettingsLoadedPayload>(action);
			return withResource(state, payload.field, {
				phase: 'ready',
				value: payload.value,
				error: '',
				readAt: payload.at
			});
		}
		case SETTINGS_READ_FAILED: {
			const { field, error } = readPayload<SettingsReadFailedPayload>(action);
			const previous = resourceOf(state, field);
			return withResource(state, field, { ...previous, phase: 'error', error });
		}
		default:
			return state;
	}
}
