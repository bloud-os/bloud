// SPDX-License-Identifier: AGPL-3.0-only
/**
 * HTTP Client - Base utilities for API communication
 *
 * Handles common concerns: response checking, error handling, JSON parsing.
 */

export interface HttpError {
	status: number;
	message: string;
	code?: string;
}

export interface RequestOptions extends Omit<RequestInit, 'body'> {
	body?: unknown;
}

export function isHttpError(err: unknown): err is HttpError {
	return typeof err === 'object' && err !== null && 'status' in err && 'message' in err;
}

/** Send a JSON request and return the raw response for a streaming consumer. */
export function postStream(url: string, body: unknown, signal?: AbortSignal): Promise<Response> {
	return fetch(url, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(body),
		signal
	});
}

interface ErrorCodeCarrier {
	code: unknown;
}

function errorCodeOf(data: unknown): string | undefined {
	if (typeof data === 'object' && data !== null && 'code' in data) {
		const code = (data as ErrorCodeCarrier).code;
		if (typeof code === 'string') return code;
	}
	return undefined;
}

function httpErrorOf(status: number, message: string, data: unknown): HttpError {
	const code = errorCodeOf(data);
	return code !== undefined ? { status, message, code } : { status, message };
}

/**
 * Make an HTTP request with standard error handling
 *
 * @throws HttpError on non-2xx responses
 */
export async function request<T>(url: string, options: RequestOptions = {}): Promise<T> {
	const { body, headers, ...rest } = options;

	const res = await fetch(url, {
		...rest,
		headers: {
			...(body !== undefined && { 'Content-Type': 'application/json' }),
			...headers
		},
		body: body !== undefined ? JSON.stringify(body) : undefined
	});

	if (!res.ok) {
		const data = await res.json().catch(() => ({}));
		throw httpErrorOf(res.status, data.error || `Request failed: ${res.status}`, data);
	}

	// Handle empty responses
	const text = await res.text();
	if (!text) return undefined as T;

	const contentType = res.headers.get('content-type') ?? '';
	if (!contentType.includes('application/json')) {
		throw { status: res.status, message: 'Server returned an unexpected response' } as HttpError;
	}

	try {
		return JSON.parse(text) as T;
	} catch {
		throw { status: res.status, message: 'Invalid response from server' } as HttpError;
	}
}

/**
 * Make a GET request
 */
export function get<T>(url: string, options?: Omit<RequestOptions, 'method'>): Promise<T> {
	return request<T>(url, { ...options, method: 'GET' });
}

/**
 * Make a POST request
 */
export function post<T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T> {
	return request<T>(url, { ...options, method: 'POST', body });
}

/**
 * Make a PUT request
 */
export function put<T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T> {
	return request<T>(url, { ...options, method: 'PUT', body });
}

/**
 * Make a PATCH request
 */
export function patch<T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'method' | 'body'>): Promise<T> {
	return request<T>(url, { ...options, method: 'PATCH', body });
}

/**
 * Make a DELETE request
 */
export function del<T>(url: string, options?: Omit<RequestOptions, 'method'>): Promise<T> {
	return request<T>(url, { ...options, method: 'DELETE' });
}
