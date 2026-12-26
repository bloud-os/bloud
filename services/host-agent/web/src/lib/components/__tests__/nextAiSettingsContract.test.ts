// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The AI settings source contract: the route renders the AI view, the four role
 * cards read their copy and state from the helper, the endpoint form keeps the
 * pool hook, and every component draws from theme tokens.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const ROUTE = read('routes/settings/ai/+page.svelte');
const SCREEN = read('lib/components/NextAISettings.svelte');
const ROLE = read('lib/components/NextAIRoleCard.svelte');
const POOL = read('lib/components/NextAIEndpointPool.svelte');
const FORM = read('lib/components/NextAIEndpointForm.svelte');
const CHAT = read('lib/components/ChatNextView.svelte');

describe('AI settings route', () => {
	it('renders the AI screen directly', () => {
		expect(ROUTE).toContain("import NextAISettings from '$lib/components/NextAISettings.svelte'");
		expect(ROUTE).toContain('<NextAISettings />');
	});
});

describe('AI roles and endpoint pool', () => {
	it('reads the pool through the store hook and renders one card per role', () => {
		expect(SCREEN).toContain('const pool = useAIPool()');
		expect(SCREEN).toContain('AI_CAPABILITIES');
		expect(SCREEN).toContain('AI_ROLE_DESCRIPTIONS[capability]');
		expect(SCREEN).toContain('What each part of Bloud uses');
		expect(SCREEN).toContain('Pick an endpoint and a model for each role.');
		expect(ROLE).toContain('No endpoint');
		expect(ROLE).toContain('No model');
		expect(ROLE).toContain('Not assigned');
	});

	it('shows the empty state and keeps the add and edit form on the pool hook', () => {
		expect(POOL).toContain('No endpoints yet.');
		expect(
			POOL
		).toContain('Add an OpenAI-compatible server to give your apps a model.');
		expect(POOL).toContain('Add endpoint');
		expect(POOL).toContain('Add another endpoint');
		expect(FORM).toContain('pool.add');
		expect(FORM).toContain('pool.edit');
		expect(FORM).toContain('required');
		expect(FORM).toContain('type="url"');
	});

	it('wires each role card to clear the model on an endpoint change and keep the endpoint on a model change', () => {
		expect(ROLE).toContain('function pickEndpoint(next: string)');
		expect(ROLE).toContain("onchoose(capability, next, '')");
		expect(ROLE).toContain('function pickModel(model: string)');
		expect(ROLE).toContain('onchoose(capability, endpointId, model)');
		expect(ROLE).toContain('const typed = $derived(usesTypedModel(endpointId, models))');
		expect(ROLE).toMatch(/data-state=\{roleState\(endpointId\)\}/);
		expect(ROLE).toContain('aria-label={`${label} endpoint`}');
		expect(ROLE).toContain('aria-label={`${label} model`}');
		expect(ROLE).toContain('disabled={endpoints.length === 0}');
		expect(ROLE).toContain("disabled={endpointId === '' || options.length === 0}");
	});

	it('updates the Chat notice from the pool state', () => {
		expect(CHAT).toContain('chatSetupNotice(');
		expect(CHAT).toContain('endpoints: ai.endpoints');
	});

	it('keeps every colour on a theme token', () => {
		for (const source of [SCREEN, ROLE, POOL, FORM]) {
			expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
			expect(source).toContain('var(--color-');
		}
	});
});
