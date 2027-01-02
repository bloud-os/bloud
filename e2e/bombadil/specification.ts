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
// The run mutates the instance: it installs and removes Bloopfeed, and it saves
// the public address with a case-only change.

import { always } from '@antithesishq/bombadil';
import {
  actions,
  extract,
  registerCustomAction,
  weighted,
  type ActionTemplate,
} from '@antithesishq/bombadil/browser';
import { isAction } from '@antithesishq/bombadil/actions';
import {
  clicks,
  reload,
  viewports,
} from '@antithesishq/bombadil/browser/defaults/actions';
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

const TARGET_APP = 'Bloopfeed';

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
    '/logs',
    '/terminal',
    '/developer',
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
    errorShown: !!section?.querySelector('.error-message'),
  };
});

const sheet = extract((state) => {
  const dialog = state.document.querySelector('.sheet.open');
  if (!dialog) return null;
  const title = dialog.querySelector('#next-app-sheet-title')?.textContent?.trim() ?? '';
  const stateCard = dialog.querySelector('.state-card b')?.textContent?.trim() ?? '';
  const buttons = Array.from(dialog.querySelectorAll('button')).map((button) => ({
    text: (button.textContent ?? '').trim(),
    disabled: button.disabled,
  }));
  return {
    title,
    stateCard,
    confirming: !!dialog.querySelector('.confirm-box'),
    hasInstall: buttons.some((button) => button.text === 'Install' && !button.disabled),
    hasRemove: buttons.some((button) => button.text === 'Remove app'),
    hasOpen: !!dialog.querySelector('a.action-primary'),
  };
});

const home = extract((state) => {
  if ((state.document.location?.pathname ?? '') !== '/') return null;
  const launcher = state.document.querySelector('.launcher');
  if (!launcher) return null;
  const sub = launcher.querySelector('.launcher-head .sub')?.textContent ?? '';
  const match = sub.match(/\d+/);
  const headerCount = match ? Number.parseInt(match[0], 10) : null;
  const tiles = launcher.querySelectorAll('.app-tile:not(.add)').length;
  const server = state.document.querySelector('section[aria-label="Server"] .stat b');
  const serverCount = server ? Number.parseInt(server.textContent ?? '', 10) : null;
  return { headerCount, tiles, serverCount };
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

export const addressSaveShowsNoError = always(() => !address.current?.errorShown);

export const sheetActionsAgree = always(() => {
  const current = sheet.current;
  if (!current || current.title !== TARGET_APP) return true;
  if (current.confirming) return !current.hasInstall && !current.hasRemove;
  if (current.hasInstall && (current.hasRemove || current.hasOpen)) return false;
  if (current.stateCard === 'Running' && (!current.hasRemove || !current.hasOpen)) {
    return false;
  }
  if (current.stateCard === 'Setting up' && (current.hasInstall || current.hasRemove)) {
    return false;
  }
  if (current.stateCard === 'Removing' && (current.hasInstall || current.hasRemove)) {
    return false;
  }
  return true;
});

export const homeCountsAgree = always(() => {
  const current = home.current;
  if (!current) return true;
  if (current.headerCount !== null && current.headerCount !== current.tiles) return false;
  if (current.serverCount !== null && current.serverCount !== current.tiles) return false;
  return true;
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
    const input = document.querySelector<HTMLInputElement>(
      '.address-form input[type="text"]',
    );
    if (!input) return;
    input.focus();
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    if (setter) setter.call(input, value);
    else input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await new Promise((resolve) => window.setTimeout(resolve, 50));
  },
);

const saveSameAddress = registerCustomAction<[]>('saveSameAddress', async (document, window) => {
  const waitFor = async (probe: () => unknown, ms: number) => {
    const deadline = Date.now() + ms;
    while (Date.now() < deadline) {
      if (probe()) return true;
      await new Promise((resolve) => window.setTimeout(resolve, 50));
    }
    return false;
  };
  const form = document.querySelector<HTMLFormElement>('.address-form');
  const input = form?.querySelector<HTMLInputElement>('input[type="text"]');
  if (!form || !input) return;
  const response = await window.fetch('/api/settings/public-url', {
    headers: { Accept: 'application/json' },
  });
  if (!response.ok) return;
  const { url } = (await response.json()) as { url: string };
  const value = url.toUpperCase();
  input.focus();
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  if (setter) setter.call(input, value);
  else input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  const section = form.closest('section') ?? form.parentElement;
  const ackReady = await waitFor(
    () => section?.querySelector('.acknowledge input[type="checkbox"]'),
    3_000,
  );
  if (!ackReady) return;
  const ack = section?.querySelector<HTMLInputElement>(
    '.acknowledge input[type="checkbox"]',
  );
  if (ack && !ack.checked) ack.click();
  await new Promise((resolve) => window.setTimeout(resolve, 150));
  const save = Array.from(form.querySelectorAll('button')).find(
    (button) => button.textContent?.trim() === 'Save',
  );
  if (save && !save.disabled) save.click();
  await new Promise((resolve) => window.setTimeout(resolve, 400));
});

const openTargetSheet = registerCustomAction<[]>('openTargetSheet', async (document, window) => {
  const sleep = (ms: number) => new Promise((resolve) => window.setTimeout(resolve, ms));
  const find = () =>
    Array.from(document.querySelectorAll('article.card')).find(
      (card) => card.querySelector('.title')?.textContent?.trim() === 'Bloopfeed',
    )?.querySelector<HTMLElement>('.card-action');
  let action = find();
  if (!action) {
    document.querySelector<HTMLAnchorElement>('a[href="/catalog"]')?.click();
    const deadline = Date.now() + 6_000;
    while (!action && Date.now() < deadline) {
      await sleep(50);
      action = find();
    }
  }
  action?.click();
  const dialogDeadline = Date.now() + 3_000;
  while (!document.querySelector('.sheet.open') && Date.now() < dialogDeadline) {
    await sleep(50);
  }
});

const installTarget = registerCustomAction<[]>('installTarget', async (document, window) => {
  const dialog = document.querySelector('.sheet.open');
  if (!dialog) return;
  const button = Array.from(dialog.querySelectorAll('button')).find(
    (candidate) => candidate.textContent?.trim() === 'Install' && !candidate.disabled,
  );
  button?.click();
  await new Promise((resolve) => window.setTimeout(resolve, 100));
});

const askRemoveTarget = registerCustomAction<[]>('askRemoveTarget', async (document, window) => {
  const dialog = document.querySelector('.sheet.open');
  if (!dialog) return;
  const button = Array.from(dialog.querySelectorAll('button')).find(
    (candidate) => candidate.textContent?.trim() === 'Remove app',
  );
  button?.click();
  await new Promise((resolve) => window.setTimeout(resolve, 100));
});

const confirmRemoveTarget = registerCustomAction<[boolean]>(
  'confirmRemoveTarget',
  async (document, window, clearData) => {
    const dialog = document.querySelector('.sheet.open');
    if (!dialog) return;
    const label = clearData ? 'Remove and delete data' : 'Remove and keep data';
    const button = Array.from(dialog.querySelectorAll('button')).find(
      (candidate) => candidate.textContent?.trim() === label,
    );
    button?.click();
    await new Promise((resolve) => window.setTimeout(resolve, 100));
  },
);

const closeSheet = registerCustomAction<[]>('closeSheet', async (document, window) => {
  const button = document.querySelector<HTMLButtonElement>('.sheet.open .close');
  button?.click();
  await new Promise((resolve) => window.setTimeout(resolve, 100));
});

const blockedClick = /install|uninstall|remove|delete|save|confirm|restart|reset|sign out|log out|logout|revoke|rotate|restore|update|upgrade|add endpoint|enable|disable|open .* in a new tab/i;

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
    '/logs',
    '/terminal',
    '/developer',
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
    saveSameAddress(),
  ];
});

const targetAppActions = actions(() => {
  const currentSheet = sheet.current;
  const result: ActionTemplate[] = [];
  if (!currentSheet) {
    result.push(openTargetSheet());
    return result;
  }
  result.push(closeSheet());
  if (currentSheet.title !== TARGET_APP) return result;
  if (currentSheet.hasInstall) result.push(installTarget());
  if (currentSheet.hasRemove && !currentSheet.confirming) result.push(askRemoveTarget());
  if (currentSheet.confirming) {
    result.push(confirmRemoveTarget(false));
    result.push(confirmRemoveTarget(true));
  }
  return result;
});

export const exploration = weighted([
  [10, safeClicks],
  [8, routeLinksAction],
  [6, addressEdits],
  [10, targetAppActions],
  [1, settleAction],
  [1, reload],
  [1, viewports],
]);
