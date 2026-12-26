// SPDX-License-Identifier: AGPL-3.0-only
//
// The developer graph edge wording, in both color schemes.
//
//   node harness/bin/browser.mjs run developer-edge-status
//
// A labeled edge must show its contract and its state and age. Proxy and
// within-app edges draw no label, so they must not gain a state either.

export const name = 'developer edge status';
export const description = 'a labeled developer graph edge shows its state and age in both color schemes';
export const options = { target: 'developer', open: false, timeoutMs: 4 * 60_000 };

const STATE_WORD = /(verified|not verified|not confirmed|change pending|does not match|failed)/;
const AGE = /(just now|\d+ (second|minute|hour|day)s? ago)/;

async function edgeLabels(page) {
  return page.locator('.svelte-flow__edge-label').allTextContents();
}

async function waitForEdgeLabels(page) {
  await page.waitForSelector('.svelte-flow__edge-label', { timeout: 60_000 });
  return edgeLabels(page);
}

export default async function ({ check, note, newPage }) {
  const painted = {};
  for (const scheme of ['light', 'dark']) {
    const view = await newPage({ colorScheme: scheme });
    try {
      await view.open('developer');
      const page = view.page;
      const labels = await check.must(
        `${scheme}: the developer graph draws labeled edges`,
        () => waitForEdgeLabels(page)
      );
      check.ok(
        labels.some((text) => STATE_WORD.test(text)),
        `${scheme}: a labeled edge shows its state`,
        `edge labels: ${labels.join(' | ') || '(none)'}`
      );
      const withAge = labels.find((text) => STATE_WORD.test(text) && AGE.test(text));
      check.ok(
        Boolean(withAge),
        `${scheme}: a labeled edge shows its state and age`,
        `edge labels: ${labels.join(' | ') || '(none)'}`
      );

      painted[scheme] = await page.locator('.svelte-flow__edge-label').first().evaluate((el) => {
        const style = getComputedStyle(el);
        return { color: style.color, background: style.backgroundColor };
      });
      note(`${scheme}: ${withAge ?? labels[0] ?? '(no edge label)'}`);
    } finally {
      await view.close();
    }
  }

  check.ok(
    painted.light?.background !== painted.dark?.background &&
      painted.light?.color !== painted.dark?.color,
    'the edge label follows both palettes',
    `light ${JSON.stringify(painted.light)}, dark ${JSON.stringify(painted.dark)}`
  );
}
