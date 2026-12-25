// SPDX-License-Identifier: AGPL-3.0-only
/** Setup commands - create the first admin account. */
import { postSetupCreateUser } from '$lib/clients/generated/client';
import type { CreateUserRequest, CreateUserResponse } from '$lib/clients/generated/types';
import { isHttpError } from '$lib/clients/httpClient';
import { setupInvalidated } from '../actions';
import { dispatch } from '../kernel';
import { commandKey } from '../reducers/commands';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';

function setupError(err: unknown): Error {
	if (isHttpError(err) && err.message && !err.message.startsWith('Request failed:')) {
		return new Error(err.message);
	}
	return new Error('Failed to connect to server');
}

export function createFirstUser(input: CreateUserRequest): Promise<CommandResult<CreateUserResponse>> {
	return runCommand({
		key: commandKey('setup', 'create-user'),
		run: async () => {
			let data: CreateUserResponse;
			try {
				data = await postSetupCreateUser(input);
			} catch (err) {
				throw setupError(err);
			}
			if (!data.success) {
				throw new Error(data.error || 'Failed to create account');
			}
			if (data.adoptedUrl) dispatch(setupInvalidated());
			return data;
		}
	});
}
