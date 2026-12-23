// SPDX-License-Identifier: AGPL-3.0-only
import { settingsLoaded, settingsReadFailed, settingsReadStarted } from '../actions';
import type { SettingsField, SettingsLoadedPayload } from '../reducers/settings';
import { dispatch } from '../kernel';
import { messageOf } from '$lib/utils/error';

/** Read a setting and record it as confirmed. A quiet read on failure: no state. */
export async function readInto<T>(
	read: () => Promise<T>,
	loaded: (value: T) => SettingsLoadedPayload
): Promise<T> {
	const value = await read();
	dispatch(settingsLoaded(loaded(value)));
	return value;
}

/** Read a setting for a form: a failure is visible, and the last value is kept. */
export async function loadInto<T>(
	field: SettingsField,
	read: () => Promise<T>,
	loaded: (value: T) => SettingsLoadedPayload
): Promise<T> {
	dispatch(settingsReadStarted({ field }));
	try {
		return await readInto(read, loaded);
	} catch (err) {
		dispatch(settingsReadFailed({ field, error: messageOf(err) }));
		throw err;
	}
}
