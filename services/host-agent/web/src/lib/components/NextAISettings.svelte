<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The next-look AI settings screen: the endpoint pool and four role cards.
 *
 * Every endpoint can serve every role, so the operator picks the pairing once
 * per role. The store hook owns the read and the writes.
 */
import NextAIEndpointPool from './NextAIEndpointPool.svelte';
import NextAIRoleCard from './NextAIRoleCard.svelte';
import { AI_CAPABILITIES, AI_CAPABILITY_LABELS } from '$lib/clients/settingsClient';
import { useAIPool } from '$lib/store';
import { AI_ROLE_DESCRIPTIONS, AI_ROLE_ICONS } from '$lib/utils/nextAiSettings';

const pool = useAIPool();
const ORDER = AI_CAPABILITIES;
</script>

<section class="ai-settings">
	{#if pool.loading}
		<p class="loading-state" role="status">Loading AI settings...</p>
	{:else}
		{#if pool.error}
			<div class="error-message" role="alert">{pool.error}</div>
		{/if}

		<NextAIEndpointPool {pool} />

		<div class="ai-sub">
			<h2>What each part of Bloud uses</h2>
			<span>Pick an endpoint and a model for each role.</span>
		</div>

		<div class="role-cards">
			{#each ORDER as capability (capability)}
				<NextAIRoleCard
					{capability}
					label={AI_CAPABILITY_LABELS[capability]}
					description={AI_ROLE_DESCRIPTIONS[capability]}
					icon={AI_ROLE_ICONS[capability]}
					endpoints={pool.endpoints}
					selection={pool.capability(capability)}
					onchoose={(capability, endpointId, model) => pool.choose(capability, endpointId, model)}
				/>
			{/each}
		</div>
	{/if}
</section>

<style>
	.ai-settings {
		display: flex;
		flex-direction: column;
		font-family: var(--font-sans);
	}

	.loading-state {
		margin: 0;
		font-size: 0.8rem;
		color: var(--color-text-secondary);
	}

	.error-message {
		margin-bottom: 12px;
		padding: 8px 12px;
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		border-radius: 12px;
		background: var(--color-error-bg);
		font-size: 0.8rem;
		color: var(--color-error);
	}

	.ai-sub {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 10px;
		margin: 16px 0 8px;
	}

	.ai-sub h2 {
		margin: 0;
		font-family: var(--font-sans);
		font-size: 0.76rem;
		font-weight: 600;
		line-height: 1.4;
	}

	.ai-sub span {
		font-size: 0.71rem;
		color: var(--color-text-muted);
	}

	.role-cards {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	@media (max-width: 520px) {
		.ai-sub {
			flex-direction: column;
			gap: 2px;
		}
	}
</style>
