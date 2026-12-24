# Bloud redesign reference

`bloud-redesign.html` is the agreed mock reference for the Bloud dashboard
redesign. Open it in a browser. It is one self-contained file with hash routes
(`#home`, `#catalog`, `#app/<id>`, `#chat`, `#settings`, `#settings/users`,
`#settings/ai`, `#advanced`, `#terminal/<app>`, `#logs/<app>`, `#signin`) and a
light/dark toggle. It loads fonts and app icons from the repository through
relative paths, so keep it at this depth.

What it carries:

- A warm paper light theme and a warm brown dark theme, both with a terracotta
  accent.
- A dense Home dashboard: compact app launcher, health, address, server and
  activity cards, and a "New here?" card on the normal card surface.
- A top search field that finds apps and also routes questions to Chat.
- An app sheet with "What Bloud sets up" and a clickable "Integrations"
  section, built from the real catalogue relationships in `INTEGRATIONS.md`.
- AI settings as plain role cards for Chat, speech to text, text to speech, and
  embeddings.
- An Advanced page that shows installed apps and hides system services behind
  a toggle.
- A dense inline-prompt terminal and a raw, searchable log viewer.

`shot.mjs` captures one file at one size and optional hash:

```bash
node design/shot.mjs "$PWD/design/bloud-redesign.html" /tmp/home.png 1440 900 home
```

The reference is a static mock. It does not build, and no test reads it.
