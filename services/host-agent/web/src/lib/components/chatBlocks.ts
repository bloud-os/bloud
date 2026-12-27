// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The chat transcript block shapes and the mapping from stored Hermes blocks.
 */

export interface ChatBlock {
	id: string;
	type: 'user' | 'assistant' | 'commentary' | 'reasoning' | 'tool' | 'approval' | 'approval_answered';
	text?: string;
	messageId?: string;
	streaming?: boolean;
	toolCallId?: string;
	name?: string;
	tool?: string;
	preview?: string;
	app?: string;
	display?: string;
	icon?: string;
	tier?: string;
	effect?: string;
	command?: string;
	status?: string;
	error?: boolean;
	duration?: number;
	requestId?: string;
	runId?: string;
	title?: string;
	description?: string;
	choices?: string[];
	choice?: string;
	capabilityOff?: boolean;
	reason?: string;
	cancelled?: boolean;
	message?: string;
}

export interface ProxyEvent {
	type?: string;
	id?: string;
	text?: string;
	message_id?: string;
	status?: string;
	tool_call_id?: string;
	name?: string;
	tool?: string;
	preview?: string;
	app?: string;
	display?: string;
	icon?: string;
	tier?: string;
	effect?: string;
	command?: string;
	error?: boolean | string;
	duration?: number;
	request_id?: string;
	run_id?: string;
	title?: string;
	description?: string;
	choices?: string[];
	choice?: string;
	capability_off?: boolean;
	reason?: string;
	message?: string;
	output?: string;
	cancelled?: boolean;
}

export interface StoredBlock {
	id?: string;
	type: string;
	role?: string;
	text?: string;
	tool_call_id?: string;
	name?: string;
	tool?: string;
	preview?: string;
	app?: string;
	display?: string;
	icon?: string;
	tier?: string;
	effect?: string;
	command?: string;
	status?: string;
	error?: boolean;
	duration?: number;
	request_id?: string;
	run_id?: string;
	title?: string;
	description?: string;
	choices?: string[];
	choice?: string;
	capability_off?: boolean;
	reason?: string;
	cancelled?: boolean;
	message?: string;
}

export function firstText(...values: (string | undefined)[]): string | undefined {
	for (const value of values) {
		if (value) return value;
	}
	return undefined;
}

export function inherit<T>(value: T | undefined, fallback: T | undefined): T | undefined {
	return value === undefined ? fallback : value;
}

function storedTextBlock(id: string, type: ChatBlock['type'], text?: string): ChatBlock {
	return { id, type, text: text ?? '' };
}

function storedToolBlock(id: string, block: StoredBlock): ChatBlock {
	return {
		id,
		type: 'tool',
		toolCallId: block.tool_call_id,
		name: block.name,
		tool: firstText(block.tool, block.name),
		preview: block.preview,
		app: block.app,
		display: block.display,
		icon: block.icon,
		tier: block.tier,
		effect: block.effect,
		command: block.command,
		status: block.status || 'completed',
		error: block.error ?? false,
		duration: block.duration
	};
}

function storedApprovalBlock(id: string, block: StoredBlock): ChatBlock {
	return {
		id,
		type: 'approval',
		requestId: block.request_id,
		runId: block.run_id,
		title: block.title,
		description: block.description,
		preview: block.preview,
		command: block.command,
		effect: block.effect,
		choices: block.choices,
		choice: block.choice,
		app: block.app,
		display: block.display,
		icon: block.icon,
		tool: block.tool,
		name: block.name,
		tier: block.tier,
		capabilityOff: block.capability_off,
		reason: block.reason,
		cancelled: block.cancelled
	};
}

export function fromStoredBlock(block: StoredBlock): ChatBlock | null {
	const id = block.id || `${block.type}-${Math.random().toString(36).slice(2)}`;
	const textTypes = ['user', 'assistant', 'commentary', 'reasoning'];
	if (textTypes.includes(block.type)) {
		return storedTextBlock(id, block.type as ChatBlock['type'], block.text);
	}
	if (block.type === 'tool') return storedToolBlock(id, block);
	if (block.type === 'approval') return storedApprovalBlock(id, block);
	if (block.type === 'approval_answered') {
		return { id, type: 'approval_answered', requestId: block.request_id, choice: block.choice };
	}
	return null;
}

export function findStoredTool(blocks: ChatBlock[], event: ProxyEvent): ChatBlock | undefined {
	const callId = event.tool_call_id ?? '';
	return blocks.find((block) => {
		if (block.type !== 'tool') return false;
		if (callId) return block.toolCallId === callId;
		return block.name === event.name && block.status === 'running';
	});
}

export function mergeToolPatch(
	existing: ChatBlock | undefined,
	event: ProxyEvent,
	status: string
): Partial<ChatBlock> {
	const prev: Partial<ChatBlock> = existing ?? {};
	const callId = event.tool_call_id ?? '';
	return {
		toolCallId: firstText(callId, prev.toolCallId),
		name: inherit(event.name, prev.name),
		tool: firstText(event.tool, event.name, prev.tool),
		preview: inherit(event.preview, prev.preview),
		app: inherit(event.app, prev.app),
		display: inherit(event.display, prev.display),
		icon: inherit(event.icon, prev.icon),
		tier: inherit(event.tier, prev.tier),
		effect: inherit(event.effect, prev.effect),
		command: inherit(event.command, prev.command),
		status,
		error: Boolean(event.error),
		duration: inherit(event.duration, prev.duration)
	};
}

export function allowedApprovalChoices(choices?: string[], tier?: string): string[] {
	const out: string[] = [];
	for (const choice of choices ?? []) {
		if (choice === 'always') continue;
		if (choice !== 'once' && choice !== 'session' && choice !== 'deny') continue;
		if (tier === 'destructive' && choice === 'session') continue;
		if (!out.includes(choice)) out.push(choice);
	}
	return out;
}

export function storedBlockMap(blocks: StoredBlock[]): ChatBlock[] {
	const mapped: ChatBlock[] = [];
	const approvals = new Map<string, number>();
	for (const block of blocks) {
		const next = fromStoredBlock(block);
		if (!next) continue;
		if (next.type === 'approval') {
			if (next.requestId) approvals.set(next.requestId, mapped.length);
			mapped.push(next);
			continue;
		}
		if (next.type === 'approval_answered' && next.requestId) {
			const index = approvals.get(next.requestId);
			if (index !== undefined) {
				mapped[index] = { ...mapped[index], choice: next.choice };
				continue;
			}
		}
		mapped.push(next);
	}
	return mapped;
}

export type ChatTranscriptItem =
	| { kind: 'block'; block: ChatBlock; index: number }
	| { kind: 'tool-group'; id: string; blocks: ChatBlock[] };

/** Group consecutive tool calls into one collapsible run. */
export function groupTranscriptBlocks(blocks: ChatBlock[]): ChatTranscriptItem[] {
	const items: ChatTranscriptItem[] = [];
	let group: Extract<ChatTranscriptItem, { kind: 'tool-group' }> | null = null;
	blocks.forEach((block, index) => {
		if (block.type === 'tool') {
			if (!group) {
				group = { kind: 'tool-group', id: `tools-${block.id}`, blocks: [] };
				items.push(group);
			}
			group.blocks.push(block);
			return;
		}
		group = null;
		items.push({ kind: 'block', block, index });
	});
	return items;
}

export function formatDuration(seconds?: number): string {
	if (!seconds || seconds <= 0) return '';
	if (seconds < 1) return `${(Math.round(seconds * 10) / 10).toFixed(1)}s`;
	return `${Math.round(seconds)}s`;
}
