// SPDX-License-Identifier: AGPL-3.0-only
//
// The sign-in page, in both color schemes.
//
//   node harness/bin/browser.mjs run signin-theme
//
// The sign-in page is Authentik's, styled by the stylesheet Bloud pushes to the
// brand. That split breaks quietly: the page keeps painting light to a visitor
// whose system asks for dark, and nothing errors.
//
// So this reads the colors back off the running page and compares one scheme
// against the other, so it holds whatever palette the project settles on.

export const name = 'signin-theme';
export const description = 'the sign-in page paints a different, readable palette in each color scheme';
export const options = { signedIn: false, open: false, timeoutMs: 5 * 60_000 };

const SCHEMES = ['light', 'dark'];

/** WCAG relative luminance from sRGB channels. */
function luminance([r, g, b]) {
  const channel = (v) => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4);
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

/** The WCAG contrast ratio between two colors. */
function ratio(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** `rgb(28, 25, 23)` to channels, or null when the value is not a color. */
function channels(value) {
  const parts = String(value).match(/[\d.]+/g);
  return parts && parts.length >= 3 ? parts.slice(0, 3).map(Number) : null;
}

export default async function ({ check, newPage, harness }) {
  const seen = {};

  for (const scheme of SCHEMES) {
    const page = await newPage({ signedIn: false, colorScheme: scheme });
    try {
      await page.open('bloud');
      const login = new harness.LoginPage(page.page);
      seen[scheme] = await check.must(`the sign-in page paints in the ${scheme} scheme`, () => login.palette());
      await page.screenshot(`signin-${scheme}`);
    } finally {
      await page.close();
    }
  }

  for (const scheme of SCHEMES) {
    const painted = seen[scheme];
    if (!painted) continue;
    check.ok(painted.theme === scheme, `the page resolved the ${scheme} theme`, `it recorded "${painted.theme}"`);
    const text = channels(painted.text);
    const card = channels(painted.card);
    if (text && card) {
      const contrast = ratio(text, card);
      check.ok(contrast >= 4.5, `the ${scheme} sign-in text is readable on its card`, `${contrast.toFixed(2)}:1`);
    } else {
      check.fail(`the ${scheme} sign-in page reports its colors`, `text "${painted.text}" on card "${painted.card}"`);
    }
    // The submit button is where a half-applied palette hides: the fill flips
    // through one variable and the label through another, and a page can get one
    // right and the other wrong.
    const label = channels(painted.buttonText);
    const fill = channels(painted.button);
    if (label && fill) {
      const contrast = ratio(label, fill);
      check.ok(contrast >= 4.5, `the ${scheme} sign-in button label is readable`, `${contrast.toFixed(2)}:1 on "${painted.button}"`);
    } else {
      check.fail(`the ${scheme} sign-in button reports its colors`, `"${painted.buttonText}" on "${painted.button}"`);
    }
  }

  const light = seen.light;
  const dark = seen.dark;
  if (light && dark) {
    check.ok(
      light.canvas !== dark.canvas,
      'the two schemes paint different canvases',
      `light "${light.canvas}", dark "${dark.canvas}"`,
    );
    const [a, b] = [channels(light.canvas), channels(dark.canvas)];
    if (a && b) {
      check.ok(
        luminance(a) > luminance(b),
        'the dark canvas is darker than the light one',
        `light luminance ${luminance(a).toFixed(3)}, dark ${luminance(b).toFixed(3)}`,
      );
    }
  }
}
