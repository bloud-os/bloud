// SPDX-License-Identifier: AGPL-3.0-only
/** Setup API - first-run status and admin creation. */
import { get, post } from './httpClient';

export interface SetupStatus {
	setupRequired: boolean;
	authentikReady: boolean;
	authReady?: boolean;
	systemReady?: boolean;
	systemAppsNotReady?: string[];
}

export interface CreateUserRequest {
	username: string;
	password: string;
}

export interface CreateUserResponse {
	success: boolean;
	error?: string;
	adoptedUrl?: string;
}

export function fetchSetupStatus(): Promise<SetupStatus> {
	return get<SetupStatus>('/api/setup/status');
}

export function createFirstUser(input: CreateUserRequest): Promise<CreateUserResponse> {
	return post<CreateUserResponse>('/api/setup/create-user', input);
}
