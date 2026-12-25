// SPDX-License-Identifier: AGPL-3.0-only
//
// One image per screen per breakpoint, under a stable name, so a directory of
// pictures shows what a change did to the interface.
//
//   npm run screenshots
//   node harness/bin/browser.mjs run screenshots --out screenshots
//   node harness/bin/browser.mjs run screenshots --look both --out screenshots
//   node harness/bin/browser.mjs run screenshots --look next settings --out /tmp/shots
//   node harness/bin/browser.mjs run screenshots settings --out screenshots
//   BLOUD_SHOT_WIDTHS=390,1440 npm run screenshots

// A review of the interface needs the same screen at every width its layout
// changes at, and it needs the images to line up from one run to the next. A
// timestamped file name breaks that: two runs leave two pictures of one screen,
// and nothing can compare them. So each capture here takes the name the screen
// and the width already give it, and a refresh replaces the set in place.

export const name = 'screenshots';
export const description =
  'photograph each Bloud screen at each breakpoint in the classic look, the next look, or both';
export const options = { target: 'bloud', timeoutMs: 15 * 60_000, open: false };

/** The widths a pass captures. `BLOUD_SHOT_WIDTHS` replaces the list. */
const WIDTHS = [390, 768, 1024, 1440];

/** The viewport height. A full-page capture takes the whole scroll anyway. */
const HEIGHT = 900;

/** The looks this sweep can capture. */
const LOOKS = ['classic', 'next'];

/**
 * The screens, in the order a visitor meets them.
 *
 * `looks` names the looks a screen belongs to. The next look writes its images
 * under a `next-` prefix, so both looks can share one directory without one
 * overwriting the other. The sign-in page belongs to the identity provider, so
 * it needs a page with no session and has one set for both looks.
 */
const SCREENS = [
  { name: 'signin', target: 'bloud', signedIn: false, looks: ['classic'] },
  { name: 'dashboard', target: 'dashboard', looks: ['classic', 'next'] },
  { name: 'catalog', target: 'catalog', looks: ['classic', 'next'] },
  { name: 'chat', target: 'chat', looks: ['next'] },
  { name: 'settings', target: 'settings', looks: ['classic', 'next'] },
  { name: 'settings-general', target: 'settings-general', looks: ['next'] },
  { name: 'settings-users', target: 'settings-users', looks: ['classic', 'next'] },
  { name: 'settings-ai', target: 'settings-ai', looks: ['classic', 'next'] },
  { name: 'developer', target: 'developer', looks: ['classic', 'next'] },
  { name: 'advanced', target: 'advanced', looks: ['next'] },
  { name: 'logs', target: 'logs', looks: ['next'] },
  { name: 'terminal', target: 'terminal', looks: ['next'] },
];

/** The looks a `--look` value names, or null for a word it does not know. */
function lookList(value) {
  if (value === 'both') return [...LOOKS];
  if (LOOKS.includes(value)) return [value];
  return null;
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
  const lookValue = process.env.BLOUD_HARNESS_LOOK ?? 'classic';
  const looks = lookList(lookValue);
  if (!looks) {
    check.fail(
      `the look is one of: ${LOOKS.join(', ')}, both`,
      `BLOUD_HARNESS_LOOK holds ${JSON.stringify(lookValue)}`,
    );
    return;
  }

  const requested = targetGiven ? [target, ...args] : SCREENS.map((screen) => screen.name);
  const { picked, unknown } = screenList(requested);
  if (unknown.length > 0) {
    check.fail(
      `every named screen is a known screen (${unknown.join(', ')})`,
      `name one or more of: ${SCREENS.map((screen) => screen.name).join(', ')}`,
    );
    return;
  }
  if (targetGiven) {
    const offLook = picked.filter((screen) => !looks.some((look) => screen.looks.includes(look)));
    if (offLook.length > 0) {
      check.fail(
        `every named screen is part of the ${lookValue} look`,
        `${offLook.map((screen) => screen.name).join(', ')} belongs to another look; ` +
          'pass --look next, --look classic, or --look both',
      );
      return;
    }
  }

  const captures = [];
  for (const look of looks) {
    for (const screen of picked) {
      if (!screen.looks.includes(look)) continue;
      captures.push({
        ...screen,
        look,
        name: `${look === 'next' ? 'next-' : ''}${screen.name}`,
      });
    }
  }

  const widths = harness.parseShotWidths(WIDTHS);
  const outDir = process.env.BLOUD_HARNESS_OUT ?? '.bloud/screenshots';
  note(`${captures.length} screen(s) x ${widths.length} width(s) into ${outDir} (look: ${lookValue})`);

  const paths = [];
  const iconless = new Set();
  let authNoise = 0;
  for (const screen of captures) {
    for (const width of widths) {
      const label = `${screen.name} at ${width}px`;
      // The sign-in page needs a context with no session. The run's own page
      // holds one, and signing it out would take the rest of the sweep with it.
      const where = screen.signedIn === false ? await newPage({ signedIn: false }) : session;
      await where.setViewport(width, HEIGHT);
      try {
        await where.open(screen.target, screen.look);
        const path = await where.screenshot(`${screen.name}-${width}`, {
          fullPage: true,
          stamp: false,
        });
        paths.push(`${screen.name}-${width}`.padEnd(28) + path);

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
          // The classic home screen reads its external apps before the session
          // identifies the caller, so it answers 401 on a cold load.
          if (
            problem.kind === 'http' &&
            /\b401\b/.test(problem.detail) &&
            /\/api\/external-apps$/.test(problem.url ?? '')
          ) {
            authNoise += 1;
            return true;
          }
          const app = harness.missingIconApp(problem);
          if (!app) return false;
          iconless.add(app);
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
