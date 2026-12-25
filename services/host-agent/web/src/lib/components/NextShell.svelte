<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { RouteId } from '$app/types';
	import Icon from './Icon.svelte';
	import NextAppSheet from '$lib/next/NextAppSheet.svelte';
	import { appSheet } from '$lib/next/appSheet.svelte';
	import Toasts from './Toasts.svelte';
	import NextSearch from '$lib/next/NextSearch.svelte';
	import { isAdmin, select } from '$lib/store';
	import { theme } from '$lib/theme.svelte';
	import { themeLabel } from '$lib/theme';
	import { uiMode } from '$lib/uiMode.svelte';
	import { uiModeToggleLabel } from '$lib/uiMode';
	import '../styles/next-shell.css';

	const LOGO_PATH =
		'M26 16.5c0-2.8-2.3-5-5-5-0.4 0-0.8 0.1-1.2 0.2C19 9.1 16.5 7 13.5 7 9.9 7 7 9.9 7 13.5' +
		'c0 0.3 0 0.5 0.1 0.8C4.7 14.8 3 16.8 3 19.2c0 2.9 2.4 5.3 5.3 5.3h15.4c2.4 0 4.3-1.9 4.3-4.3' +
		'c0-2-1.4-3.7-3.2-4.2 0.1-0.2 0.2-0.3 0.2-0.5z';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();

	const currentPath = $derived(page.url.pathname);
	const user = select((s) => s.session.user);
	const admin = select(isAdmin);

	interface NavItem {
		href: RouteId;
		label: string;
		icon: string;
		adminOnly: boolean;
	}

	const allNavItems: NavItem[] = [
		{ href: '/', label: 'Home', icon: 'home', adminOnly: false },
		{ href: '/catalog', label: 'Catalog', icon: 'grid', adminOnly: false },
		{ href: '/chat', label: 'Chat', icon: 'chat', adminOnly: false },
		{ href: '/settings', label: 'Settings', icon: 'settings', adminOnly: true }
	];

	const navItems = $derived(admin.current ? allNavItems : allNavItems.filter((item) => !item.adminOnly));

	// Advanced, Terminal, and Logs sit under Settings in the reference navigation.
	const SETTINGS_SECTION = new Set(['/advanced', '/terminal', '/logs']);

	function isActive(href: RouteId): boolean {
		if (href === '/settings') {
			return (
				currentPath === '/settings' ||
				currentPath.startsWith('/settings/') ||
				SETTINGS_SECTION.has(currentPath)
			);
		}
		return currentPath === href;
	}

	const initial = $derived(user.current?.username?.trim().charAt(0).toUpperCase() || '?');
	const themeTarget = $derived(theme.resolved === 'dark' ? 'light' : 'dark');
	const themeIcon = $derived(theme.resolved === 'dark' ? 'moon' : 'sun');
	const themeAria = $derived(themeLabel(themeTarget));

	let menuOpen = $state(false);
	let menuEl = $state<HTMLDivElement | null>(null);
	let avatarBtnEl = $state<HTMLButtonElement | null>(null);

	function closeMenuAndFocus() {
		menuOpen = false;
		avatarBtnEl?.focus();
	}

	$effect(() => {
		if (!menuOpen) return;
		const onPointer = (event: MouseEvent) => {
			const target = event.target;
			if (!(target instanceof Node)) return;
			if (menuEl?.contains(target) || avatarBtnEl?.contains(target)) return;
			menuOpen = false;
		};
		const onKey = (event: KeyboardEvent) => {
			if (event.key === 'Escape') closeMenuAndFocus();
		};
		document.addEventListener('click', onPointer);
		document.addEventListener('keydown', onKey);
		return () => {
			document.removeEventListener('click', onPointer);
			document.removeEventListener('keydown', onKey);
		};
	});

	$effect(() => {
		// A route change closes the menu and the app sheet, the same way the classic drawer closes.
		if (currentPath) {
			menuOpen = false;
			appSheet.close();
		}
	});
</script>

<div class="next-shell">
	<a class="skip-link" href="#main">Skip to main content</a>

	<header class="topbar">
		<a class="brand" href={resolve('/')} aria-label="Bloud home">
			<svg viewBox="0 0 32 32" aria-hidden="true"><path d={LOGO_PATH} /></svg>
			<span>Bloud</span>
		</a>

		<nav class="navpill" aria-label="Main">
			{#each navItems as item (item.href)}
				<a
					href={resolve(item.href)}
					class:active={isActive(item.href)}
					aria-current={isActive(item.href) ? 'page' : undefined}
				>
					<Icon name={item.icon} size={16} />
					{item.label}
				</a>
			{/each}
		</nav>

		<div class="top-actions">
			<NextSearch />

			<button
				type="button"
				class="iconbtn"
				title={themeAria}
				aria-label={themeAria}
				onclick={() => theme.toggle()}
			>
				<Icon name={themeIcon} size={18} />
			</button>

			<div class="usermenu-wrap">
				<button
					type="button"
					class="avatar"
					bind:this={avatarBtnEl}
					aria-haspopup="menu"
					aria-expanded={menuOpen}
					aria-label="Account menu"
					onclick={() => (menuOpen = !menuOpen)}
				>
					{initial}
				</button>
				{#if menuOpen}
					<div class="usermenu" role="menu" bind:this={menuEl}>
						<div class="um-head">
							<b>{user.current?.username ?? 'Account'}</b>
							<span>{user.current?.role ?? ''}</span>
						</div>
						{#if admin.current}
							<a
								class="um-item"
								href={resolve('/settings')}
								role="menuitem"
								onclick={() => (menuOpen = false)}
							>
								<Icon name="settings" size={16} />Settings
							</a>
							<a
								class="um-item"
								href={resolve('/advanced')}
								role="menuitem"
								onclick={() => (menuOpen = false)}
							>
								<Icon name="terminal" size={16} />Advanced
							</a>
							<a
								class="um-item"
								href={resolve('/logs')}
								role="menuitem"
								onclick={() => (menuOpen = false)}
							>
								<Icon name="logs" size={16} />Logs
							</a>
						{/if}
						<button
							type="button"
							class="um-item"
							role="menuitem"
							onclick={() => {
								menuOpen = false;
								uiMode.toggle();
							}}
						>
							<Icon name={uiMode.current === 'next' ? 'arrow-left' : 'grid'} size={16} />
							{uiModeToggleLabel(uiMode.current)}
						</button>
						<div class="um-sep"></div>
						<form action="/auth/logout" method="POST" data-sveltekit-reload>
							<button type="submit" class="um-item" role="menuitem">
								<Icon name="logout" size={16} />Sign out
							</button>
						</form>
					</div>
				{/if}
			</div>
		</div>
	</header>

	<main id="main" tabindex="-1" class="next-main">
		{@render children()}
	</main>

	<nav class="tabbar" aria-label="Main mobile">
		{#each navItems as item (item.href)}
			<a
				href={resolve(item.href)}
				class:active={isActive(item.href)}
				aria-current={isActive(item.href) ? 'page' : undefined}
			>
				<Icon name={item.icon} size={22} />
				{item.label}
			</a>
		{/each}
	</nav>

	<Toasts />
	<NextAppSheet />
</div>
