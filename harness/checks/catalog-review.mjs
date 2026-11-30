// SPDX-License-Identifier: AGPL-3.0-only
//
// Measure the catalog modal: frame stability, typing cost, card shape, footer
// fit. Run it with:
//
//   node harness/bin/browser.mjs run catalog-review
//   BLOUD_SHOT_WIDTHS=1440,768 node harness/bin/browser.mjs run catalog-review
//
// Each failure is a number, not an opinion: a content-sized dialog shrinks and
// recentres when a filter drops rows; an undebounced search redraws per
// keystroke; a tall card shows two rows; a crowded footer clips a word. Every
// assertion runs at each width the layout changes at.

export const name = 'catalog-review';
export const description =
  'assert the catalog dialog keeps its frame, its cards stay wide, and its footer fits';
export const options = { target: 'catalog', timeoutMs: 8 * 60_000, open: false };

/** The widths the catalog layout changes at. `BLOUD_SHOT_WIDTHS` replaces them. */
const WIDTHS = [1440, 1024, 768, 390];

/** WCAG calls a Cumulative Layout Shift under 0.1 good. Typing must stay there. */
const CLS_LIMIT = 0.1;

/** A card must be at least this many times wider than it is tall. */
const MIN_RATIO = 2;

function widthList() {
  const named = (process.env.BLOUD_SHOT_WIDTHS ?? '')
    .split(',')
    .map((w) => Number.parseInt(w.trim(), 10))
    .filter((w) => Number.isFinite(w) && w >= 240);
  return named.length > 0 ? named : WIDTHS;
}

export default async function ({ check, open, shot, note, session }) {
  for (const width of widthList()) {
    await session.page.setViewportSize({ width, height: 900 });
    await open('catalog');
    await session.page.waitForTimeout(700);

    const box = await measure(session.page);
    note(
      `${width}px  frame ${box.frame.w}x${box.frame.h}  ` +
        `${box.cols} cols x card ${box.card.w}x${box.card.h} ` +
        `(${(box.card.w / box.card.h).toFixed(2)}:1)  header ${box.header.h}px`,
    );

    check.ok(
      box.card.w / box.card.h >= MIN_RATIO,
      `${width}px: the card is wider than it is tall`,
      `card is ${box.card.w}x${box.card.h}, ratio ${(box.card.w / box.card.h).toFixed(2)}:1`,
    );

    // One clear affordance, not two. `type=search` draws a browser cancel button
    // and the field draws its own; both live at once is the defect. The custom
    // button only renders once there is text to clear, so this runs with a query
    // in the field, and it tests behaviour rather than a computed style:
    // `getComputedStyle` on `::-webkit-search-cancel-button` reports the host's
    // own values, so it cannot tell a suppressed button from an absent one.
    await session.page.locator('input[type="search"]').fill('affine');
    await session.page.waitForTimeout(400);
    check.ok(
      (await session.page.locator('.search-clear').count()) === 1,
      `${width}px: the field draws one clear button`,
      `${await session.page.locator('.search-clear').count()} found`,
    );
    check.ok(
      await nativeClearIsDead(session),
      `${width}px: the browser's own search clear is not live`,
      'a click at the right edge of the field emptied it',
    );

    await shot(`catalog-${width}`);
    await setTheme(session, 'dark');
    await shot(`catalog-${width}-dark`);
    await setTheme(session, 'light');

    // The frame must not move when the list gets shorter. This is the shift.
    const before = await frame(session.page);
    await session.page.locator('input[type="search"]').fill('affine');
    await session.page.waitForTimeout(400);
    const after = await frame(session.page);
    note(
      `        "affine": frame ${before.h}h @y${before.y} -> ${after.h}h @y${after.y}`,
    );
    check.ok(
      before.h === after.h && before.y === after.y,
      `${width}px: filtering does not resize or move the dialog`,
      `frame went ${before.h}h @y${before.y} to ${after.h}h @y${after.y}`,
    );
    await shot(`catalog-${width}-search`);

    // The zero state now holds a frame that no longer shrinks to fit it.
    await session.page.locator('input[type="search"]').fill('zzzz');
    await session.page.waitForTimeout(400);
    const empty = await frame(session.page);
    check.ok(
      empty.h === before.h,
      `${width}px: no results keeps the same frame`,
      `frame went to ${empty.h}h @y${empty.y}`,
    );
    // Read the heading directly. The harness reads visible text from leaf nodes
    // only, and this heading wraps the query in a `<code>`, so it is not a leaf.
    const zeroTitle = (await session.page.locator('.zero-title').textContent()) ?? '';
    check.ok(
      zeroTitle.includes('No apps match') && zeroTitle.includes('zzzz'),
      `${width}px: the zero state names what was searched for`,
      `heading read "${zeroTitle.trim()}"`,
    );
    await shot(`catalog-${width}-empty`);

    // Typing a whole word must not shove the layout around.
    const cls = await typingShift(session.page);
    note(`        layout shift while typing "jellyfin": ${cls}`);
    check.ok(
      Number(cls) < CLS_LIMIT,
      `${width}px: typing stays under the 0.1 layout-shift bar`,
      `CLS was ${cls}`,
    );

    // The footer holds a category, a size, and an Open action at once. At the
    // narrowest track that is the row that gives way, and it gives way by hiding
    // a word, which a screenshot review reads as intentional.
    await session.page.locator('input[type="search"]').fill('');
    await session.page.waitForTimeout(400);
    const clipped = await clippedFooter(session.page);
    check.ok(
      clipped.length === 0,
      `${width}px: no card footer clips its own text`,
      `clipped: ${clipped.join(', ')}`,
    );

    // The glyph sits in an absolutely placed span. A plain inline span sizes to
    // the line box, not the icon, so the box centered and the drawing did not.
    const off = await iconOffset(session.page);
    check.ok(
      Math.abs(off) < 1,
      `${width}px: the search icon is vertically centered`,
      `off by ${off}px`,
    );

    // The category filter is one button over a menu. It has to actually filter,
    // and opening it must not move the toolbar it hangs from.
    const filterBtn = session.page.locator('.filter-btn');
    check.ok(
      (await filterBtn.count()) === 1,
      `${width}px: the toolbar carries one filter button`,
      `${await filterBtn.count()} found`,
    );
    const headerBefore = (await measure(session.page)).header.h;
    await filterBtn.click();
    await session.page.waitForTimeout(200);
    const rows = await session.page.locator('.filter-item').count();
    check.ok(
      rows >= 2 && (await session.page.locator('.filter-menu').isVisible()),
      `${width}px: the filter menu opens with its choices`,
      `${rows} rows`,
    );
    await shot(`catalog-${width}-filter`);

    const firstCategory = await session.page
      .locator('.filter-item')
      .nth(1)
      .textContent();
    await session.page.locator('.filter-item').nth(1).click();
    await session.page.waitForTimeout(300);
    const filtered = await session.page.evaluate(() => ({
      label: document.querySelector('.filter-btn')?.textContent?.trim(),
      cats: [...new Set([...document.querySelectorAll('.app-card .app-category')].map((e) => e.textContent?.toLowerCase()))],
      menuOpen: !!document.querySelector('.filter-menu'),
    }));
    check.ok(
      filtered.cats.length === 1 && filtered.cats[0] === firstCategory?.trim().toLowerCase(),
      `${width}px: choosing a category filters the grid`,
      `grid shows ${filtered.cats.join(', ')}`,
    );
    check.ok(
      !filtered.menuOpen && filtered.label === firstCategory?.trim(),
      `${width}px: the menu closes and the button names the filter`,
      `label "${filtered.label}", menu open ${String(filtered.menuOpen)}`,
    );
    check.ok(
      (await measure(session.page)).header.h === headerBefore,
      `${width}px: the filter menu does not resize the toolbar`,
      `header went ${headerBefore}px to ${(await measure(session.page)).header.h}px`,
    );

    // Escape out of the keyboard path, then clear the filter for the next width.
    await filterBtn.click();
    await session.page.waitForTimeout(150);
    await session.page.keyboard.press('Escape');
    await session.page.waitForTimeout(150);
    check.ok(
      !(await session.page.locator('.filter-menu').count()),
      `${width}px: Escape closes the filter menu`,
      'the menu stayed open',
    );
    await filterBtn.click();
    await session.page.locator('.filter-item').first().click();
    await session.page.waitForTimeout(300);
  }
}

async function setTheme(session, theme) {
  await session.page.evaluate((t) => {
    document.documentElement.dataset.theme = t;
  }, theme);
  await session.page.waitForTimeout(200);
}

async function measure(page) {
  return page.evaluate(() => {
    const box = (el) => {
      if (!el) return { w: 0, h: 0, y: 0 };
      const r = el.getBoundingClientRect();
      return { w: Math.round(r.width), h: Math.round(r.height), y: Math.round(r.top) };
    };
    const cards = [...document.querySelectorAll('.app-card')];
    const top = cards[0]?.getBoundingClientRect().top;
    return {
      frame: box(document.querySelector('dialog[open].modal')),
      header: box(document.querySelector('.catalog-header')),
      card: box(cards[0]),
      cols: cards.filter((c) => c.getBoundingClientRect().top === top).length,
    };
  });
}

async function frame(page) {
  return page.evaluate(() => {
    const el = document.querySelector('dialog[open].modal');
    if (!el) return { h: 0, y: 0 };
    const r = el.getBoundingClientRect();
    return { h: Math.round(r.height), y: Math.round(r.top) };
  });
}

/**
 * True when nothing but the custom button can clear the field.
 *
 * Hides the custom button, clicks where the WebKit cancel button would sit, and
 * checks the text survived. Restores the field either way, so the shots after
 * this one still show a populated search.
 */
async function nativeClearIsDead(session) {
  const page = session.page;
  await page.addStyleTag({ content: '.search-clear{display:none!important}', id: 'probe' });
  const input = page.locator('input[type="search"]');
  await input.fill('affine');
  const box = await input.boundingBox();
  await page.mouse.click(box.x + box.width - 14, box.y + box.height / 2);
  await page.waitForTimeout(200);
  const survived = (await input.inputValue()) === 'affine';
  await page.evaluate(() => document.querySelector('#probe')?.remove());
  await input.fill('affine');
  await page.waitForTimeout(200);
  return survived;
}

/** How far the search glyph sits from the middle of the field, in px. */
async function iconOffset(page) {
  return page.evaluate(() => {
    const glyph = document.querySelector('.search-icon .icon');
    const input = document.querySelector('.search-input');
    if (!glyph || !input) return 999;
    const g = glyph.getBoundingClientRect();
    const i = input.getBoundingClientRect();
    return +(g.top + g.height / 2 - (i.top + i.height / 2)).toFixed(2);
  });
}

/** Which footer spans lose their own text to an ellipsis. */
async function clippedFooter(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.app-category, .app-size')]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.textContent} in ${el.className}`),
  );
}

/** Cumulative Layout Shift caused by typing one word, ignoring the typing itself. */
async function typingShift(page) {
  await page.evaluate(() => {
    window.__cls = 0;
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) {
        if (!e.hadRecentInput) window.__cls += e.value;
      }
    }).observe({ type: 'layout-shift', buffered: true });
  });
  const input = page.locator('input[type="search"]');
  await input.fill('');
  await input.pressSequentially('jellyfin', { delay: 40 });
  await page.waitForTimeout(500);
  return page.evaluate(() => window.__cls.toFixed(4));
}
