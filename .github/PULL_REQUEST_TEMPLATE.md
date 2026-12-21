<!-- Keep the `## Changelog` heading and its heading level: the CI check finds the
section by that heading, and it is the only copy of the release entry. -->

## What changes

Describe the change. One behavior per sentence.

## Why

State the problem this removes, or the goal it serves. Quote the exact error,
command, or string a reader must understand.

## Changelog

<!-- This section is customer-facing. Release notes are the only text about this -->
<!-- change that a user ever reads, and the reader is a person running Bloud at -->
<!-- home, not a contributor. Write what they can now do, or what no longer -->
<!-- breaks. Do not name an internal component, a Go package, a file path, a config -->
<!-- key, a refactor, or a test. -->
<!-- -->
<!-- The format is one bullet per user-visible change. Each bullet starts with a -->
<!-- category, a colon, and one sentence a person can read: -->
<!-- -->
<!--   - Added: A searchable time zone picker under Settings. -->
<!--   - Fixed: The waiting page no longer hides an app's own 503. -->
<!-- -->
<!-- The categories are Added, Changed, Deprecated, Removed, Fixed, and -->
<!-- Security. -->
<!-- Good:  - Fixed: Removing an app now asks for confirmation before it -->
<!-- deletes anything. -->
<!-- Bad:   - Fixed: Uninstall routes through appActions.uninstall with a modal. -->
<!-- -->
<!-- Replace the n/a below with your entry. Keep n/a when nothing a user sees -->
<!-- changes: the check accepts n/a and records no entry. -->
<!-- This section is the only copy of the entry. A squash merge leaves the commit -->
<!-- body on main empty, so a missing section loses the entry and the release notes -->
<!-- omit the change. `./bloud changelog --check-pr` fails the build on it. -->

n/a

## How this was verified

Name the command you ran, or say which check covers the change. If nothing
covers it, say so.
