// SPDX-License-Identifier: AGPL-3.0-only
/**
 * User operations - the admin list, shown before Authentik answers.
 *
 * The list is small and every change is local to it, so the overlay carries the
 * whole list after the change. A create appends a pending member, a delete
 * removes one, and a role change flips one flag. The confirmed read replaces the
 * claim as soon as it lands, so a pending member is never more than one pass old.
 *
 * A pending member carries `id: 0`: the server assigns the real one, and the
 * section keys its rows by username, so two creates in the same second cannot
 * collide on a key.
 */

import {
	delAdminUsersUsername,
	getAdminUsers,
	postAdminUsers,
	putAdminUsersUsernameRole
} from '$lib/clients/generated/client';
import type { ManagedUserInfo as ManagedUser, createUserRequest } from '$lib/clients/generated/types';
import type { Role } from '$lib/types';
import { getState } from '../kernel';
import { INSTANCE_KEY } from '../overlay';
import type { UsersClaim } from '../overlay';
import { commandKey } from '../reducers/commands';
import { runCommand } from '../runner';
import { loadInto, readInto } from './read';
import type { CommandResult } from '../runner';

const READ_KEY = commandKey('read', 'settings:users');

async function fetchUsers(): Promise<ManagedUser[]> {
	const res = await getAdminUsers();
	return res.users ?? [];
}

const usersLoaded = (users: ManagedUser[]) => ({
	field: 'users' as const,
	value: users,
	at: Date.now()
});

/** The read the section calls on mount. */
export function loadUsers(): Promise<CommandResult<ManagedUser[]>> {
	return runCommand({
		key: READ_KEY,
		run: () => loadInto('users', fetchUsers, usersLoaded)
	});
}

async function refreshUsers(): Promise<void> {
	await readInto(fetchUsers, usersLoaded);
}

/** The confirmed list, or an empty one before the first read. */
function confirmedUsers(): ManagedUser[] {
	return getState().settings.users.value ?? [];
}

function claim(users: ManagedUser[]): UsersClaim {
	return { users };
}

export function createUser(input: createUserRequest): Promise<CommandResult<void>> {
	const username = input.username.trim();
	const pending: ManagedUser = {
		id: 0,
		username,
		name: username,
		email: '',
		is_admin: input.role === 'admin',
		is_active: true
	};
	const next = [...confirmedUsers().filter((user) => user.username !== username), pending];
	return runCommand({
		key: commandKey('user', `create:${username}`),
		optimistic: { kind: 'settings.users', key: INSTANCE_KEY, value: claim(next) },
		failure: (reason) => `Could not create ${username}: ${reason}`,
		unconfirmed: `${username} was created but is not in the list yet`,
		run: async () => {
			await postAdminUsers({ username, password: input.password, role: input.role });
		},
		read: refreshUsers,
	});
}

export function deleteUser(username: string): Promise<CommandResult<void>> {
	const next = confirmedUsers().filter((user) => user.username !== username);
	return runCommand({
		key: commandKey('user', `delete:${username}`),
		optimistic: { kind: 'settings.users', key: INSTANCE_KEY, value: claim(next) },
		failure: (reason) => `Could not delete ${username}: ${reason}`,
		unconfirmed: `${username} is still in the list`,
		run: async () => {
			await delAdminUsersUsername(username);
		},
		read: refreshUsers,
	});
}

export function setUserRole(username: string, role: Role): Promise<CommandResult<void>> {
	const next = confirmedUsers().map((user) =>
		user.username === username ? { ...user, is_admin: role === 'admin' } : user
	);
	return runCommand({
		key: commandKey('user', `role:${username}`),
		optimistic: { kind: 'settings.users', key: INSTANCE_KEY, value: claim(next) },
		failure: (reason) => `Could not change the role for ${username}: ${reason}`,
		unconfirmed: `The role for ${username} is not live yet`,
		run: async () => {
			await putAdminUsersUsernameRole(username, { role });
		},
		read: refreshUsers,
	});
}
