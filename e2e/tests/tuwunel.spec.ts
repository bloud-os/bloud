// SPDX-License-Identifier: AGPL-3.0-only
import { expect, test } from '@playwright/test';
import { describeApp } from '../lib/app-suite';
import { appOrigin } from '@bloud/browser-harness';

// Tuwunel serves no page a person can look at: it is an API and nothing else. Every
// assertion here reads what the server agrees to do, through the public port. A config
// file that says the right thing and a server that offers the right flows are different
// facts, and only the second one is the product.
//
// The three rungs are the three a broken install breaks: the client API answers on the
// routed origin, the sign-in flow offers Bloud, and the bot account exists. What is
// asserted absent matters as much: registration is closed, because a homeserver anyone
// on the internet can register on is a spam machine.
describeApp(
  'tuwunel',
  (app) => {
    test('answers the client version probe on its routed origin', async () => {
      test.setTimeout(60_000);
      const res = await app.page.request.fetch(`${appOrigin('tuwunel')}/_matrix/client/versions`, {
        failOnStatusCode: false,
      });
      expect(res.status(), 'the homeserver must answer the version probe').toBe(200);
      const body = await res.json();
      expect(
        Array.isArray(body.versions) && body.versions.length > 0,
        'the version probe must name the spec versions it speaks',
      ).toBe(true);
    });

    interface MatrixLoginFlow {
      type: string;
      identity_providers?: MatrixIdentityProvider[];
    }

    interface MatrixIdentityProvider {
      name: string;
    }

    test('offers Bloud as a way to sign in', async () => {
      test.setTimeout(60_000);
      // The flow list is what a client reads before it shows anything. An SSO
      // provider that is configured wrongly is missing from this list on a
      // server that otherwise looks healthy, so this is the check that a
      // misnamed key does not pass silently.
      const res = await app.page.request.fetch(`${appOrigin('tuwunel')}/_matrix/client/v3/login`, {
        failOnStatusCode: false,
      });
      expect(res.status(), 'the login flow list must answer').toBe(200);
      const flows = ((await res.json()).flows ?? []) as MatrixLoginFlow[];
      const sso = flows.find((flow) => flow.type === 'm.login.sso');
      expect(sso, 'the server must offer single sign-on').toBeTruthy();
      const providers = sso.identity_providers ?? [];
      expect(
        providers.some((provider: MatrixIdentityProvider) => provider.name === 'Bloud'),
        `Bloud must be one of the offered providers, saw ${JSON.stringify(providers)}`,
      ).toBe(true);
    });

    test('holds the bot account Bloud registered', async () => {
      test.setTimeout(60_000);
      // The profile endpoint answers 200 for an account that exists and 404 for
      // one that does not, with no admin rights needed. It is the same probe the
      // allowlist uses, so this asserts the registration PostStart performed
      // landed on the server the browser reaches, not only on the one the
      // configurator dialed.
      const serverName = new URL(appOrigin('tuwunel')).hostname;
      const bot = encodeURIComponent(`@bloud-bot:${serverName}`);
      const res = await app.page.request.fetch(
        `${appOrigin('tuwunel')}/_matrix/client/v3/profile/${bot}`,
        { failOnStatusCode: false },
      );
      expect(
        res.status(),
        `the bot account @bloud-bot:${serverName} must exist on this server`,
      ).toBe(200);
    });

    test('refuses an account request from the open internet', async () => {
      test.setTimeout(60_000);
      // Registration stays closed: the only accounts on this server are the ones
      // that came through Bloud's sign-in, plus the bot. A 2xx here would mean
      // anyone who learns the hostname can create an identity on this instance.
      const res = await app.page.request.fetch(
        `${appOrigin('tuwunel')}/_matrix/client/v3/register`,
        {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          data: JSON.stringify({
            username: 'someone-off-the-internet',
            password: 'not-a-real-password',
            auth: { type: 'm.login.dummy' },
          }),
          failOnStatusCode: false,
        },
      );
      expect(
        res.status(),
        'public registration must be refused outright',
      ).toBeGreaterThanOrEqual(400);
    });
  },
  { label: 'Matrix (Tuwunel)' },
);
