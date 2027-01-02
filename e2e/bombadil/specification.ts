// SPDX-License-Identifier: AGPL-3.0-only
//
// Property-based exploration of the Bloud dashboard, catalog, and settings.
//
// Unlike the Playwright suite, this file states invariants that must hold in
// every state, and lets Bombadil choose the path between them. The Playwright
// suite keeps the fixed journeys and every regression it finds.
//
// Run it with `npm run bombadil` from `e2e/`. The runner signs in through the
// harness and passes the session cookie, so this file never handles credentials.

import { always } from '@antithesishq/bombadil';
import {
  actions,
  extract,
  registerCustomAction,
  weighted,
} from '@antithesishq/bombadil/browser';
import { isAction } from '@antithesishq/bombadil/actions';
import { clicks, reload } from '@antithesishq/bombadil/browser/defaults/actions';
import {
  noConsoleErrors,
  noHttpErrorCodes,
  noUncaughtExceptions,
  noUnhandledPromiseRejections,
} from '@antithesishq/bombadil/browser/defaults/properties';

export {
  noConsoleErrors,
  noHttpErrorCodes,
  noUncaughtExceptions,
  noUnhandledPromiseRejections,
};

const route = extract((state) => {
  const doc = state.document;
  const path = doc.location?.pathname ?? '';
  const text = (doc.body?.innerText ?? '').slice(0, 40_000);
  const knownRoutes = [
    '/',
    '/catalog',
    '/settings',
    '/settings/general',
    '/settings/users',
    '/settings/ai',
    '/advanced',
  ];
  return {
    path,
    known: knownRoutes.includes(path),
    loading: text.includes('Loading Bloud'),
    empty: text.trim() === '',
    hasNav: !!doc.querySelector('nav[aria-label="Main"], nav[aria-label="Main navigation"]'),
    rawError: /Internal Error|Internal Server Error|502 Bad Gateway|504 Gateway Timeout|404 page not found/i.test(
      text,
    ),
  };
});

const address = extract((state) => {
  const form = state.document.querySelector('.address-form');
  if (!form) return null;
  const section = form.closest('section') ?? form.parentElement;
  const save = Array.from(form.querySelectorAll('button')).find(
    (button) => button.textContent?.trim() === 'Save',
  );
  const ack = section?.querySelector('.acknowledge input[type="checkbox"]');
  return {
    saveDisabled: !(save instanceof HTMLButtonElement) || save.disabled,
    warningShown: !!section?.querySelector('.callout'),
    ackPresent: ack instanceof HTMLInputElement,
    ackChecked: ack instanceof HTMLInputElement && ack.checked,
  };
});

export const neverShowsRawErrorPage = always(() => !route.current.rawError);

export const knownRoutesRender = always(() => {
  const current = route.current;
  if (!current.known || current.loading || current.empty) return true;
  return current.hasNav;
});

export const addressSaveRequiresConsent = always(() => {
  const form = address.current;
  if (!form || form.saveDisabled) return true;
  return form.warningShown && form.ackPresent && form.ackChecked;
});

const followLink = registerCustomAction<[string]>(
  'followLink',
  async (document, _window, href) => {
    const link = document.querySelector<HTMLAnchorElement>(`a[href="${href}"]`);
    if (!link) throw new Error(`link not found: ${href}`);
    link.click();
  },
);

const settle = registerCustomAction<[]>('settle', async (_document, window) => {
  await new Promise((resolve) => window.setTimeout(resolve, 250));
});

export const settleAction = actions(() => [settle()]);

const editAddress = registerCustomAction<[string]>(
  'editAddress',
  async (document, window, value) => {
    const deadline = Date.now() + 5_000;
    let input = document.querySelector<HTMLInputElement>('.address-form input[type="text"]');
    while (!input && Date.now() < deadline) {
      await new Promise((resolve) => window.setTimeout(resolve, 50));
      input = document.querySelector<HTMLInputElement>('.address-form input[type="text"]');
    }
    if (!input) return;
    input.focus();
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    if (setter) setter.call(input, value);
    else input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
  },
);

const blockedClick = /install|uninstall|remove|delete|save|confirm|restart|reset|sign out|log out|logout|revoke|rotate|restore|update|upgrade|add endpoint|enable|disable/i;

export const safeClicks = clicks.filter((action) => {
  if (!isAction(action, 'Click')) return true;
  const fingerprint = action.Click.fingerprint;
  const label = [
    fingerprint.accessibleName,
    fingerprint.textContent,
    fingerprint.href,
  ]
    .filter(Boolean)
    .join(' ');
  return !blockedClick.test(label);
});

const routeLinks = extract((state) => {
  const safe = [
    '/',
    '/catalog',
    '/settings',
    '/settings/general',
    '/settings/users',
    '/settings/ai',
    '/advanced',
  ];
  const hrefs = Array.from(state.document.querySelectorAll('a[href]')).map(
    (link) => link.getAttribute('href') ?? '',
  );
  return [...new Set(hrefs.filter((href) => safe.includes(href)))];
});

export const routeLinksAction = actions(() =>
  routeLinks.current.map((href) => followLink(href)),
);

const addressRoute = extract(
  (state) =>
    state.document.location?.pathname === '/settings/general' ||
    !!state.document.querySelector('.address-form'),
);

const addressEdits = actions(() => {
  if (!addressRoute.current) return [];
  return [
    editAddress('https://changed.example.test'),
    editAddress('http://localhost:8080/'),
    editAddress('not a valid address'),
  ];
});

export const exploration = weighted([
  [10, safeClicks],
  [10, routeLinksAction],
  [8, addressEdits],
  [1, reload],
  [2, settleAction],
]);
