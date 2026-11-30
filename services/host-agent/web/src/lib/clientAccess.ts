// SPDX-License-Identifier: AGPL-3.0-only

/**
 * The visibility rules for a published client credential, kept out of the
 * component so they can be asserted without a browser.
 *
 * The backend sends the policy and the facts; the panel decides what a person can
 * still do. That split is the whole file.
 */

export interface Descriptor {
	secret: string;
	label: string;
	reveal: string; // never | once | always
	rotate: string; // bloud | provider | none
	reaches: string;
	snippet: string;
	revealed: boolean;
	published: boolean;
	// True only where the app can end its own sessions through the host.
	// An app that keeps sessions where Bloud cannot clear them still has a
	// rotatable credential, but a rotate logs nobody out, so the panel must
	// not offer a revoke or promise a lockout.
	revokesSessions: boolean;
}

/** A credential the operator can ever see again: unpublished or `never` cannot. */
export function revealable(cred: Descriptor): boolean {
	return cred.published && cred.reveal !== 'never';
}

/**
 * Whether a Reveal button belongs on screen right now.
 *
 * `once` means the flow that created it is the only window, so a spent reveal
 * closes the door. `always` means the value can be read back at any time, and a
 * spent reveal must not close it: an app whose credential cannot rotate has no
 * other way back, and a panel that hides the button on an `always` credential
 * leaves the operator with a password they cannot retrieve and nothing to click.
 */
export function canReveal(cred: Descriptor): boolean {
	if (!revealable(cred)) return false;
	return cred.reveal === 'always' || !cred.revealed;
}

/** Whether a Rotate button belongs on screen: Bloud or the app can produce a new value. */
export function rotateAllowed(cred: Descriptor): boolean {
	return cred.rotate === 'bloud' || cred.rotate === 'provider';
}
