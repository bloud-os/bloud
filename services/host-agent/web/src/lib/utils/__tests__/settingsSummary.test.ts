// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import {
	accountsSummary,
	aiEndpointsSummary,
	hostAddressSummary,
	timeZoneSummary
} from '../settingsSummary';

describe('hostAddressSummary', () => {
	it('shows the loaded address', () => {
		expect(hostAddressSummary('https://bloud.example.com')).toBe('https://bloud.example.com');
	});

	it('falls back before the first read lands', () => {
		expect(hostAddressSummary(null)).toBe('Your Bloud address');
	});
});

describe('timeZoneSummary', () => {
	it('names the browser zone when the browser reports one', () => {
		expect(timeZoneSummary('America/Los_Angeles', 'Europe/Berlin')).toBe(
			'Browser: America/Los_Angeles'
		);
	});

	it('uses the saved zone when the browser reports none', () => {
		expect(timeZoneSummary('', 'Europe/Berlin')).toBe('Europe/Berlin');
	});

	it('falls back when neither zone is known', () => {
		expect(timeZoneSummary('', null)).toBe('Instance time zone');
	});
});

describe('accountsSummary', () => {
	it('names the count and the admins', () => {
		expect(accountsSummary([{ is_admin: true }, { is_admin: false }, { is_admin: false }])).toBe(
			'3 accounts · admin'
		);
		expect(accountsSummary([{ is_admin: true }, { is_admin: true }])).toBe('2 accounts · 2 admins');
	});

	it('falls back before the list loads', () => {
		expect(accountsSummary([])).toBe('Accounts and roles');
	});
});

describe('aiEndpointsSummary', () => {
	it('shows Not configured with no endpoints', () => {
		expect(aiEndpointsSummary([])).toBe('Not configured');
	});

	it('names the configured endpoint count', () => {
		expect(aiEndpointsSummary([{}])).toBe('1 endpoint configured');
		expect(aiEndpointsSummary([{}, {}])).toBe('2 endpoints configured');
	});
});
