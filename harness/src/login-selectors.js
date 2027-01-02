// SPDX-License-Identifier: AGPL-3.0-only
//
// The Authentik prompt's selectors and button names.
//
// Plain JavaScript on purpose: `e2e/bombadil/run.mjs` runs on plain Node and
// cannot load the TypeScript harness package, so the selector strings live here
// where both the LoginPage and the runner read them.

export const LOGIN_SELECTORS = {
  username: 'input[name="uidField"]',
  password: 'input[name="password"]',
  loginButton: 'Log in',
  continueButton: 'Continue',
};
