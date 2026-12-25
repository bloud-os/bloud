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

`screenshots/` holds one picture of every mock screen at every breakpoint. Each
file name states the screen and the width, for example `home-390.png` is Home on
a phone. Use them for a visual review without a browser.

`shot.mjs` captures one file at one size and optional hash:

```bash
node design/shot.mjs "$PWD/design/bloud-redesign.html" /tmp/home.png 1440 900 home
```

To refresh the whole set:

```bash
for spec in "home:home" "catalog:catalog" "app-jellyfin:app/jellyfin" "chat:chat" \
  "settings:settings" "settings-users:settings/users" "settings-ai:settings/ai" \
  "advanced:advanced" "terminal-immich:terminal/immich" "logs:logs" "signin:signin"; do
  name=${spec%%:*}; hash=${spec#*:}
  for dims in "390:844" "768:1024" "1024:768" "1440:900"; do
    w=${dims%%:*}; h=${dims#*:}
    node design/shot.mjs "$PWD/design/bloud-redesign.html" \
      "design/screenshots/${name}-${w}.png" "$w" "$h" "$hash"
  done
done
```

The reference is a static mock. It does not build, and no test reads it.
