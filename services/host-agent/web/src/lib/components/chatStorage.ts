// SPDX-License-Identifier: AGPL-3.0-only
/** The browser hints the chat page keeps: the active run per session. */

const RUN_PREFIX = 'bloud.chat.run.';
const EVENT_PREFIX = 'bloud.chat.event.';

function runKey(sessionId: string): string {
	return RUN_PREFIX + sessionId;
}

function eventKey(sessionId: string): string {
	return EVENT_PREFIX + sessionId;
}

export function savedRunId(sessionId: string): string {
	if (typeof sessionStorage === 'undefined' || !sessionId) return '';
	return sessionStorage.getItem(runKey(sessionId)) ?? '';
}

export function rememberRunId(sessionId: string, runId: string) {
	if (typeof sessionStorage === 'undefined' || !sessionId) return;
	if (runId) sessionStorage.setItem(runKey(sessionId), runId);
	else sessionStorage.removeItem(runKey(sessionId));
}

export function clearRunId(sessionId: string) {
	if (typeof sessionStorage === 'undefined') return;
	if (sessionId) sessionStorage.removeItem(runKey(sessionId));
}

export function savedLastEventId(sessionId: string): string {
	if (typeof sessionStorage === 'undefined' || !sessionId) return '';
	return sessionStorage.getItem(eventKey(sessionId)) ?? '';
}

export function rememberLastEventId(sessionId: string, id: string) {
	if (typeof sessionStorage === 'undefined' || !sessionId) return;
	if (id) sessionStorage.setItem(eventKey(sessionId), id);
	else sessionStorage.removeItem(eventKey(sessionId));
}

export function clearLastEventId(sessionId: string) {
	if (typeof sessionStorage === 'undefined') return;
	if (sessionId) sessionStorage.removeItem(eventKey(sessionId));
}
