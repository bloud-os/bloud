<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Modal from './Modal.svelte';
	import UninstallConfirm from './UninstallConfirm.svelte';

	interface Props {
		appName: string | null;
		onclose: () => void;
		onuninstall: (appName: string, clearData: boolean) => void;
	}

	let { appName, onclose, onuninstall }: Props = $props();
</script>

<!-- The dialog shape of the removal confirmation: the one the home grid opens,
     where no other dialog is on screen. The catalog does not use this, because
     it already has a dialog open and would be stacking one on it; it renders
     `UninstallConfirm` in its own. -->
<Modal
	open={appName !== null}
	{onclose}
	labelledBy="uninstall-title"
	describedBy="uninstall-consequence"
	dialogRole="alertdialog"
>
	{#if appName}
		<UninstallConfirm {appName} {onclose} {onuninstall} />
	{/if}
</Modal>
