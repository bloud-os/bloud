// SPDX-License-Identifier: AGPL-3.0-only
/** System API - host status and storage metrics. */
import { get } from './httpClient';

export interface SystemStats {
	cpu: number;
	memory: number;
	disk: number;
}

export interface StorageStoreUsage {
	name: string;
	path: string;
	used: number;
}

export interface StorageStats {
	used: number;
	total: number;
	free: number;
	percentage: number;
	path: string;
	stores?: StorageStoreUsage[];
}

export function fetchSystemStats(): Promise<SystemStats> {
	return get<SystemStats>('/api/system/status');
}

export function fetchStorageStats(): Promise<StorageStats> {
	return get<StorageStats>('/api/system/storage');
}
