// SPDX-License-Identifier: AGPL-3.0-only
/**
 * External apps: the records read, and the launcher/provider write actions.
 */

import { onMount } from 'svelte';
import type { ExternalApp, ExternalAppUpdate } from '$lib/clients/settingsClient';
import type { IntentResponse } from '$lib/types';
import { select } from '../bindings.svelte';
import { commands } from '../commands';
import { externalAppsView } from '../selectors';
import type { CommandResult } from '../runner';

export interface LauncherInput {
	name: string;
	url: string;
	icon: string;
}

export interface ProviderInput {
	app: string;
	name: string;
	url: string;
	icon?: string;
	values: Record<string, Record<string, string>>;
	secrets: Record<string, string>;
}

export interface ExternalAppActions {
	addLauncher(input: LauncherInput): Promise<CommandResult<IntentResponse>>;
	addProvider(input: ProviderInput): Promise<CommandResult<IntentResponse>>;
	update(id: string, patch: ExternalAppUpdate): Promise<CommandResult<IntentResponse>>;
	remove(id: string): Promise<CommandResult<IntentResponse>>;
}

const ACTIONS: ExternalAppActions = {
	addLauncher: (input) => commands.addLauncher(input),
	addProvider: (input) => commands.addProvider(input),
	update: (id, patch) => commands.updateExternalApp(id, patch),
	remove: (id) => commands.removeExternalApp(id)
};

export function useExternalAppActions(): ExternalAppActions {
	return ACTIONS;
}

export interface ExternalAppsList {
	readonly apps: ExternalApp[];
	readonly loading: boolean;
	readonly error: string;
	refresh(): Promise<CommandResult<ExternalApp[]>>;
}

export function useExternalApps(): ExternalAppsList {
	const view = select(externalAppsView);
	onMount(() => {
		void commands.fetchExternalApps();
	});

	return {
		get apps(): ExternalApp[] {
			return view.current.apps;
		},
		get loading(): boolean {
			return view.current.loading;
		},
		get error(): string {
			return view.current.error;
		},
		refresh(): Promise<CommandResult<ExternalApp[]>> {
			return commands.fetchExternalApps();
		}
	};
}
