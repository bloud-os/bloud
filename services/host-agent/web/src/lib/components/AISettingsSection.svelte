<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The AI tab: the endpoint pool, and the four capability rows that point at it.
 *
 * Bloud treats every endpoint as able to serve every capability, because an
 * OpenAI-compatible server that answers `/models` gives no honest answer about
 * which routes behind it work. The operator states the pairing instead, once per
 * capability, and the resolver hands that endpoint and model to whoever asks.
 */
import AICapabilityRow from './AICapabilityRow.svelte';
import AIEndpointList from './AIEndpointList.svelte';
import { AI_CAPABILITIES, AI_CAPABILITY_LABELS, type AICapability } from '$lib/clients/settingsClient';
import { useAIPool } from '$lib/store';

	const pool = useAIPool();

	/** What each row is for, in the words an operator needs to pick a model. */
	const DESCRIPTIONS: Record<AICapability, string> = {
		inference: 'Answers and generation. The model an app sends a prompt to.',
		transcription: 'Speech to text. The model that turns a recording into words.',
		embeddings:
			'Text to vectors. Changing this later will not match vectors already stored.',
		tts: 'Text to speech. The model that reads text aloud.'
	};

	const ORDER: AICapability[] = AI_CAPABILITIES;
</script>

<section class="section ai-section">
	<h2>AI</h2>
	<p class="section-description">
		Add the model servers your apps may use, then say which one fills each job.
	</p>

	{#if pool.loading}
		<div class="loading-state"><p>Loading AI settings...</p></div>
	{:else}
		{#if pool.error}
			<div class="error-message" role="alert">{pool.error}</div>
		{/if}

		<AIEndpointList {pool} />

		<div class="capabilities">
			{#each ORDER as capability (capability)}
				<AICapabilityRow
					{capability}
					label={AI_CAPABILITY_LABELS[capability]}
					description={DESCRIPTIONS[capability]}
					endpoints={pool.endpoints}
					selection={pool.capability(capability)}
					onchoose={(capability, endpointId, model) => pool.choose(capability, endpointId, model)}
				/>
			{/each}
		</div>
	{/if}
</section>

<style>
	.ai-section {
		display: flex;
		flex-direction: column;
		gap: var(--space-lg);
	}

	/* No max-width of its own: the page container owns the width. */
	.section-description {
		margin: 0;
		font-size: 0.875rem;
		color: var(--color-text-secondary);
		line-height: 1.5;
	}

	/* Each row carries its own rule above it, so the group adds none: two lines
	   would sit one above the other at the top of the list. */
	.capabilities {
		margin-top: calc(-1 * var(--space-lg));
	}

	.loading-state {
		color: var(--color-text-secondary);
		font-size: 0.875rem;
	}

	.loading-state p {
		margin: 0;
	}

	.error-message {
		padding: var(--space-sm) var(--space-md);
		font-size: 0.875rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		border-radius: var(--radius-md);
	}
</style>
