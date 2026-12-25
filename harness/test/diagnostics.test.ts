// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { isAuthRoundTripNoise, missingIconApp } from '../src/diagnostics';

describe('isAuthRoundTripNoise', () => {
  it('matches the sign-in endpoints and the dashboard cold-load reads', () => {
    for (const path of [
      '/api/auth/me',
      '/api/apps',
      '/api/external-apps',
      '/api/settings/public-url',
      '/api/system/storage',
      '/api/system/status',
    ]) {
      expect(
        isAuthRoundTripNoise({
          kind: 'http',
          url: `http://localhost:8080${path}`,
          detail: '401 on GET',
        }),
        path,
      ).toBe(true);
    }
  });

  it('ignores other paths and other statuses', () => {
    expect(
      isAuthRoundTripNoise({
        kind: 'http',
        url: 'http://localhost:8080/api/apps/installed',
        detail: '401 on GET',
      }),
    ).toBe(false);
    expect(
      isAuthRoundTripNoise({
        kind: 'http',
        url: 'http://localhost:8080/api/apps',
        detail: '500 on GET',
      }),
    ).toBe(false);
  });

  it('reports a 403 on a cold-load path as a problem', () => {
    for (const path of [
      '/api/apps',
      '/api/external-apps',
      '/api/settings/public-url',
      '/api/system/storage',
      '/api/system/status',
    ]) {
      expect(
        isAuthRoundTripNoise({
          kind: 'http',
          url: `http://localhost:8080${path}`,
          detail: '403 on GET',
        }),
        path,
      ).toBe(false);
    }
  });

  it('reports the same cold-load path on an app origin', () => {
    for (const path of [
      '/api/apps',
      '/api/external-apps',
      '/api/settings/public-url',
      '/api/system/storage',
      '/api/system/status',
    ]) {
      expect(
        isAuthRoundTripNoise({
          kind: 'http',
          url: `http://jellyfin.localhost:8080${path}`,
          detail: '401 on GET',
        }),
        path,
      ).toBe(false);
    }
  });
});

describe('missingIconApp', () => {
  it('names the app when a problem is its missing icon', () => {
    expect(
      missingIconApp({
        kind: 'http',
        url: 'http://localhost:8080/api/apps/jellyfin/icon',
        detail: '404 on GET',
      }),
    ).toBe('jellyfin');
  });

  it('ignores other problems and other icon paths', () => {
    expect(
      missingIconApp({
        kind: 'http',
        url: 'http://localhost:8080/api/apps/jellyfin/icon?v=2',
        detail: '404 on GET',
      }),
    ).toBeNull();
    expect(missingIconApp({ kind: 'pageerror', detail: 'boom' })).toBeNull();
  });
});
