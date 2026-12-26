// SPDX-License-Identifier: AGPL-3.0-only
//
// API calls go directly to the host-agent. Being loopback/trusted is a *scope*,
// not a credential: admin calls must present the runtime's API token, which the
// secrets manager writes next to secrets.json (host-agent-api-token).
import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { BLOUD_API_URL } from './config';

const run = promisify(execFile);

function delay(ms: number): Promise<void> {
  const { promise, resolve } = Promise.withResolvers<void>();
  setTimeout(resolve, ms);
  return promise;
}

const BASE_URL = BLOUD_API_URL;

/**
 * Resolves the host-agent API token, in order of cost:
 *   1. BLOUD_API_TOKEN, exported by `./bloud e2e …` and `./bloud e2e app`.
 *   2. the runtime data dir, when a runner passed BLOUD_E2E_RUNTIME_DIR.
 *   3. `./bloud token`, which reads it through the backend (dev VMs).
 * Cached: the token does not change for the lifetime of a run.
 */
let tokenPromise: Promise<string> | undefined;
function apiToken(): Promise<string> {
  tokenPromise ??= (async () => {
    if (process.env.BLOUD_API_TOKEN) return process.env.BLOUD_API_TOKEN;

    const runtimeDir = process.env.BLOUD_E2E_RUNTIME_DIR;
    if (runtimeDir) {
      return (await readFile(join(runtimeDir, 'data', 'host-agent-api-token'), 'utf8')).trim();
    }

    const { stdout } = await run('../bloud', ['token']);
    const token = stdout.trim();
    if (!token) throw new Error('./bloud token produced no output');
    return token;
  })().catch((err: unknown) => {
    tokenPromise = undefined; // let a later call retry with a clearer failure
    throw new Error(
      `host-agent API credential unavailable (set BLOUD_API_TOKEN, BLOUD_E2E_RUNTIME_DIR, ` +
        `or run ./bloud token): ${err instanceof Error ? err.message : String(err)}`,
    );
  });
  return tokenPromise;
}

/**
 * The live operation the orchestrator is running for an app, when it runs one.
 *
 * A caller reads this to answer "why is this app not running" without reading
 * the host-agent log: `cause` carries the recorded reason, and `phase` says how
 * far the attempt got.
 */
export interface AppOperation {
  node: string;
  type: string;
  phase: string;
  status: string;
  retryable?: boolean;
  cause?: string;
}

export interface InstalledApp {
  catalog_id: string;
  display_name: string;
  status: string;
  /** Set by the orchestrator when the app hits a terminal error. */
  last_error?: string;
  /** The operation in flight or the last one that ran, when there is one. */
  operation?: AppOperation | null;
  port?: number;
  is_system: boolean;
  /** Set when Bloud installs this app automatically from a setting. */
  derived?: boolean;
  /** The app has no browser UI, so the home screen draws no tile for it. */
  headless?: boolean;
}

/** An OIDC/SSO strategy shape as the catalog reports it. */
export interface SSO {
  strategy?: string;
}

/** A read that failed, as a status snapshot carries it. */
export interface ReadError {
  error: string;
}

interface InstalledAppsPayload {
  apps: InstalledApp[];
}

interface CatalogAppsPayload {
  apps: CatalogApp[];
}

/** One catalog entry, as `GET /api/apps` reports it (camelCase, unlike the
 * installed list). A check reads the SSO strategy from here to decide which
 * sign-in a page should show. */
export interface CatalogApp {
  catalogId: string;
  displayName: string;
  description?: string;
  category?: string;
  port?: number;
  isSystem?: boolean;
  sso?: SSO;
}

async function getApp(name: string): Promise<InstalledApp | null> {
  const body = await fetchJSON<InstalledAppsPayload>('/api/apps/installed');
  return body.apps.find((a) => a.catalog_id === name) ?? null;
}

/** Every installed app, system apps included. */
export async function listInstalledApps(): Promise<InstalledApp[]> {
  const body = await fetchJSON<InstalledAppsPayload>('/api/apps/installed');
  return body.apps;
}

/** Every app the catalog offers. */
export async function listCatalogApps(): Promise<CatalogApp[]> {
  const body = await fetchJSON<CatalogAppsPayload>('/api/apps');
  return body.apps;
}

/**
 * One published client credential: what the app declared, plus the facts the
 * server keeps about whether it has been read back.
 */
export interface ClientCredential {
  secret: string;
  label: string;
  reveal: string;
  rotate: string;
  reaches: string;
  snippet: string;
  revealed: boolean;
  published: boolean;
  revokesSessions: boolean;
}

/** One revealed or rotated credential value, as the reveal endpoints return it. */
export interface RevealedClientCredential {
  secret: string;
  value: string;
  snippet: string;
}

interface ClientCredentialsResponse {
  credentials?: ClientCredential[];
}

/**
 * The client credentials an installed app publishes.
 *
 * An app that declares no client access answers 404, which is the common case and
 * not a failure, so it reads back as an empty list rather than a thrown error.
 */
export async function listClientCredentials(name: string): Promise<ClientCredential[]> {
  const resp = await fetch(`${BASE_URL}/api/apps/${name}/client-credentials`, {
    headers: { Authorization: `Bearer ${await apiToken()}` },
  });
  if (resp.status === 404) return [];
  if (!resp.ok) throw new Error(`client credentials for ${name} → ${resp.status}`);
  const body = (await resp.json()) as ClientCredentialsResponse;
  return body.credentials ?? [];
}

/**
 * The instance health: `ok`, or `unhealthy` when the database or the intent loop
 * is down. A 200 means the bootstrap gate is open, not that the system is well;
 * this reads the same check the endpoint runs.
 */
export interface HealthStatus {
  status: string;
}

export async function getHealth(): Promise<HealthStatus> {
  return fetchJSON<HealthStatus>('/api/health');
}

/**
 * Whether the instance is provisioned and whether the identity provider answers.
 *
 * `authentikReady` is a live probe of the provider, so this is the read that
 * separates "the API is up" from "a user could actually sign in".
 */
export interface SetupStatus {
  setupRequired: boolean;
  authentikReady: boolean;
  authReady: boolean;
}

export async function getSetupStatus(): Promise<SetupStatus> {
  return fetchJSON<SetupStatus>('/api/setup/status');
}

/**
 * The host-versus-container DNS report the API offers as a system warning.
 *
 * A podman sandbox that captured stale resolver upstreams at boot shows up here
 * before it shows up as an app that cannot reach its OIDC issuer.
 */
export async function getSystemDiagnostics(): Promise<Record<string, unknown>> {
  return fetchJSON<Record<string, unknown>>('/api/system/diagnostics');
}

async function fetchJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(`${BASE_URL}${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${await apiToken()}`,
      ...init?.headers,
    },
  });
  if (!resp.ok) {
    throw new Error(`${init?.method ?? 'GET'} ${path} → ${resp.status}`);
  }
  return resp.json() as Promise<T>;
}

/** One raw call to the host-agent API, with the status and the body as text. */
export interface ApiResponse {
  method: string;
  path: string;
  status: number;
  ok: boolean;
  body: string;
}

/**
 * Call any host-agent endpoint and hand back what came back.
 *
 * The typed helpers above are what a test asserts on. This is the escape hatch
 * for a one-off look at an endpoint the harness has not wrapped yet, and for an
 * endpoint whose answer is not JSON.
 */
export async function request(method = 'GET', path: string, body?: string): Promise<ApiResponse> {
  const sendsBody = body !== undefined && !['GET', 'HEAD'].includes(method.toUpperCase());
  const resp = await fetch(`${BASE_URL}${path}`, {
    method,
    body: sendsBody ? body : undefined,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${await apiToken()}`,
    },
  });
  return { method, path, status: resp.status, ok: resp.ok, body: await resp.text() };
}

/**
 * Poll a read until it converges, or throw with the last value named.
 *
 * Settings writes answer at once and the orchestrator applies them on a pass,
 * so each save has the same wait shape and the same need to name both values
 * when it fails. The caller supplies only the comparison and the error text.
 */
async function waitForConvergence<T>(
  read: () => Promise<T>,
  converged: (live: T) => boolean,
  timeoutMs: number,
  failure: (live: T) => string,
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const live = await read();
    if (converged(live)) return live;
    if (Date.now() >= deadline) throw new Error(failure(live));
    await delay(500);
  }
}

/** The address setting as the API reports it. */
export interface PublicURLSettings {
  url: string;
}

/**
 * The configured address, read straight from the API. Callers use this instead
 * of the settings widget so an assertion checks what is stored rather than what
 * the UI is echoing back.
 */
export async function getPublicURL(): Promise<PublicURLSettings> {
  return fetchJSON<PublicURLSettings>('/api/settings/public-url');
}

/**
 * Save the address and return what the API stores. The PUT writes the row and
 * answers 200 with the canonical origin, so the read-back after it should agree
 * at once. The poll stays because it is the assertion, not the wait: a payload
 * the API rewrote or dropped fails here with both values named.
 */
export async function savePublicURLAndWait(url: string): Promise<PublicURLSettings> {
  const res = await fetchJSON<PublicURLSettings>(
    '/api/settings/public-url',
    { method: 'PUT', body: JSON.stringify({ url }) },
  );
  return waitForConvergence(
    getPublicURL,
    (live) => live.url === res.url,
    30_000,
    (live) => `address never converged: wanted ${res.url}, still ${live.url}`,
  );
}

/** The time zone setting as the API reports it. An empty zone is a value: it
 * means Bloud states no zone and every container keeps its image default. */
export interface TimezoneSettings {
  zone: string;
}

/**
 * The configured time zone, read straight from the API rather than from the
 * settings widget, so a check tests what is stored.
 */
export async function getTimezone(): Promise<TimezoneSettings> {
  return fetchJSON<TimezoneSettings>('/api/settings/timezone');
}

/**
 * Save the time zone and return what the API stores. The PUT writes the row and
 * answers 200 with the trimmed zone. A zone that changed moves the spec revision
 * of every container that carries `TZ`, so the pass recreates those containers
 * after the save returns; the poll here only confirms the stored value.
 */
export async function saveTimezoneAndWait(zone: string): Promise<TimezoneSettings> {
  const res = await fetchJSON<TimezoneSettings>('/api/settings/timezone', {
    method: 'PUT',
    body: JSON.stringify({ zone }),
  });
  return waitForConvergence(
    getTimezone,
    (live) => live.zone === res.zone,
    60_000,
    (live) => `time zone never converged: wanted ${res.zone}, still ${live.zone}`,
  );
}

export async function getAppStatus(name: string): Promise<string | null> {
  const app = await getApp(name);
  return app?.status ?? null;
}

/**
 * The fields of the catalog metadata that say Bloud derives the app from a
 * setting rather than an operator install.
 */
interface DerivationMetadata {
  agentRuntime?: boolean;
  agentToolsFor?: string[];
}

/**
 * Whether Bloud installs this app automatically from the inference setting.
 * The install API refuses these apps with 409 derived_app.
 */
export async function isDerivedApp(name: string): Promise<boolean> {
  const meta = await fetchJSON<DerivationMetadata>('/api/apps/' + name + '/metadata');
  return meta.agentRuntime === true || (meta.agentToolsFor?.length ?? 0) > 0;
}

/**
 * The SSO strategy the catalog declares for an app: `native-oidc`, `ldap`,
 * `forward-auth`, or `none`. Read from the catalog rather than from a spec, so
 * a rung that only makes sense for one strategy can check that the app still
 * declares it. A rung that guards nothing is a rung that has gone stale.
 */
interface SsoMetadata {
  sso?: SSO;
}

export async function getAppSSOStrategy(name: string): Promise<string> {
  const meta = await fetchJSON<SsoMetadata>('/api/apps/' + name + '/metadata');
  return meta.sso?.strategy ?? '';
}

export async function installApp(name: string): Promise<void> {
  await fetchJSON('/api/apps/' + name + '/install', {
    method: 'POST',
    body: '{}',
  });
}

export async function uninstallApp(name: string): Promise<void> {
  await fetchJSON('/api/apps/' + name + '/uninstall', {
    method: 'POST',
    body: '{}',
  });
}

export async function waitForApp(
  name: string,
  status: string,
  timeoutMs = 10 * 60_000,
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let last: InstalledApp | null = null;
  while (Date.now() < deadline) {
    const app = await getApp(name);
    if (app) last = app;
    if (app?.status === status) return;
    if (app?.status === 'error') {
      // Terminal by design: the orchestrator records `error` only on a
      // node failure and never recovers without a new install intent.
      // Keep waiting can never converge: fail now with the recorded
      // cause so the report names the real failure instead of a timeout.
      throw new Error(
        `${name} reached terminal "error" state: ${app.last_error || '(no error recorded)'}`,
      );
    }
    await delay(3_000);
  }
  throw new Error(
    `Timed out waiting for ${name} to reach "${status}" after ${timeoutMs}ms` +
      `(last state: ${last ? `${last.status}${last.last_error ? `: ${last.last_error}` : ''}` : 'not installed'})`,
  );
}

export async function ensureInstalled(name: string): Promise<void> {
  const status = await getAppStatus(name);
  if (status === 'running') return;
  if (await isDerivedApp(name)) {
    // The derived pass installs this app; the install API refuses a direct call.
    await waitForApp(name, 'running');
    return;
  }
  // Missing, errored, or mid-transition: submit an install intent (the
  // orchestrator's reset of ERROR nodes makes install idempotent: it is
  // the "Retry install" recovery path) and wait for convergence.
  await installApp(name);
  await waitForApp(name, 'running');
}

/**
 * One client credential, as the reveal endpoint hands it over. This is the only
 * API call here that returns a credential value: the descriptor list at the
 * same path deliberately has no value field at any reveal policy.
 *
 * Under `reveal: once` (the policy every app in the catalog declares) this is
 * single-use per value: a second reveal of the same credential answers 409, and
 * only a rotation produces one that can be shown again. A caller that needs the
 * value therefore has to ask before anything else has.
 */
export async function revealClientCredential(
  app: string,
  secret: string,
): Promise<RevealedClientCredential> {
  return fetchJSON<RevealedClientCredential>(
    `/api/apps/${app}/client-credentials/${secret}/reveal`,
    { method: 'POST', body: '{}' },
  );
}

/**
 * Rotates a client credential and returns the new value, which a rotation always
 * hands over (that is what makes a lost credential recoverable).
 *
 * The call is not free: rotation ends every live session the app holds and forces
 * the recreate that installs whatever change the rotation implies. A caller should
 * reach for it only when the reveal is already spent.
 */
export async function rotateClientCredential(
  app: string,
  secret: string,
): Promise<RevealedClientCredential> {
  return fetchJSON<RevealedClientCredential>(
    `/api/apps/${app}/client-credentials/${secret}/rotate`,
    { method: 'POST', body: '{}' },
  );
}

// External apps (launchers only). A launcher is a tile that opens a URL.
export interface Launcher {
  id: string;
  name: string;
  url: string;
  icon: string;
}

export async function listLaunchers(): Promise<Launcher[]> {
  return fetchJSON<Launcher[]>('/api/external-apps');
}

export interface LauncherInput {
  name: string;
  url: string;
  icon?: string;
}

export async function addLauncher(input: LauncherInput): Promise<void> {
  await fetchJSON('/api/external-apps', {
    method: 'POST',
    body: JSON.stringify({ name: input.name, url: input.url, icon: input.icon ?? '' }),
  });
}

export async function removeLauncher(id: string): Promise<void> {
  await fetchJSON('/api/external-apps/' + id, { method: 'DELETE' });
}

// The AI endpoint pool: the servers the operator added, and the four capability
// rows that point at them.
export interface AIEndpoint {
  id: string;
  name: string;
  baseUrl: string;
  models?: string[];
  hasApiKey: boolean;
  modelsError?: string;
}

export interface AICapabilitySetting {
  endpointId?: string;
  model?: string;
  servedTo?: string[];
}

export interface AISettings {
  endpoints: AIEndpoint[];
  capabilities: Record<string, AICapabilitySetting>;
}

export async function getAISettings(): Promise<AISettings> {
  return fetchJSON<AISettings>('/api/settings/ai');
}

export interface AIEndpointRequest {
  name: string;
  baseUrl: string;
  apiKey?: string;
}

/** Add one endpoint. The server discovers its models before it answers. */
export async function addAIEndpoint(body: AIEndpointRequest): Promise<AIEndpoint> {
  return fetchJSON<AIEndpoint>('/api/settings/ai/endpoints', { method: 'POST', body: JSON.stringify(body) });
}

export async function deleteAIEndpoint(id: string): Promise<void> {
  await fetchJSON('/api/settings/ai/endpoints/' + id, { method: 'DELETE' });
}

/**
 * Point one capability at an endpoint, then wait for the read to agree.
 *
 * The PUT writes the row and asks for a convergence pass. The poll is here for the
 * same reason `savePublicURLAndWait` keeps one: a row that came back rewritten or
 * dropped fails with both values named rather than as a bare mismatch later.
 */
export interface AICapabilityRequest {
  endpointId: string;
  model?: string;
}

interface AICapabilityAccepted {
  endpointId: string;
  model: string;
}

export async function setAICapability(
  capability: string,
  body: AICapabilityRequest,
): Promise<AICapabilitySetting> {
  const accepted = await fetchJSON<AICapabilityAccepted>(
    `/api/settings/ai/capabilities/${capability}`,
    { method: 'PUT', body: JSON.stringify({ model: '', ...body }) },
  );

  return waitForConvergence(
    async () => (await getAISettings()).capabilities[capability] ?? {},
    // A row with no model chosen comes back with the key absent, and the PUT
    // echoes the empty string. They are the same choice.
    (live) =>
      (live.endpointId ?? '') === accepted.endpointId && (live.model ?? '') === accepted.model,
    30_000,
    (live) =>
      `the ${capability} capability never converged: wanted ${accepted.endpointId || 'unset'}, ` +
      `still ${live.endpointId || 'unset'}`,
  );
}

/**
 * One read of the whole instance: health, provisioning, the settings, and every
 * app. A field that could not be read carries `{ error }` instead of throwing,
 * because the reason one read failed is the thing a reader needs most.
 */
export interface StatusSnapshot {
  health: HealthStatus | ReadError;
  setup: SetupStatus | ReadError;
  publicUrl: string | ReadError;
  timezone: string | ReadError;
  ai: AISettings | ReadError;
  diagnostics: Record<string, unknown> | ReadError;
  apps: InstalledApp[] | ReadError;
}

async function attempt<T>(read: () => Promise<T>): Promise<T | ReadError> {
  try {
    return await read();
  } catch (err) {
    return { error: err instanceof Error ? err.message : String(err) };
  }
}

export async function collectStatus(): Promise<StatusSnapshot> {
  const [health, setup, url, zone, ai, diagnostics, apps] = await Promise.all([
    attempt(getHealth),
    attempt(getSetupStatus),
    attempt(async () => (await getPublicURL()).url),
    attempt(async () => (await getTimezone()).zone),
    attempt(getAISettings),
    attempt(getSystemDiagnostics),
    attempt(listInstalledApps),
  ]);
  return { health, setup, publicUrl: url, timezone: zone, ai, diagnostics, apps };
}
