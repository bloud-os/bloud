// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Which app the next-look sheet shows.
 *
 * One sheet lives in the shell. Every screen opens an app through this state,
 * and an integration chip inside the sheet switches it to the app it names.
 */

let openId = $state<string | null>(null);

export const appSheet = {
	get current(): string | null {
		return openId;
	},
	open(id: string): void {
		openId = id;
	},
	close(): void {
		openId = null;
	}
};
