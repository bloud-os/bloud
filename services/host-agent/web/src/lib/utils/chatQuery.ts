// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The one-shot prompt the top search hands to Chat through `?q=`.
 *
 * Chat reads the prompt once, sends it, and drops the parameter so a reload
 * cannot send it again. The helper stays free of SvelteKit so a unit test can
 * cover the decoding and the removal without a router.
 */

export const CHAT_QUERY_PARAM = 'q';
export const CHAT_SESSION_PARAM = 'session';

export interface ChatQuery {
	/** The decoded, trimmed prompt, or an empty string when no prompt arrived. */
	prompt: string;
	/** True when the address carried the parameter, even with an empty value. */
	found: boolean;
	/** The search string with the prompt removed, or null when none was present. */
	clearedSearch: string | null;
}

export function readChatQuery(search: string): ChatQuery {
	const params = new URLSearchParams(search);
	if (!params.has(CHAT_QUERY_PARAM)) {
		return { prompt: '', found: false, clearedSearch: null };
	}
	const prompt = (params.get(CHAT_QUERY_PARAM) ?? '').trim();
	params.delete(CHAT_QUERY_PARAM);
	params.delete(CHAT_SESSION_PARAM);
	const rest = params.toString();
	return { prompt, found: true, clearedSearch: rest ? `?${rest}` : '' };
}

export function readChatSession(search: string): string {
	return (new URLSearchParams(search).get(CHAT_SESSION_PARAM) ?? '').trim();
}
