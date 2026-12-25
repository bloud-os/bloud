// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it } from 'vitest';
import { LOOK_QUERY_PARAM, MOBILE_VIEWPORT, UI_ROUTES, screenshotFileName, targetUrl } from '../src/session';
import { appOrigin } from '../src/origin';
import { parseShotWidths } from '../src/config';

/**
 * A target is the one word an agent has to get right, so all three shapes are
 * pinned here: a Bloud screen name, an app id, and a full URL.
 */

describe('targetUrl', () => {
  it("opens Bloud's own screens by name", () => {
    expect(targetUrl('bloud')).toBe('/');
    expect(targetUrl('dashboard')).toBe('/');
    expect(targetUrl('catalog')).toBe('/catalog');
    expect(targetUrl('chat')).toBe('/chat');
    expect(targetUrl('settings')).toBe('/settings');
    expect(targetUrl('settings-general')).toBe('/settings/general');
    expect(targetUrl('developer')).toBe('/developer');
    expect(targetUrl('advanced')).toBe('/advanced');
    expect(targetUrl('logs')).toBe('/logs');
    expect(targetUrl('terminal')).toBe('/terminal');
  });

  it('asks for a look on a Bloud route, and leaves an app or url alone', () => {
    expect(targetUrl('dashboard', 'next')).toBe(`/?${LOOK_QUERY_PARAM}=next`);
    expect(targetUrl('settings', 'classic')).toBe(`/settings?${LOOK_QUERY_PARAM}=classic`);
    expect(targetUrl('logs', 'next')).toBe(`/logs?${LOOK_QUERY_PARAM}=next`);
    expect(targetUrl('logs', null)).toBe('/logs');
    expect(targetUrl('jellyfin', 'next')).toBe(appOrigin('jellyfin'));
    expect(targetUrl('https://example.test/x', 'next')).toBe('https://example.test/x');
  });

  it('does not care how a screen name is typed', () => {
    expect(targetUrl('Settings')).toBe(UI_ROUTES.settings);
  });

  it('turns anything else into the app subdomain origin', () => {
    expect(targetUrl('jellyfin')).toBe(appOrigin('jellyfin'));
    expect(targetUrl('paperless-ngx')).toBe(appOrigin('paperless-ngx'));
  });

  it('uses a full url exactly as given', () => {
    expect(targetUrl('https://example.test/a/b?c=1')).toBe('https://example.test/a/b?c=1');
  });
});

describe('the screen names', () => {
  it('are the routes the dashboard serves, so a name cannot drift from the app', () => {
    // Every value is a path on the dashboard origin, and `bloud` and
    // `dashboard` are the same screen spelled two ways.
    for (const route of Object.values(UI_ROUTES)) {
      expect(route.startsWith('/')).toBe(true);
    }
    expect(UI_ROUTES.bloud).toBe(UI_ROUTES.dashboard);
  });
});

describe('MOBILE_VIEWPORT', () => {
  it('is the width the responsive layouts break at', () => {
    expect(MOBILE_VIEWPORT.width).toBe(390);
  });
});

describe('screenshotFileName', () => {
  const at = new Date('2026-10-19T10:11:12.345Z');

  it('stamps the name by default, so no capture is ever lost', () => {
    expect(screenshotFileName('settings', { at })).toBe('2026-10-19T10-11-12-345Z-settings.png');
  });

  it('uses one stable name when the run keeps a directory current', () => {
    // The breakpoint set depends on this: a second run replaces the image for
    // that screen and width, so a diff shows what moved instead of what is new.
    expect(screenshotFileName('settings-1440', { stamp: false })).toBe('settings-1440.png');
    expect(screenshotFileName('settings-1440', { stamp: false, at })).toBe('settings-1440.png');
  });

  it('makes a url safe to use as a name', () => {
    expect(screenshotFileName('https://immich.localhost:8080/x', { stamp: false })).toBe(
      'immich.localhost-8080-x.png',
    );
  });
});

describe('parseShotWidths', () => {
  const original = process.env.BLOUD_SHOT_WIDTHS;

  afterEach(() => {
    if (original === undefined) delete process.env.BLOUD_SHOT_WIDTHS;
    else process.env.BLOUD_SHOT_WIDTHS = original;
  });

  it('uses the default list and reads the env override', () => {
    delete process.env.BLOUD_SHOT_WIDTHS;
    expect(parseShotWidths([390, 1440])).toEqual([390, 1440]);

    process.env.BLOUD_SHOT_WIDTHS = '390, 1440, 10, 5000, nope';
    expect(parseShotWidths([390])).toEqual([390, 1440]);
  });

  it('keeps widths above the default bound when the caller allows them', () => {
    process.env.BLOUD_SHOT_WIDTHS = '390, 5000, 10';
    expect(parseShotWidths([390], Infinity)).toEqual([390, 5000]);
  });
});
