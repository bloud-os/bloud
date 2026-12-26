<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { resolve } from '$app/paths';
	import Icon from './Icon.svelte';
	import type { chatStateResponse } from '$lib/clients/generated/types';

	interface Props {
		state: chatStateResponse | null;
		stateError?: string | null;
	}

	let { state, stateError = null }: Props = $props();

	const current = $derived(state?.state ?? 'starting');
</script>

<div class="chat-state" role="status">
	<div class="state-orb">
		<Icon name={current === 'error' ? 'warning' : 'chat'} size={24} />
	</div>

	{#if current === 'needs_ai'}
		<h2>Set up the AI endpoint in Settings</h2>
		<p>Add an OpenAI-compatible server and select a model for chat before starting a turn.</p>
		<a class="state-link" href={resolve('/settings/ai')}>Open AI settings</a>
	{:else if current === 'error'}
		<h2>The assistant is unavailable</h2>
		<p>{state?.error || stateError || 'Hermes reported an error.'}</p>
		<!-- eslint-disable svelte/no-navigation-without-resolve -->
		<a class="state-link" href={`${resolve('/logs')}?app=hermes`}>View Hermes logs</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{:else}
		<h2>Starting the assistant</h2>
		<p>Hermes is preparing to answer. This page updates when it is ready.</p>
		{#if state?.status}<span class="state-detail">{state.status}</span>{/if}
	{/if}
</div>

<style>
	.chat-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 9px;
		max-width: 26rem;
		margin: auto;
		padding: var(--space-xl);
		text-align: center;
	}

	.state-orb {
		display: grid;
		place-items: center;
		width: 54px;
		height: 54px;
		border-radius: 20px;
		background: color-mix(in srgb, var(--color-accent-solid) 15%, var(--color-bg-elevated));
		color: var(--color-accent-solid);
	}

	h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.35rem;
		font-weight: 500;
	}

	p {
		margin: 0;
		font-family: var(--font-sans);
		font-size: 0.82rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.state-detail {
		padding: 2px 10px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		font-family: var(--font-sans);
		font-size: 0.72rem;
		color: var(--color-text-muted);
	}

	.state-link {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-height: 38px;
		margin-top: 4px;
		padding: 0 15px;
		border: 1px solid var(--color-border-strong);
		border-radius: 999px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.78rem;
		font-weight: 600;
		text-decoration: none;
	}

	.state-link:hover {
		background: var(--color-bg-subtle);
	}
</style>
