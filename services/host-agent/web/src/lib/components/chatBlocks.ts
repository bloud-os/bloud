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
	description?: string;
	choices?: string[];
	choice?: string;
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
	description?: string;
	choices?: string[];
	choice?: string;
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
	description?: string;
	choices?: string[];
	choice?: string;
	message?: string;
}

function firstDefined<T>(...values: (T | undefined)[]): T | undefined {
	for (const value of values) {
		if (value !== undefined) return value;
	}
	return undefined;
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
		description: block.description,
		command: block.command,
		effect: block.effect,
		choices: block.choices,
		app: block.app,
		display: block.display,
		icon: block.icon,
		tool: block.tool,
		name: block.name,
		tier: block.tier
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

export function storedBlockMap(blocks: StoredBlock[]): ChatBlock[] {
	const mapped: ChatBlock[] = [];
	for (const block of blocks) {
		const next = fromStoredBlock(block);
		if (next) mapped.push(next);
	}
	return mapped;
}

// firstDefined is kept for callers that inherit zero-valued fields.
export function inheritNumber(value: number | undefined, fallback: number | undefined): number | undefined {
	return firstDefined(value, fallback);
}
