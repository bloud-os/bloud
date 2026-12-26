// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ensureInstalled, isDerivedApp } from '../src/api';

/** Recorded calls plus a small route table keyed by `METHOD path`. */
function stubFetch(routes: Record<string, Array<{ status?: number; body: unknown }>>) {
  const calls: string[] = [];
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input));
    const method = init?.method ?? 'GET';
    const key = `${method} ${url.pathname}`;
    calls.push(key);
    const queue = routes[key];
    if (!queue || queue.length === 0) {
      return new Response(JSON.stringify({ error: 'unexpected request' }), { status: 404 });
    }
    const next = queue.length > 1 ? queue.shift()! : queue[0];
    return new Response(JSON.stringify(next.body), {
      status: next.status ?? 200,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fetchMock);
  return calls;
}

beforeEach(() => {
  process.env.BLOUD_API_TOKEN = 'test-token';
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('derived app installation', () => {
  it('recognises an app the catalog derives from a setting', async () => {
    stubFetch({
      'GET /api/apps/hermes/metadata': [{ body: { catalogId: 'hermes', agentRuntime: true } }],
      'GET /api/apps/arr-mcp/metadata': [{ body: { catalogId: 'arr-mcp', agentToolsFor: ['sonarr'] } }],
      'GET /api/apps/jellyfin/metadata': [{ body: { catalogId: 'jellyfin' } }],
    });

    expect(await isDerivedApp('hermes')).toBe(true);
    expect(await isDerivedApp('arr-mcp')).toBe(true);
    expect(await isDerivedApp('jellyfin')).toBe(false);
  });

  it('waits for a derived app instead of calling the refused install endpoint', async () => {
    const calls = stubFetch({
      'GET /api/apps/installed': [
        { body: { apps: [] } },
        { body: { apps: [{ catalog_id: 'hermes', display_name: 'Hermes', status: 'running', is_system: false }] } },
      ],
      'GET /api/apps/hermes/metadata': [{ body: { catalogId: 'hermes', agentRuntime: true } }],
    });

    await ensureInstalled('hermes');

    expect(calls).toContain('GET /api/apps/hermes/metadata');
    expect(calls).not.toContain('POST /api/apps/hermes/install');
  });

  it('still submits an install intent for an ordinary catalog app', async () => {
    const calls = stubFetch({
      'GET /api/apps/installed': [
        { body: { apps: [] } },
        { body: { apps: [{ catalog_id: 'jellyfin', display_name: 'Jellyfin', status: 'running', is_system: false }] } },
      ],
      'GET /api/apps/jellyfin/metadata': [{ body: { catalogId: 'jellyfin' } }],
      'POST /api/apps/jellyfin/install': [{ status: 202, body: {} }],
    });

    await ensureInstalled('jellyfin');

    expect(calls).toContain('POST /api/apps/jellyfin/install');
  });
});
