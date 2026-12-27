// SPDX-License-Identifier: AGPL-3.0-only
/** Approval answers and stop requests that mutate the current chat run. */

import {
	attachRunStream,
	clearCurrentRun,
	messageFor,
	responseError,
	type ChatRunHost
} from './chatRunFlow';
import { savedRunId } from './chatStorage';

function markPendingCancelled(host: ChatRunHost) {
	for (const block of [...host.blocks]) {
		if (block.type === 'approval' && !block.choice) {
			host.updateBlock(block.id, { cancelled: true });
		}
	}
}

export async function stopRun(host: ChatRunHost) {
	const runId = host.getActiveRunId() || savedRunId(host.currentId);
	const active = host.getLiveRequest();
	if (!runId) {
		active?.abort();
		markPendingCancelled(host);
		host.setPending(false);
		return;
	}
	try {
		const res = await fetch(`/api/chat/runs/${encodeURIComponent(runId)}/stop`, {
			method: 'POST'
		});
		if (!res.ok) {
			host.setError(await responseError(res));
			return;
		}
	} catch (e) {
		host.setError(messageFor(e));
		return;
	}
	active?.abort();
	if (host.getLiveRequest() === active) host.setLiveRequest(null);
	markPendingCancelled(host);
	clearCurrentRun(host);
	host.setPending(false);
	host.setAnswering(null);
	host.finishStreaming();
}

type approvalAnswer = { body?: Record<string, unknown> | null; error?: string };

async function postApproval(
	runId: string,
	requestId: string,
	choice: string
): Promise<approvalAnswer> {
	let res: Response;
	try {
		res = await fetch(`/api/chat/runs/${encodeURIComponent(runId)}/approval`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ request_id: requestId, choice })
		});
	} catch (e) {
		return { error: messageFor(e) };
	}
	if (!res.ok) return { error: await responseError(res) };
	try {
		return { body: (await res.json()) as Record<string, unknown> };
	} catch {
		return { body: null };
	}
}

function applyApprovalAnswer(
	host: ChatRunHost,
	requestId: string,
	choice: string,
	body: Record<string, unknown> | null | undefined
) {
	const appliedChoice = typeof body?.choice === 'string' ? body.choice : choice;
	const target = host.blocks.find(
		(block) => block.type === 'approval' && block.requestId === requestId
	);
	if (!target) return;
	host.updateBlock(target.id, {
		choice: appliedChoice,
		capabilityOff: Boolean(body?.capability_off) || target.capabilityOff,
		reason: typeof body?.reason === 'string' ? body.reason : target.reason
	});
}

export async function answerApproval(host: ChatRunHost, requestId: string, choice: string) {
	if (!requestId || host.getAnswering()) return;
	const runId = host.getActiveRunId() || savedRunId(host.currentId);
	if (!runId) {
		host.setError('No active run is waiting for approval.');
		return;
	}
	host.setAnswering(requestId);
	host.setError(null);
	const result = await postApproval(runId, requestId, choice);
	if (result.error) {
		host.setError(result.error);
		host.setAnswering(null);
		return;
	}
	applyApprovalAnswer(host, requestId, choice, result.body);
	host.setAnswering(null);
	if (!host.getLiveRequest()) void attachRunStream(host, runId);
}
