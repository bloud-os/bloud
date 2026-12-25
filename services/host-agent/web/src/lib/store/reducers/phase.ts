// SPDX-License-Identifier: AGPL-3.0-only
/** The request phase a server read is in. Shared by every projection slice. */
export type Phase = 'idle' | 'loading' | 'stale' | 'ready' | 'error';
