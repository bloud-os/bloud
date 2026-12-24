// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { missingIconApp } from '../src/diagnostics';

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
