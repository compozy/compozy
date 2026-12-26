# compozy-upgrader

Native CompozyOS extension that watches official releases and runs approved updates. The heartbeat source calls `compozy update --check` and emits nothing while the install is up to date, so idle days spend zero tokens.

## Requirements

- CompozyOS >= 0.8.2
- `python3` on PATH (standard library only, no extra packages). On Windows, disable the Microsoft Store `python3.exe` execution alias and ensure a real `python3` executable is on `PATH`.

## Install

Use the catalog version to include support for Loop execution counts.

```bash
compozy extension install filipemb/compozy-upgrader --enable
```

Or from a local checkout directory:

```bash
compozy extension install /path/to/compozy-upgrader --allow-unverified --enable
```

Create the always on agent instance for `compozy-upgrader` and approve its heartbeat authority when CompozyOS prompts you. The agent uses `compozy__notify` to report releases and `compozy__config_show` to review the active config.

## How it works

- `heartbeat/source_poll` with kind `releases` runs `compozy update --check -o json` under one shared poll deadline. Equal versions (ignoring a leading `v`) emit zero items.
- A newer release emits one bounded item with daemon idle counts from `compozy status -o json`, optional GitHub release metadata (skipped if little poll budget remains), and the update recommendation on managed installs or platforms where in place self update is unsupported (such as Windows direct binary installs).
- `analyze-release` reads the release notes (and `MIGRATION_GUIDE.md` when referenced), compares them against `compozy__config_show`, and notifies the operator without changing binaries or config.
- `apply-update` is manual approval only and runs only when `managed` is `false` and `self_update_supported` is `true`. It runs `compozy drain -o json`, verifies `admission_closed` is `true`, `active_task_claims` is `0`, and at most this session is active (otherwise runs `compozy undrain -o json` and aborts), runs `compozy update -o json` (undraining if the command fails or `daemon_restarted` is `false`), and validates `compozy status -o json`, `compozy config validate`, and `compozy account status -o json`.

## Safety guarantees

- No `compozy.db` copy or restore. Migrations are forward only.
- No `sudo` and no OS specific service wrappers. The CompozyOS update coordinator owns signed verification, binary rollback, and service supervised restart on supported platforms.
- The updater checks queued, active, orphaned, and stuck Loop executions. It uses legacy task counters only on older daemons. Any `compozy status` failure, invalid counter, or unknown non idle badge reports busy.
- Zero tokens while up to date: zero items means no model call.

## Tests

```bash
python3 -B -m unittest discover -s tests -v
```
