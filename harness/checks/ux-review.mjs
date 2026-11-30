// SPDX-License-Identifier: AGPL-3.0-only
//
// Every screen of the dashboard, photographed, with what each one recorded.

//   node harness/bin/browser.mjs run ux-review
//   node harness/bin/browser.mjs run ux-review settings
//   node harness/bin/browser.mjs run ux-review dashboard immich
//   node harness/bin/browser.mjs run ux-review --mobile

// A review of how the product reads needs the whole surface at once, and it
// needs evidence a person can look at after the browser closes. One screenshot
// of one page answers none of that, so this check walks the screens, saves one
// image each, and prints the paths together at the end.
//
// It asserts only that each screen rendered and recorded nothing alarming.
// Whether a screen looks right is a human judgment; this file's job is to put
// the screens in front of one with the least ceremony.

export const name = 'ux review';
export const description =
  'screenshot each Bloud screen, or the ones you name, and report what each one recorded';
export const options = { target: 'bloud', timeoutMs: 8 * 60_000, open: false };

/** The screens a pass covers when the caller names none. */
const SCREENS = ['dashboard', 'catalog', 'settings'];

/**
 * An app with no icon answers 404 on purpose, and the dashboard draws a letter
 * avatar in its place. A review wants to hear which apps that is; it is not a
 * page that broke.
 */
const MISSING_ICON = /\/api\/apps\/([^/]+)\/icon$/;

/**
 * The Settings tabs, in the order the tab bar shows them, with the block each
 * one has to paint. The labels are what a person reads on screen.
 */
const SETTINGS_TABS = [
  { label: 'General', block: (settings) => settings.address.root },
  { label: 'Users', block: (settings) => settings.users.root },
  { label: 'AI', block: (settings) => settings.ai.root },
];

export default async function ({
  check,
  open,
  shot,
  note,
  args,
  target,
  targetGiven,
  session,
  harness,
  bloud,
  settings,
}) {
  const screens = targetGiven ? [target, ...args] : SCREENS;
  const suffix = session.mobile ? '-mobile' : '';
  note(`${screens.length} screen(s) at ${session.mobile ? '390px' : 'desktop'} width`);
  if (!session.signedIn) {
    note('this run is anonymous, so every screen is the sign-in flow, not the product');
  }

  const paths = [];
  for (const screen of screens) {
    await check.must(`the ${screen} screen opens`, () => open(screen));
    const path = await shot(screen + suffix);
    paths.push(`${screen.padEnd(10)} ${path}`);
    note(`${screen}: ${await session.page.title()} at ${session.page.url()}`);

    const text = (await check.text()).trim();
    check.ok(text.length > 0, `${screen} renders content`, text ? '' : 'the page painted nothing');

    // The two screens with a shape worth naming, read through the same page
    // objects the Playwright specs drive.
    if (screen === 'settings') {
      if (!session.signedIn) {
        check.skip('every Settings tab paints its own block', 'the run is anonymous');
      } else {
        // The landing tab is already open and photographed above, so this walks
        // the rest. A tab bar that renders and then shows nothing is exactly
        // what one picture of one tab cannot see.
        for (const tab of SETTINGS_TABS.slice(1)) {
          const name = `${screen}-${tab.label.toLowerCase()}${suffix}`;
          await check.must(`the ${tab.label} tab opens`, () => settings.openTab(tab.label));
          paths.push(`${name.padEnd(18)} ${await shot(name)}`);
          check.ok(
            await tab.block(settings).isVisible(),
            `the ${tab.label} tab paints its block`,
            `nothing from that tab is on screen at ${session.page.url()}`,
          );
        }
      }
    }
    if (screen === 'dashboard' || screen === 'bloud') {
      note(`  tiles: ${(await bloud.tileLabels()).join(', ') || '(the grid is empty)'}`);
    }

    // Two kinds of problem are set aside, and both are printed, because a review
    // is where you want to see them: the 401 an app answers on its own session
    // probe before the identity provider has finished, and an app with no icon.
    const setAside = { auth: 0, icons: [] };
    await check.noProblems(`${screen} loaded without problems`, (problem) => {
      if (harness.isAuthRoundTripNoise(problem)) {
        setAside.auth += 1;
        return true;
      }
      const app = MISSING_ICON.exec(problem.url ?? '');
      if (!app) return false;
      setAside.icons.push(app[1]);
      return true;
    });
    if (setAside.auth > 0) note(`  set aside ${setAside.auth} sign-in round-trip problem(s)`);
    if (setAside.icons.length > 0) {
      note(`  no icon, so a letter avatar: ${[...new Set(setAside.icons)].join(', ')}`);
    }
  }

  note('screenshots:');
  for (const line of paths) note(`  ${line}`);
}
