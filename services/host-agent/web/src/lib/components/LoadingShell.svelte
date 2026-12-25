<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import LoadingGrid from './LoadingGrid.svelte';
	import Skeleton from './Skeleton.svelte';
	import type { UiMode } from '$lib/uiMode';

	interface Props {
		mode?: UiMode;
	}

	let { mode = 'classic' }: Props = $props();

	// The whole page, drawn in blocks, for the window between the document
	// arriving and the session read answering. Nothing here waits on data, because
	// the shell is known before the data is, and that is the whole reason a
	// skeleton can be drawn at all.
	//
	// The shapes are the ones the real shell draws, at the same sizes: the rail and
	// the top bar from `Sidebar.svelte` and `+layout.svelte`, or the top bar and
	// bottom tabs from `NextShell.svelte`. Those two classes are used unscoped on
	// purpose. A copy of their rules here is a copy that drifts, and a skeleton
	// that puts the header two centimetres off where the real header lands is
	// worse than no skeleton.
</script>

{#if mode === 'next'}
	<div class="shell next-loading">
		<header class="next-topbar" aria-hidden="true">
			<Skeleton width="92px" height="26px" radius="var(--radius-md)" />
			<div class="next-navpill">
				{#each Array(4) as _, i (i)}
					<Skeleton width="76px" height="30px" radius="999px" />
				{/each}
			</div>
			<div class="next-actions">
				<Skeleton width="200px" height="42px" radius="999px" />
				<Skeleton width="42px" height="42px" radius="50%" />
				<Skeleton width="42px" height="42px" radius="50%" />
			</div>
		</header>

		<div class="content next-content" aria-hidden="true">
			<div class="page">
				<header class="page-header">
					<div class="header-content">
						<Skeleton width="150px" height="28px" radius="var(--radius-md)" />
						<Skeleton width="220px" height="13px" />
					</div>
					<div class="header-actions">
						<Skeleton width="140px" height="38px" radius="var(--radius-md)" />
						<Skeleton width="66px" height="38px" radius="var(--radius-md)" />
					</div>
				</header>
				<LoadingGrid />
			</div>
		</div>

		<nav class="next-tabbar" aria-hidden="true">
			{#each Array(4) as _, i (i)}
				<div class="next-tab">
					<Skeleton width="22px" height="22px" radius="var(--radius-sm)" />
					<Skeleton width="38px" height="10px" />
				</div>
			{/each}
		</nav>

		<!-- The blocks are decoration, so they are hidden from a screen reader. This
		     is the part that should be read: a skeleton that announces nothing leaves
		     someone using a screen reader with no signal at all that anything is
		     happening. -->
		<p class="visually-hidden" role="status">Loading Bloud</p>
	</div>
{:else}
	<div class="shell">
		<!-- The rail, on wide screens only. Below the drawer breakpoint the real
		     dashboard has no rail at all: it has a bar across the top and a hamburger
		     that opens the rail as a drawer. A skeleton that drew a 64px icon rail there
		     promised a navigation the page never shows, and spent 64px of a 320px screen
		     doing it. -->
		<nav class="rail" aria-hidden="true">
			<div class="rail-header">
				<Skeleton width="72px" height="24px" radius="var(--radius-md)" />
				<Skeleton width="20px" height="20px" radius="var(--radius-sm)" />
			</div>
			<div class="rail-nav">
				{#each Array(3) as _, i (i)}
					<div class="rail-row">
						<Skeleton width="20px" height="20px" radius="var(--radius-sm)" />
						<Skeleton width="64px" height="12px" />
					</div>
				{/each}
			</div>
			<div class="rail-footer">
				<div class="rail-user">
					<Skeleton width="16px" height="16px" radius="var(--radius-sm)" />
					<Skeleton width="56px" height="12px" />
				</div>
				<div class="rail-actions">
					<Skeleton width="20px" height="20px" radius="var(--radius-sm)" />
					<Skeleton width="20px" height="20px" radius="var(--radius-sm)" />
				</div>
			</div>
		</nav>

		<header class="mobile-bar" aria-hidden="true">
			<Skeleton width="22px" height="22px" radius="var(--radius-sm)" />
			<Skeleton width="60px" height="18px" radius="var(--radius-md)" />
		</header>

		<div class="content" aria-hidden="true">
			<div class="page">
				<header class="page-header">
					<div class="header-content">
						<Skeleton width="150px" height="28px" radius="var(--radius-md)" />
						<Skeleton width="220px" height="13px" />
					</div>
					<div class="header-actions">
						<Skeleton width="140px" height="38px" radius="var(--radius-md)" />
						<Skeleton width="66px" height="38px" radius="var(--radius-md)" />
					</div>
				</header>
				<LoadingGrid />
			</div>
		</div>

		<!-- The blocks are decoration, so they are hidden from a screen reader. This
		     is the part that should be read: a skeleton that announces nothing leaves
		     someone using a screen reader with no signal at all that anything is
		     happening. -->
		<p class="visually-hidden" role="status">Loading Bloud</p>
	</div>
{/if}

<style>
	.shell {
		display: flex;
		min-height: 100vh;
	}

	/* Mirrors Sidebar.svelte: the rail is a well, not a lift, and it carries the
	   same header, row, and footer padding. */
	.rail {
		width: var(--sidebar-width);
		background: var(--color-bg-subtle);
		border-right: 1px solid var(--color-border);
		display: flex;
		flex-direction: column;
		position: fixed;
		top: 0;
		left: 0;
		bottom: 0;
	}

	.rail-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-sm);
		padding: var(--space-md);
		border-bottom: 1px solid var(--color-border-subtle);
	}

	.rail-nav {
		padding: var(--space-sm);
		flex: 1;
	}

	.rail-row {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		padding: var(--space-sm) var(--space-md);
		min-height: var(--tap-target-min);
		margin-bottom: var(--space-xs);
	}

	.rail-footer {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-sm);
		padding: var(--space-md);
		border-top: 1px solid var(--color-border-subtle);
	}

	.rail-user,
	.rail-actions {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
		min-width: 0;
	}

	/* The bar narrow screens get instead of the rail. Same height, fill, and
	   border as `.mobile-bar` in `+layout.svelte`. */
	.mobile-bar {
		display: none;
	}

	/* `min-width: 0` because a flex item's default `min-width: auto` lets one wide
	   child widen the whole column instead of clipping inside it. The header's two
	   action blocks did exactly that, and every block below them inherited the
	   wider page. */
	.content {
		flex: 1;
		min-width: 0;
		margin-left: var(--sidebar-width);
		min-height: 100vh;
	}

	.header-content {
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
		min-width: 0;
	}

	/* The same wrap the real header carries, so a narrow screen moves the second
	   action onto its own line rather than off the window. */
	.header-actions {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		flex-wrap: wrap;
	}

	@media (max-width: 768px) {
		.rail {
			display: none;
		}

		.mobile-bar {
			display: flex;
			align-items: center;
			gap: var(--space-xs);
			position: fixed;
			top: 0;
			left: 0;
			right: 0;
			height: 56px;
			padding: 0 var(--space-sm);
			background: var(--color-bg-subtle);
			border-bottom: 1px solid var(--color-border);
		}

		.content {
			margin-left: 0;
			/* Clear the fixed bar, the same way `main` does. */
			padding-top: 56px;
		}
	}

	.next-loading {
		display: block;
	}

	.next-topbar {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
		align-items: center;
		gap: var(--space-sm);
		height: 64px;
		padding: 0 24px;
		border-bottom: 1px solid var(--color-border-subtle);
	}

	.next-navpill {
		display: flex;
		gap: 2px;
		padding: 4px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
	}

	.next-actions {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-xs);
	}

	.next-content {
		margin-left: 0;
		padding-top: 0;
	}

	.next-tabbar {
		display: none;
	}

	@media (max-width: 900px) {
		.next-topbar {
			display: flex;
			height: 56px;
			padding: 0 14px;
		}

		.next-navpill {
			display: none;
		}

		.next-actions {
			flex: 1;
		}

		.next-actions :global(:first-child) {
			flex: 1;
		}

		.next-content {
			padding-bottom: 84px;
		}

		.next-tabbar {
			display: flex;
			position: fixed;
			left: 0;
			right: 0;
			bottom: 0;
			z-index: 40;
			padding: 6px 8px;
			border-top: 1px solid var(--color-border);
			background: var(--color-bg);
		}

		.next-tab {
			flex: 1;
			display: flex;
			flex-direction: column;
			align-items: center;
			justify-content: center;
			gap: 3px;
			min-height: 56px;
		}
	}
</style>
