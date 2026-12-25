// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { ManagedUserInfo as ManagedUser } from '$lib/clients/generated/types';
import { deleteBlocked, demoteBlocked, guardUserRow } from '../userGuard';

function user(username: string, isAdmin: boolean): ManagedUser {
	return {
		id: username.length,
		username,
		name: username,
		email: `${username}@example.com`,
		is_admin: isAdmin,
		is_active: true
	};
}

const admin = user('daniel', true);
const member = user('sam', false);
const otherAdmin = user('robin', true);
// The store gives a pending member id 0 until the create confirms.
const pendingMember: ManagedUser = {
	id: 0,
	username: 'kim',
	name: 'kim',
	email: 'kim@example.com',
	is_admin: false,
	is_active: true
};

describe('guardUserRow', () => {
	it('leaves an ordinary row unguarded', () => {
		const guard = guardUserRow(member, [admin, member], 'daniel');
		expect(guard).toEqual({ lastAdmin: false, isSelf: false, pending: false, reason: '' });
	});

	it('flags a row whose create has not confirmed yet', () => {
		const guard = guardUserRow(pendingMember, [admin, pendingMember], 'daniel');
		expect(guard.pending).toBe(true);
		expect(guard.reason).toContain('still creating');
	});

	it('flags the only admin when somebody else is around', () => {
		const guard = guardUserRow(admin, [admin, member], 'robin');
		expect(guard.lastAdmin).toBe(true);
		expect(guard.reason).toContain('only admin');
	});

	it('does not flag an admin while a second admin exists', () => {
		const guard = guardUserRow(admin, [admin, otherAdmin, member], 'robin');
		expect(guard.lastAdmin).toBe(false);
		expect(guard.reason).toBe('');
	});

	it('flags the account the operator is signed in as', () => {
		const guard = guardUserRow(admin, [admin, otherAdmin], 'daniel');
		expect(guard.isSelf).toBe(true);
		expect(guard.lastAdmin).toBe(false);
		expect(guard.reason).toContain('signed in as');
	});

	it('says both when the operator is the only admin', () => {
		const guard = guardUserRow(admin, [admin, member], 'daniel');
		expect(guard.lastAdmin).toBe(true);
		expect(guard.isSelf).toBe(true);
		expect(guard.reason).toContain('signed in as');
		expect(guard.reason).toContain('only admin');
	});

	it('tolerates an unknown operator', () => {
		expect(guardUserRow(admin, [admin], null).isSelf).toBe(false);
	});
});

describe('demoteBlocked', () => {
	it('blocks making the last member of the admins group', () => {
		expect(demoteBlocked(guardUserRow(admin, [admin, member], 'robin'))).toBe(true);
	});

	it('blocks demoting yourself when you are the only admin', () => {
		expect(demoteBlocked(guardUserRow(admin, [admin, member], 'daniel'))).toBe(true);
	});

	it('allows demoting yourself while another admin is left to undo it', () => {
		expect(demoteBlocked(guardUserRow(admin, [admin, otherAdmin], 'daniel'))).toBe(false);
	});

	it('allows a demotion that leaves an admin behind', () => {
		expect(demoteBlocked(guardUserRow(admin, [admin, otherAdmin], 'robin'))).toBe(false);
	});

	it('never blocks a promotion', () => {
		expect(demoteBlocked(guardUserRow(member, [admin], 'robin'))).toBe(false);
	});

	it('blocks a role change while the row is still being created', () => {
		expect(demoteBlocked(guardUserRow(pendingMember, [admin, pendingMember], 'daniel'))).toBe(true);
	});
});

describe('deleteBlocked', () => {
	it('blocks deleting the last admin', () => {
		expect(deleteBlocked(guardUserRow(admin, [admin, member], 'robin'))).toBe(true);
	});

	it('blocks deleting your own account even with another admin present', () => {
		expect(deleteBlocked(guardUserRow(admin, [admin, otherAdmin], 'daniel'))).toBe(true);
	});

	it('allows a member and a non-last admin', () => {
		expect(deleteBlocked(guardUserRow(member, [admin, member], 'robin'))).toBe(false);
		expect(deleteBlocked(guardUserRow(admin, [admin, otherAdmin], 'robin'))).toBe(false);
	});

	it('blocks deleting a row whose create has not confirmed yet', () => {
		// A delete that lands before the create finishes leaves the new user
		// standing in the identity provider, so the deleted row comes back.
		expect(deleteBlocked(guardUserRow(pendingMember, [admin, pendingMember], 'daniel'))).toBe(true);
	});
});
