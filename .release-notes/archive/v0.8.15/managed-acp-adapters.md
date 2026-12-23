---
title: CompozyOS installs, updates and rolls back provider adapters
type: feature
---

Claude, Codex, Qwen Code and the providers that use Pi need an adapter package from npm. CompozyOS
now installs that adapter itself and starts it directly, so a new session no longer runs `npx`
first. The first install is the version that this release was tested with. If an install fails, the
session still starts with `npx`.

The provider details in **Settings → Providers** show the installed version and any available
update.

- **Updates.** The daemon now reads npm about every 6 hours. It installs a release that is at least
  24 hours old, and uses it only after the adapter answers a test start. Running sessions keep their
  version. If the active version does not start, CompozyOS uses the previous one.
- **Turn off automatic updates.** Turn off **Update adapters automatically** in Settings →
  Providers, or run `compozy config set provider_adapters.auto_update false`. The daemon still reads
  npm to show available updates, and the first session start still installs the adapter.
- **Roll back.** Select **Roll back to** the previous version in the provider details, or run
  `compozy provider adapter rollback claude`. Automatic updates then wait for a newer release or for
  your next manual update.

A provider with your own command, a pinned version or extra arguments runs unchanged. The adapters
use disk space in `$COMPOZY_HOME/tools/acp`.

## Migration notes

The upgrade needs no action. If you restore a pre-upgrade backup to run an older release but keep
the current `config.toml`, remove its `[provider_adapters]` section first. An older release refuses
a file with that section.
