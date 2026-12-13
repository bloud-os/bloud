// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Chat client: the message/session types and the session CRUD calls. The page
 * owns the transcript and reads the /api/chat server-sent-events stream
 * directly, so this module only carries the shapes and the REST endpoints.
 */
import { del, get } from './httpClient';

export interface ChatMessage {
	role: 'user' | 'assistant';
	content: string;
}

export interface ChatSession {
	id: string;
	title: string;
	created_at: string;
	updated_at: string;
}

export interface SessionResponse {
	session: ChatSession;
	messages: ChatMessage[];
}

export function listSessions(): Promise<ChatSession[]> {
	return get<ChatSession[]>('/api/chat/sessions');
}

export function getSession(id: string): Promise<SessionResponse> {
	return get<SessionResponse>(`/api/chat/sessions/${encodeURIComponent(id)}`);
}

export function deleteSession(id: string): Promise<{ status: string }> {
	return del<{ status: string }>(`/api/chat/sessions/${encodeURIComponent(id)}`);
}