// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { hostAddressSummary, timeZoneSummary } from '../settingsSummary';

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
