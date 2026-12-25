// SPDX-License-Identifier: AGPL-3.0-only
/** The setup wizard hook: first-run status, its poll, and account creation. */
import { onMount } from 'svelte';
import type { CreateUserRequest, CreateUserResponse } from '$lib/clients/generated/types';
import { select } from '../bindings.svelte';
import { commands } from '../commands';
import { startSetupPoll, stopSetupPoll } from '../effects/setupPoll';
import type { CommandResult } from '../runner';

export interface SetupWizardHandle {
	readonly authentikReady: boolean;
	readonly checkingStatus: boolean;
	createAccount(input: CreateUserRequest): Promise<CommandResult<CreateUserResponse>>;
}

export function useSetupWizard(): SetupWizardHandle {
	const view = select((state) => state.setup);
	onMount(() => {
		startSetupPoll();
		return () => stopSetupPoll();
	});

	return {
		get authentikReady(): boolean {
			const state = view.current;
			if (state.phase === 'error' || state.phase === 'stale') return false;
			return state.value?.authentikReady ?? false;
		},
		get checkingStatus(): boolean {
			const state = view.current;
			return state.value === null && (state.phase === 'idle' || state.phase === 'loading');
		},
		createAccount(input): Promise<CommandResult<CreateUserResponse>> {
			return commands.createFirstUser(input);
		}
	};
}
