// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The client-access panel hook: descriptors, revealed values, and the three
 * admin actions. Revealed secrets stay in this component's memory rather than
 * the store, so they do not land in devtools or global state.
 */
import type { Descriptor } from '$lib/clientAccess';
import { commands } from '../commands';

export interface ClientAccess {
	readonly descriptors: Descriptor[];
	readonly loading: boolean;
	readonly busy: string | null;
	readonly error: string | null;
	readonly revealed: Record<string, string>;
	setError(message: string | null): void;
	load(appName: string): Promise<void>;
	reveal(appName: string, name: string): Promise<void>;
	rotate(appName: string, name: string): Promise<void>;
	revoke(appName: string, name: string): Promise<void>;
}

class ClientAccessState implements ClientAccess {
	descriptors = $state<Descriptor[]>([]);
	loading = $state(true);
	busy = $state<string | null>(null);
	error = $state<string | null>(null);
	revealed = $state<Record<string, string>>({});

	async load(appName: string): Promise<void> {
		this.loading = true;
		this.error = null;
		try {
			const result = await commands.fetchClientCredentials(appName);
			if (!result.ok) {
				this.descriptors = [];
				this.error = result.error;
				return;
			}
			this.descriptors = result.value;
		} finally {
			this.loading = false;
		}
	}

	async reveal(appName: string, name: string): Promise<void> {
		this.busy = name;
		this.error = null;
		try {
			const result = await commands.revealClientCredential(appName, name);
			if (!result.ok) {
				this.error = result.error;
				return;
			}
			this.revealed = { ...this.revealed, [name]: result.value.value };
			await this.load(appName);
		} finally {
			this.busy = null;
		}
	}

	async rotate(appName: string, name: string): Promise<void> {
		this.busy = name;
		this.error = null;
		try {
			const result = await commands.rotateClientCredential(appName, name);
			if (!result.ok) {
				this.error = result.error;
				return;
			}
			const next = { ...this.revealed };
			delete next[name];
			this.revealed = next;
			await this.load(appName);
		} finally {
			this.busy = null;
		}
	}

	async revoke(appName: string, name: string): Promise<void> {
		this.busy = name;
		this.error = null;
		try {
			const result = await commands.revokeClientSessions(appName, name);
			if (!result.ok) {
				this.error = result.error;
				return;
			}
			await this.load(appName);
		} finally {
			this.busy = null;
		}
	}

	setError(message: string | null): void {
		this.error = message;
	}
}

export function useClientAccess(): ClientAccess {
	return new ClientAccessState();
}
