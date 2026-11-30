// SPDX-License-Identifier: AGPL-3.0-only
//
// One image per screen per breakpoint, under a stable name, so a directory of
// pictures shows what a change did to the interface.
//
//   npm run screenshots
//   node harness/bin/browser.mjs run screenshots --out screenshots
//   node harness/bin/browser.mjs run screenshots settings --out screenshots
//   BLOUD_SHOT_WIDTHS=390,1440 npm run screenshots

// A review of the interface needs the same screen at every width its layout
// changes at, and it needs the images to line up from one run to the next. A
// timestamped file name breaks that: two runs leave two pictures of one screen,
// and nothing can compare them. So each capture here takes the name the screen
// and the width already give it, and a refresh replaces the set in place.

export const name = 'screenshots';
export const description =
  'photograph each Bloud screen at each breakpoint, one stable file per pair';
export const options = { target: 'bloud', timeoutMs: 15 * 60_000, open: false };

/** The widths a pass captures. `BLOUD_SHOT_WIDTHS` replaces the list. */
const WIDTHS = [390, 768, 1024, 1440];

/** The viewport height. A full-page capture takes the whole scroll anyway. */
const HEIGHT = 900;

/**
 * The screens, in the order a visitor meets them.
 *
 * The sign-in page belongs to the identity provider, so it needs a page with no
 * session; the run's own page holds one. The rest are Bloud's own routes.
 */
const SCREENS = [
  { name: 'signin', target: 'bloud', signedIn: false },
  { name: 'dashboard', target: 'dashboard' },
  { name: 'catalog', target: 'catalog' },
  { name: 'settings', target: 'settings' },
  { name: 'settings-users', target: 'settings-users' },
  { name: 'settings-ai', target: 'settings-ai' },
  { name: 'developer', target: 'developer' },
];

/**
 * An app with no icon answers 404 on purpose, and the dashboard draws a letter
 * avatar in its place. A picture set wants to show that app; it is not a screen
 * that broke.
 */
const MISSING_ICON = /\/api\/apps\/([^/]+)\/icon$/;

/** The widths to capture, with `BLOUD_SHOT_WIDTHS` as the override. */
function widthList() {
  const named = (process.env.BLOUD_SHOT_WIDTHS ?? '')
    .split(',')
    .map((width) => Number.parseInt(width.trim(), 10))
    .filter((width) => Number.isFinite(width) && width >= 240 && width <= 4096);
  return named.length > 0 ? named : WIDTHS;
}

/**
 * The screens to capture, in the order the caller named them.
 *
 * An unknown name is reported rather than dropped: a sweep that quietly skips the
 * screen nobody typed leaves a directory that looks complete.
 */
function screenList(names) {
  const known = new Map(SCREENS.map((screen) => [screen.name, screen]));
  const picked = [];
  const unknown = [];
  for (const wanted of names) {
    const screen = known.get(wanted.toLowerCase());
    if (screen) picked.push(screen);
    else unknown.push(wanted);
  }
  return { picked, unknown };
}

/** One line per problem, so a failure says what the page recorded. */
function describe(problems) {
  return problems
    .slice(0, 6)
    .map((problem) => `${problem.kind.toUpperCase()} ${problem.detail}${problem.url ? `  ${problem.url}` : ''}`)
    .join('\n');
}

export default async function ({ check, session, newPage, note, target, targetGiven, args, harness }) {
  const requested = targetGiven ? [target, ...args] : SCREENS.map((screen) => screen.name);
  const { picked, unknown } = screenList(requested);
  if (unknown.length > 0) {
    check.fail(
      `every named screen is a known screen (${unknown.join(', ')})`,
      `name one or more of: ${SCREENS.map((screen) => screen.name).join(', ')}`,
    );
    return;
  }

  const widths = widthList();
  const outDir = process.env.BLOUD_HARNESS_OUT ?? '.bloud/screenshots';
  note(`${picked.length} screen(s) x ${widths.length} width(s) into ${outDir}`);

  const paths = [];
  const iconless = new Set();
  let authNoise = 0;
  for (const width of widths) {
    for (const screen of picked) {
      const label = `${screen.name} at ${width}px`;
      // The sign-in page needs a context with no session. The run's own page
      // holds one, and signing it out would take the rest of the sweep with it.
      const where = screen.signedIn === false ? await newPage({ signedIn: false }) : session;
      await where.setViewport(width, HEIGHT);
      try {
        await where.open(screen.target);
        const path = await where.screenshot(`${screen.name}-${width}`, {
          fullPage: true,
          stamp: false,
        });
        paths.push(`${screen.name}-${width}`.padEnd(20) + path);

        const review = await where.review();
        check.ok(
          review.text.trim().length > 0,
          `${label} renders content`,
          review.text.trim() ? '' : `the page painted nothing at ${review.url}`,
        );
        if (screen.name === 'signin') {
          check.ok(
            review.url.includes('/if/'),
            `${label} is the identity provider page`,
            `landed on ${review.url}`,
          );
        }

        // Two kinds of problem are set aside, and both are printed at the end:
        // the 401 a page answers during a sign-in round trip, and an app with no
        // icon. Neither is a screen that broke. `failures` already sets aside a
        // socket that opened, so the dev HMR channel is not counted either.
        const problems = where.diag.failures((problem) => {
          if (harness.isAuthRoundTripNoise(problem)) {
            authNoise += 1;
            return true;
          }
          const app = MISSING_ICON.exec(problem.url ?? '');
          if (!app) return false;
          iconless.add(app[1]);
          return true;
        });
        check.ok(problems.length === 0, `${label} recorded no problems`, describe(problems));
      } catch (err) {
        check.fail(`${label} was captured`, err?.message ?? String(err));
      } finally {
        if (where !== session) await where.close();
      }
    }
  }

  if (authNoise > 0) note(`set aside: ${authNoise} sign-in round-trip problem(s)`);
  for (const app of iconless) note(`set aside: ${app} has no icon, so a letter avatar`);
  note(`${paths.length} image(s):`);
  for (const line of paths) note(`  ${line}`);
}
