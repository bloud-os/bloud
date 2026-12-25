// SPDX-License-Identifier: AGPL-3.0-only
import { mkdir } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import type { Page } from '@playwright/test';
import { ensureSignedIn } from './auth';
import { Diagnostics, visibleText, type Problem } from './diagnostics';
import { appOrigin } from './origin';

/** What a capture leaves behind: the page's own words and what it broke. */
export interface SessionReview {
  url: string;
  title: string;
  text: string;
  problems: Problem[];
  pending: string[];
}

export interface HarnessSessionOptions {
  /** Sign in before a capture. Default true. */
  signedIn?: boolean;
  /**
   * The `prefers-color-scheme` the page reports. Default: whatever the browser
   * prefers, which is what a person gets and what a run leaves alone.
   */
  colorScheme?: ColorScheme;
  /** Time to let the page settle after a navigation, in milliseconds. Default 1500. */
  settleMs?: number;
  /**
   * The look to ask for when opening a Bloud route. Default: whatever
   * `BLOUD_HARNESS_LOOK` names, or the stored choice.
   */
  look?: Look;
  /**
   * True when this session created its own browser context, so `close` may close
   * the context and not only the page. `fork` sets it; a borrowed page never has it.
   */
  ownsContext?: boolean;
}

/** A filesystem-safe token for one target, for a screenshot file name. */
function slug(value: string): string {
  return value.replace(/^https?:\/\//, '').replace(/[^a-zA-Z0-9._-]+/g, '-').replace(/^-|-$/g, '');
}

/** Where and how one capture is written. */
export interface ScreenshotOptions {
  /** Capture the whole scroll height, not only the viewport. Default false. */
  fullPage?: boolean;
  /** Directory to write into. Default `BLOUD_HARNESS_OUT`, then the cwd. */
  outDir?: string;
  /**
   * Put the capture time in front of the file name. Default true.
   *
   * A timestamp keeps every capture, which is what one look or a failure record
   * wants. A directory a person keeps current wants the opposite: the same name
   * every run, so a refresh replaces the image and a diff shows what moved.
   */
  stamp?: boolean;
  /** The time a stamped name uses. Default now. Ignored when `stamp` is false. */
  at?: Date;
}

/**
 * The file name one capture writes, without touching the filesystem.
 *
 * `stamp: false` is the shape a kept-up-to-date screenshot set needs: one name
 * per screen per width, so a second run replaces the first instead of piling up.
 */
export function screenshotFileName(name: string, options: ScreenshotOptions = {}): string {
  if (options.stamp === false) return `${slug(name)}.png`;
  const when = (options.at ?? new Date()).toISOString().replace(/[:.]/g, '-');
  return `${when}-${slug(name)}.png`;
}

/**
 * Bloud's own screens, by the short name a recipe takes in place of an app id.
 *
 * `shot settings` should not need a URL. These are the routes the dashboard
 * serves, so the names are the routes without their slashes, and no app in the
 * catalog can collide with one.
 */
export const UI_ROUTES: Record<string, string> = {
  bloud: '/',
  dashboard: '/',
  catalog: '/catalog',
  chat: '/chat',
  settings: '/settings',
  'settings-general': '/settings/general',
  'settings-users': '/settings/users',
  'settings-ai': '/settings/ai',
  developer: '/developer',
  advanced: '/advanced',
  logs: '/logs',
  terminal: '/terminal',
};

/** The two color schemes a run can force. */
export type ColorScheme = 'light' | 'dark';

/** The two looks the dashboard offers: classic, and the next redesign. */
export type Look = 'classic' | 'next';

/** The query parameter the web app reads to pick a look on first load. */
export const LOOK_QUERY_PARAM = 'ui';

/** Options for a second page in a browser context of its own. */
export interface ForkOptions {
  signedIn?: boolean;
  colorScheme?: ColorScheme;
  look?: Look;
}

/** The viewport a `--mobile` run drives: the narrow layout a phone gets. */
export const MOBILE_VIEWPORT = { width: 390, height: 844 };

/**
 * Turn a target into something the browser can be sent to.
 *
 * Three shapes are accepted: a full URL, one of Bloud's own screen names, and
 * an app id, which becomes that app's subdomain origin.
 */
export function targetUrl(target: string, look?: Look | null): string {
  if (/^(https?|file):\/\//.test(target)) return target;
  const route = UI_ROUTES[target.toLowerCase()];
  if (route === undefined) return appOrigin(target);
  if (!look) return route;
  // An explicit flag beats the stored choice, so a sweep can ask for either
  // look on a browser that has already visited the other one.
  const separator = route.includes('?') ? '&' : '?';
  return `${route}${separator}${LOOK_QUERY_PARAM}=${look}`;
}

/**
 * A page driven by the harness, with the Bloud platform knowledge attached.
 *
 * The e2e suite constructs one inside a spec. The harness CLI constructs one
 * from the Playwright `page` fixture. Both then read the same diagnostics and
 * take the same path to a signed-in page, which is what keeps an ad-hoc look
 * and the gate suite from disagreeing about the UI.
 */
export class HarnessSession {
  readonly diag: Diagnostics;

  constructor(
    readonly page: Page,
    private readonly options: HarnessSessionOptions = {},
  ) {
    this.diag = new Diagnostics(page);
  }

  get signedIn(): boolean {
    return this.options.signedIn !== false;
  }

  get settleMs(): number {
    return this.options.settleMs ?? 1_500;
  }

  /** True when the run asked for the phone-width layout. */
  get mobile(): boolean {
    return process.env.BLOUD_HARNESS_MOBILE === 'true';
  }

  /**
   * The color scheme to report, or null to report the browser's own.
   *
   * An explicit option wins over `BLOUD_HARNESS_COLOR_SCHEME`, so a check can
   * ask for one scheme while the command line asked for the other.
   */
  get colorScheme(): ColorScheme | null {
    if (this.options.colorScheme) return this.options.colorScheme;
    const fromEnv = process.env.BLOUD_HARNESS_COLOR_SCHEME;
    return fromEnv === 'light' || fromEnv === 'dark' ? fromEnv : null;
  }

  /**
   * The look to request on each Bloud route, or null to leave the stored choice.
   *
   * `BLOUD_HARNESS_LOOK` may be `both` for a screenshot sweep; that names no
   * single look, so an ordinary `open` leaves the page's choice alone and the
   * sweep passes the look it wants to each `open`.
   */
  get look(): Look | null {
    if (this.options.look) return this.options.look;
    const fromEnv = process.env.BLOUD_HARNESS_LOOK;
    return fromEnv === 'classic' || fromEnv === 'next' ? fromEnv : null;
  }

  /**
   * Put the page in the viewport the run asked for.
   *
   * The runner calls this once before a recipe touches the page, so a recipe
   * and its screenshots agree on one size without any of them setting it.
   */
  async applyViewport(): Promise<void> {
    if (this.mobile) {
      await this.setViewport(MOBILE_VIEWPORT.width, MOBILE_VIEWPORT.height);
    }
  }

  /**
   * Report the color scheme the run asked for.
   *
   * `emulateMedia` retargets a live page, so one page can be read in both
   * schemes. A theme a person can only reach by changing their own system
   * settings is a theme nobody reviews, and a page can serve a different palette
   * to each one without saying so.
   */
  async applyColorScheme(): Promise<void> {
    const scheme = this.colorScheme;
    if (scheme) {
      await this.page.emulateMedia({ colorScheme: scheme });
    }
  }

  /** Sign in on the Bloud origin. No-ops when a session already exists. */
  async signIn(): Promise<void> {
    await ensureSignedIn(this.page);
  }

  /**
   * Open a target. A Bloud screen name opens that route, a bare app id opens
   * that app's origin, and anything with a scheme is used as given.
   */
  async open(target: string, look?: Look | null): Promise<void> {
    await this.page.goto(targetUrl(target, look ?? this.look), { waitUntil: 'domcontentloaded' });
    await this.settle();
    await this.page.waitForTimeout(this.settleMs);
  }

  /**
   * Wait until the page has stopped moving.
   *
   * A fixed sleep after a navigation is the wrong wait twice over: too short for
   * an app that bounces a visitor through the identity provider and back, and
   * wasted on a page that renders at once. This waits for the requests to drain,
   * then for the address to hold still, and gives up on a budget rather than
   * forever, because an app that holds a stream open never goes quiet at all.
   */
  async settle(timeoutMs = 8_000): Promise<void> {
    await this.page.waitForLoadState('networkidle', { timeout: timeoutMs }).catch(() => {});
    const deadline = Date.now() + timeoutMs;
    let last = this.page.url();
    let stableSince = Date.now();
    while (Date.now() < deadline) {
      await this.page.waitForTimeout(250);
      const url = this.page.url();
      if (url !== last) {
        last = url;
        stableSince = Date.now();
        continue;
      }
      if (Date.now() - stableSince >= 1_000) return;
    }
  }

  /**
   * Capture one screenshot and return its path.
   *
   * The directory defaults to `BLOUD_HARNESS_OUT`, which the CLI sets to
   * `<repo>/.bloud/screenshots`. An explicit `outDir` wins. See
   * `ScreenshotOptions.stamp` for the two naming shapes.
   */
  async screenshot(name: string, options: ScreenshotOptions = {}): Promise<string> {
    const dir = resolve(options.outDir ?? process.env.BLOUD_HARNESS_OUT ?? '.');
    await mkdir(dir, { recursive: true });
    const path = join(dir, screenshotFileName(name, options));
    await this.page.screenshot({ path, fullPage: options.fullPage ?? false });
    return path;
  }

  /**
   * Drive the page at one viewport size.
   *
   * A sweep of breakpoints changes the size between captures, and the viewport is
   * what a responsive layout reads, so the size and the capture must agree.
   */
  async setViewport(width: number, height: number): Promise<void> {
    await this.page.setViewportSize({ width, height });
  }

  /** What the page says and what it broke, for a review or a failure report. */
  async review(): Promise<SessionReview> {
    return {
      url: this.page.url(),
      title: await this.page.title().catch(() => ''),
      text: await visibleText(this.page).catch(() => ''),
      problems: this.diag.problems_,
      pending: this.diag.pending,
    };
  }

  /**
   * A second page in a browser context of its own, signed in or anonymous.
   *
   * A check that needs an anonymous look cannot take it on the run's own page:
   * that page holds the Authentik session, and signing out of it signs out of
   * everything behind it. The caller closes the returned session when it is done.
   */
  async fork(options: ForkOptions = {}): Promise<HarnessSession> {
    const browser = this.page.context().browser();
    if (!browser) {
      throw new Error('this page has no browser to fork a context from');
    }
    const scheme = options.colorScheme ?? this.colorScheme;
    const context = await browser.newContext(scheme ? { colorScheme: scheme } : {});
    const page = await context.newPage();
    const forked = new HarnessSession(page, {
      signedIn: options.signedIn ?? true,
      settleMs: this.settleMs,
      colorScheme: scheme ?? undefined,
      look: options.look ?? this.options.look,
      ownsContext: true,
    });
    if (forked.signedIn) {
      await forked.signIn();
    }
    return forked;
  }

  /** Close this session's page, and its context when the session created it. */
  async close(): Promise<void> {
    if (this.options.ownsContext) {
      await this.page.context().close().catch(() => {});
      return;
    }
    await this.page.close().catch(() => {});
  }
}
