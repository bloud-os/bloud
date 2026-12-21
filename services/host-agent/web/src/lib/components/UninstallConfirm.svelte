<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import CloseButton from './CloseButton.svelte';

	interface Props {
		appName: string;
		onclose: () => void;
		onuninstall: (appName: string, clearData: boolean) => void;
	}

	let { appName, onclose, onuninstall }: Props = $props();

	// Keep data is the default: removing the app stops its containers, and the
	// data directory is deleted only when the operator picks that choice. The
	// consequence sentence below follows the choice, so the Remove button
	// always acts on what the sentence says.
	let dataChoice = $state<'keep' | 'delete'>('keep');

	let root = $state<HTMLDivElement>();

	/**
	 * Put the caret on Cancel.
	 *
	 * When this renders inside a dialog that is already open - the catalog swaps
	 * its detail view for the confirmation - nothing else moves the focus, and it
	 * would otherwise fall to the body with the keyboard stranded. A dialog that
	 * opens for this confirmation runs its own autofocus on the same element, so
	 * the two agree.
	 */
	onMount(() => {
		root?.querySelector<HTMLElement>('[data-autofocus]')?.focus();
	});

	function doUninstall() {
		onuninstall(appName, dataChoice === 'delete');
		onclose();
	}
</script>

<div class="confirm" bind:this={root}>
	<header class="confirm-header">
		<h2 id="uninstall-title">Remove {appName}?</h2>
		<CloseButton onclick={onclose} />
	</header>

	<div class="confirm-body">
		<p id="uninstall-consequence">
			Are you sure you want to remove <strong>{appName}</strong>?
			{#if dataChoice === 'delete'}
				Its containers and its data directory are deleted.
			{:else}
				Its containers are deleted. Its data directory stays on disk.
			{/if}
		</p>

		<fieldset class="data-choice">
			<legend>App data</legend>
			<label>
				<input type="radio" bind:group={dataChoice} value="keep" />
				Keep data
			</label>
			<label>
				<input type="radio" bind:group={dataChoice} value="delete" />
				Delete data
			</label>
		</fieldset>
	</div>

	<footer class="confirm-footer">
		<button class="btn btn-secondary" onclick={onclose} data-autofocus>Cancel</button>
		<button class="btn btn-danger" onclick={doUninstall}>Remove</button>
	</footer>
</div>

<style>
	/* The content of the removal confirmation, with no dialog of its own, so it
	   can fill a dialog that is already open instead of stacking a second one on
	   top of it. `UninstallModal` wraps it in a dialog; the catalog renders it in
	   the dialog the operator is already standing in. */
	.confirm {
		display: flex;
		flex-direction: column;
	}

	.confirm-header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		padding: var(--space-lg);
		border-bottom: 1px solid var(--color-border);
	}

	.confirm-header h2 {
		margin: 0;
		font-size: 1.125rem;
	}

	.confirm-body {
		padding: var(--space-lg);
	}

	.confirm-body p {
		margin: 0;
	}

	.data-choice {
		margin: var(--space-md) 0 0;
		padding: var(--space-sm) var(--space-md);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		display: flex;
		gap: var(--space-lg);
	}

	.data-choice legend {
		padding: 0 var(--space-xs);
		font-size: 0.875rem;
	}

	.data-choice label {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		cursor: pointer;
	}

	.confirm-footer {
		display: flex;
		gap: var(--space-sm);
		justify-content: flex-end;
		padding: var(--space-lg);
		border-top: 1px solid var(--color-border);
	}

	.btn {
		padding: var(--space-sm) var(--space-lg);
		border-radius: var(--radius-md);
		font-size: 0.9375rem;
		font-family: var(--font-serif);
		cursor: pointer;
		border: 1px solid transparent;
		transition: all 0.15s ease;
	}

	.btn-secondary {
		background: var(--color-bg-subtle);
		color: var(--color-text);
		border-color: var(--color-border);
	}

	.btn-secondary:hover {
		background: var(--color-bg);
	}

	.btn-danger {
		background: var(--color-danger);
		color: var(--color-on-danger);
	}

	.btn-danger:hover {
		background: var(--color-danger-hover);
	}
</style>