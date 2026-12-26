# Screenshots

This directory holds one picture of every Bloud screen at every breakpoint. It
exists so a visual review needs no browser and no setup: open the folder, look at
the images, and say what is wrong.

Refresh the set with one command:

```bash
npm run screenshots
```

The command drives a running instance through the browser harness, so `./bloud
dev` must be up. It signs in with `BLOUD_E2E_USERNAME` and `BLOUD_E2E_PASSWORD`,
so the signed-in images show that account. See
[the browser harness guide](../docs/guides/browser-harness.md) for those
credentials and the options the command takes.

## What is here

Each file is one screen at one width. The name states both, and a refresh
replaces the file in place, so a diff shows what moved.

| Screen | What it shows |
|---|---|
| `signin` | The sign-in page, served by Authentik. Captured with no session. |
| `dashboard` | Home: greeting, app launcher, server card, and activity. |
| `catalog` | Catalog: search, category chips, and app cards. |
| `chat` | Chat: sessions, conversation, and composer. |
| `settings` | Settings landing: the summary rows and their links. |
| `settings-general` | Settings, General: the host address and the clock. |
| `settings-users` | Settings, Users: the accounts and the add form. |
| `settings-ai` | Settings, AI: the endpoint pool and the role cards. |
| `developer` | The developer graph: orchestrator state and warnings. |
| `advanced` | Advanced: the address, app status, tools, and system services. |
| `logs` | Logs: the app selector, search, and the raw log lines. |
| `terminal` | Terminal: the app picker and the container shell. |

| Width | What it stands for |
|---|---|
| `390` | A phone. The width the dashboard layouts break at. |
| `768` | A tablet held upright. |
| `1024` | A small laptop, and a tablet held sideways. |
| `1440` | A desktop. |

So `settings-390.png` is Settings on a phone, and `dashboard-1440.png` is the
home screen on a desktop.

## How to use it for a review

1. Make the change.
2. Run `npm run screenshots`.
3. Read the image diff in the pull request.

The images show the instance they were taken from. The catalog and the home screen
depend on which apps that instance has installed, so a set taken after an app is
installed differs from one taken before it. Refresh the whole set in one run, so
every image comes from the same instance in the same state.

## What this is not

It is not a gate. Nothing here fails a build, and no check compares these images
against a reference. A blank or broken screen does fail the run that produced it,
and that run prints what the page recorded.

The Playwright suite in `e2e/` is the gate for behavior. This directory is the
picture a person reviews.
