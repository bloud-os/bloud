<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import AppIcon from '$lib/components/AppIcon.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import { allApps, select, useCatalog } from '$lib/store';
	import { appSheet } from './appSheet.svelte';
	import { actionForRow, buildSearchRows, enterAction, type SearchAction, type SearchApp } from './search';
	import { formatSizeMB } from '$lib/utils/format';

	const LISTBOX_ID = 'next-search-listbox';

	interface Props {
		variant?: 'toolbar' | 'hero';
	}

	let { variant = 'toolbar' }: Props = $props();

	const catalog = useCatalog();
	const installed = select(allApps);

	let query = $state('');
	let open = $state(false);
	let activeIndex = $state(-1);
	let wrapEl = $state<HTMLDivElement | null>(null);
	let inputEl = $state<HTMLInputElement | null>(null);
	let narrow = $state(false);

	onMount(() => {
		const query = window.matchMedia('(max-width: 900px)');
		narrow = query.matches;
		const onChange = (event: MediaQueryListEvent) => (narrow = event.matches);
		query.addEventListener('change', onChange);
		return () => query.removeEventListener('change', onChange);
	});

	const trimmed = $derived(query.trim());
	const placeholder = $derived(
		variant === 'hero'
			? narrow ? 'Search or ask Bloud…' : 'Search apps, or ask Bloud anything…'
			: 'Search apps or ask Bloud…'
	);
	const rows = $derived(buildSearchRows(query, catalog.apps, installed.current));
	const showDrop = $derived(open);

	function optionId(index: number): string {
		return `next-search-option-${index}`;
	}

	function closeSearch(clear: boolean) {
		open = false;
		activeIndex = -1;
		if (clear) query = '';
	}

	function execute(action: SearchAction) {
		if (action.kind === 'none') return;
		closeSearch(true);
		inputEl?.blur();
		if (action.kind === 'open-app') {
			appSheet.open(action.appId);
			return;
		}
		void goto(resolve(`/chat?q=${encodeURIComponent(action.query)}`));
	}

	function handleEscape(event: KeyboardEvent) {
		if (!open && !query) return;
		event.preventDefault();
		closeSearch(true);
	}

	function moveActive(step: 1 | -1) {
		if (rows.length === 0) return;
		open = true;
		if (activeIndex < 0) activeIndex = step === 1 ? 0 : rows.length - 1;
		else activeIndex = (activeIndex + step + rows.length) % rows.length;
	}

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			handleEscape(event);
			return;
		}
		if (event.key === 'Tab') {
			closeSearch(false);
			return;
		}
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			moveActive(1);
			return;
		}
		if (event.key === 'ArrowUp') {
			event.preventDefault();
			moveActive(-1);
			return;
		}
		if (event.key === 'Enter') {
			event.preventDefault();
			execute(enterAction(query, rows, activeIndex));
		}
	}

	function subtitle(app: SearchApp): string {
		const size = formatSizeMB(app.estimatedSizeMB);
		return [app.category, size].filter(Boolean).join(' · ') || app.description || app.catalogId;
	}

	function badge(app: SearchApp): { tone: 'ok' | 'warn'; label: string } | null {
		if (!app.installed) return null;
		if (app.status === 'error' || app.status === 'failed') {
			return { tone: 'warn', label: 'Needs attention' };
		}
		return { tone: 'ok', label: 'Installed' };
	}

	$effect(() => {
		if (!open) return;
		const onPointer = (event: MouseEvent) => {
			const target = event.target;
			if (!(target instanceof Node)) return;
			if (wrapEl?.contains(target)) return;
			closeSearch(false);
		};
		const onKey = (event: KeyboardEvent) => {
			if (event.key === 'Escape') closeSearch(true);
		};
		document.addEventListener('click', onPointer);
		document.addEventListener('keydown', onKey);
		return () => {
			document.removeEventListener('click', onPointer);
			document.removeEventListener('keydown', onKey);
		};
	});
</script>

<div class="gsearch" class:hero={variant === 'hero'} bind:this={wrapEl} role="search">
	<div class="gsearch-icon" aria-hidden="true">
		<Icon name="search" size={variant === 'hero' ? (narrow ? 20 : 22) : 17} />
	</div>
	<input
		bind:this={inputEl}
		bind:value={query}
		class="gsearch-input"
		type="search"
		{placeholder}
		aria-label="Search apps or ask Bloud"
		autocomplete="off"
		spellcheck="false"
		role="combobox"
		aria-expanded={showDrop}
		aria-controls={LISTBOX_ID}
		aria-autocomplete="list"
		aria-activedescendant={showDrop && activeIndex >= 0 ? optionId(activeIndex) : undefined}
		onfocus={() => {
			open = true;
			activeIndex = -1;
		}}
		oninput={() => {
			open = true;
			activeIndex = -1;
		}}
		onkeydown={onKeydown}
	/>

	{#if showDrop}
		<div class="gdrop" id={LISTBOX_ID} role="listbox" aria-label="Search results">
			{#if !trimmed}
				<div class="hint" role="presentation">
					Search apps, or ask a question about this server.
				</div>
			{:else}
				{#each rows as row, i (row.kind === 'app' ? `app-${row.app.catalogId}` : 'ask')}
					{#if row.kind === 'app'}
						<button
							type="button"
							role="option"
							id={optionId(i)}
							tabindex="-1"
							class="srow"
							class:active={i === activeIndex}
							aria-selected={i === activeIndex}
							onmousedown={(event) => event.preventDefault()}
							onmouseenter={() => (activeIndex = i)}
							onclick={() => execute(actionForRow(row))}
						>
							<span class="sicon">
								<AppIcon
									appName={row.app.catalogId}
									displayName={row.app.displayName}
									size="sm"
								/>
							</span>
							<span class="stxt">
								<b>{row.app.displayName}</b>
								<span>{subtitle(row.app)}</span>
							</span>
							{#if badge(row.app)}
								{@const state = badge(row.app)}
								<span class="badge {state?.tone}">{state?.label}</span>
							{:else}
								<span class="chev"><Icon name="chevron-right" size={16} /></span>
							{/if}
						</button>
					{:else}
						{#if i === 0}
							<div class="empty" role="presentation">No apps match “{row.query}”. Ask Bloud instead.</div>
						{/if}
						<div class="sep" role="presentation"></div>
						<button
							type="button"
							role="option"
							id={optionId(i)}
							tabindex="-1"
							class="srow askrow"
							class:active={i === activeIndex}
							aria-selected={i === activeIndex}
							onmousedown={(event) => event.preventDefault()}
							onmouseenter={() => (activeIndex = i)}
							onclick={() => execute(actionForRow(row))}
						>
							<span class="sicon ask"><Icon name="chat" size={17} /></span>
							<span class="stxt">
								<b>Ask Bloud</b>
								<span>“{row.query}”</span>
							</span>
							<span class="chev"><Icon name="chevron-right" size={16} /></span>
						</button>
					{/if}
				{/each}
			{/if}
		</div>
	{/if}
</div>

<style>
	.gsearch {
		position: relative;
		width: clamp(140px, 17vw, 300px);
		min-width: 0;
	}

	.gsearch-icon {
		position: absolute;
		left: 13px;
		top: 50%;
		transform: translateY(-50%);
		display: grid;
		place-items: center;
		color: var(--color-text-muted);
		pointer-events: none;
	}

	.gsearch-input {
		width: 100%;
		height: 44px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		padding: 0 14px 0 36px;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		color: var(--color-text);
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.gsearch-input::placeholder {
		color: var(--color-text-muted);
	}

	.gsearch-input:focus {
		outline: none;
		border-color: var(--color-focus);
		box-shadow: 0 0 0 3px var(--color-bg-subtle);
	}

	.gsearch-input::-webkit-search-cancel-button {
		-webkit-appearance: none;
	}

	.gsearch.hero { width: 100%; }
	.gsearch.hero .gsearch-icon { left: 22px; width: 22px; height: 22px; }
	.gsearch.hero .gsearch-input {
		height: 64px;
		padding: 0 24px 0 58px;
		font-size: 16.5px;
		border-radius: 24px;
		border: 1px solid var(--color-border-strong);
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}
	.gsearch.hero .gsearch-input:focus {
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 4px var(--color-accent-softer), var(--shadow-sm), var(--shadow-md);
	}
	.gsearch.hero .gdrop {
		left: 0; right: 0; top: calc(100% + 10px); width: auto; max-width: none; border-radius: 22px;
	}

	.gdrop {
		position: absolute;
		top: calc(100% + 12px);
		right: 0;
		width: 380px;
		max-width: calc(100vw - 28px);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 20px;
		box-shadow: var(--shadow-popover);
		padding: 6px;
		z-index: 50;
		overflow: hidden;
	}

	.hint {
		padding: 11px 12px;
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-text-muted);
	}

	.empty {
		padding: 10px 12px;
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-text-secondary);
	}

	.sep {
		height: 1px;
		background: var(--color-border);
		margin: 4px 6px;
	}

	.srow {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
		min-height: 48px;
		padding: 6px 9px;
		border: 0;
		border-radius: 14px;
		background: transparent;
		text-align: left;
		color: var(--color-text);
		cursor: pointer;
	}

	.srow:hover,
	.srow.active {
		background: var(--color-bg-subtle);
	}

	.srow:focus-visible {
		outline: 2px solid var(--color-focus);
		outline-offset: -2px;
	}

	.sicon {
		display: grid;
		place-items: center;
		flex: none;
	}

	.sicon.ask {
		width: 32px;
		height: 32px;
		border-radius: 10px;
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
	}

	.stxt {
		min-width: 0;
		flex: 1;
	}

	.stxt b {
		display: block;
		font-family: var(--font-sans);
		font-size: 0.84rem;
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}

	.stxt span {
		display: block;
		font-family: var(--font-sans);
		font-size: 0.75rem;
		color: var(--color-text-muted);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}

	.chev {
		display: grid;
		place-items: center;
		flex: none;
		color: var(--color-text-muted);
	}

	.badge {
		flex: none;
		padding: 2px 8px;
		border-radius: 999px;
		font-family: var(--font-sans);
		font-size: 0.65rem;
		font-weight: 600;
		white-space: nowrap;
	}

	.badge.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.badge.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	@media (max-width: 900px) {
		.gsearch {
			flex: 1;
			width: auto;
		}

		.gdrop {
			position: fixed;
			left: 10px;
			right: 10px;
			top: 60px;
			width: auto;
			max-width: none;
		}

		.gsearch.hero { flex: none; width: 100%; }
		.gsearch.hero .gsearch-icon { left: 18px; width: 20px; height: 20px; }
		.gsearch.hero .gsearch-input {
			height: 56px; font-size: 16px; border-radius: 20px; padding-left: 50px;
		}
		.gsearch.hero .gdrop {
			position: absolute; left: 0; right: 0; top: calc(100% + 8px); width: auto; max-width: none;
		}
	}
</style>
