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

	let root = $state<HTMLDivElement>();

	// The data choice. Keep is the default: deleting the data directory is
	// the destructive half of an uninstall, and an operator who only meant to
	// remove the app should not lose the app's files through an unchecked
	// default. The consequence text above follows this choice, so the copy the
	// operator reads is the copy that runs.
	let clearData = $state(false);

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
		onuninstall(appName, clearData);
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
			{#if clearData}
				Its containers and its data directory are deleted.
			{:else}
				Its containers are deleted. Its data directory is kept.
			{/if}
		</p>

		<fieldset class="confirm-data-choice">
			<legend>App data</legend>
			<label class="confirm-data-option">
				<input type="radio" name="uninstall-data-choice" bind:group={clearData} value={false} />
				Keep data: the app's data directory stays on disk.
			</label>
			<label class="confirm-data-option">
				<input type="radio" name="uninstall-data-choice" bind:group={clearData} value={true} />
				Delete data: the app's data directory is deleted.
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

	.confirm-data-choice {
		margin: var(--space-lg) 0 0;
		padding: var(--space-md);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.confirm-data-choice legend {
		padding: 0 var(--space-xs);
		font-size: 0.875rem;
		color: var(--color-text-muted);
	}

	.confirm-data-option {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		padding: var(--space-xs) 0;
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