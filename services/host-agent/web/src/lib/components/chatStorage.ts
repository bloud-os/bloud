// SPDX-License-Identifier: AGPL-3.0-only
/** The one browser-stored hint the chat page keeps: the current session id. */

const CURRENT_KEY = 'bloud.chat.current';

export function savedSessionId(): string {
	if (typeof sessionStorage === 'undefined') return '';
	return sessionStorage.getItem(CURRENT_KEY) ?? '';
}

export function rememberSessionId(id: string) {
	if (typeof sessionStorage === 'undefined') return;
	if (id) sessionStorage.setItem(CURRENT_KEY, id);
	else sessionStorage.removeItem(CURRENT_KEY);
}
