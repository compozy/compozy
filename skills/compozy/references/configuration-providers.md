# Provider Configuration

Keys for ACP adapters, provider usage, the provider proxy, a provider switch and sign-in recovery. The apply lifecycle and
the other keys are in `references/configuration.md`.

## Contents

- Provider adapters
- Provider usage
- Provider proxy
- Turn off a provider
- Provider sign-in recovery

## Provider Adapters

`provider_adapters.auto_update` (default `true`) installs eligible releases of the managed ACP
adapters in the background. `false` stops updates and the first background install. The daemon still
checks, reports, and repairs an installed version, and the first session start still installs the
adapter. The key is user/machine scope only and applies live. A workspace config that sets it fails to load. Use
`compozy config set provider_adapters.auto_update <true|false>`.

## Provider Usage

`[provider_usage]` is experimental, user/machine scope only, and applies live. Workspace config that
sets it fails to load (`provider_usage settings are global-only`) and profile overlays reject it
(`profile_config_key_denied`).

| Key                                               | Default | Notes                                                                                                   |
| ------------------------------------------------- | ------- | ------------------------------------------------------------------------------------------------------- |
| `provider_usage.enabled`                          | `true`  | `false` removes the menu bar item, stops collection, and empties envelopes.                             |
| `provider_usage.refresh_interval`                 | `5m`    | Background cadence, `1m`–`1h`.                                                                          |
| `provider_usage.providers.<id>.enabled`           | `true`  | Canonical built-in or configured provider ID; `false` hides that provider.                              |
| `provider_usage.providers.claude.keychain_access` | `false` | macOS consent for Keychain reads; interactive authorization is local-only; revocation clears the token. |
| `provider_usage.providers.agy.keychain_access`    | `false` | Consent to read the Antigravity CLI login on macOS, Linux, or Windows.                                  |

Use `compozy config set provider_usage.<key> <value>` or `GET/PATCH /api/settings/provider-usage`
(the PATCH body carries the complete `config` section; the response adds read-only
`keychain_supported`, `true` only on a macOS daemon). Agents may change `enabled`,
`refresh_interval`, and `providers.<id>.enabled` through `compozy__config_set`, but not
`keychain_access`: consent is operator-only. With existing consent, scheduled collection may
reread the routed Keychain item through `security` after a noninteractive metadata check. Unsafe
metadata prevents the read. An item change racing that check can briefly prompt; a 1.5-second
background timeout terminates the reader and reports `keychain_read_timeout`. Explicit local
refreshes may request OS authorization; agents cannot request interactive refreshes. CompozyOS never exchanges Claude Code or Antigravity refresh tokens. `keychain_access` under any other provider is rejected with `is only valid for agy or claude`.

On Linux, Antigravity reads the unlocked Secret Service keyring over the daemon user's D-Bus session.
On Windows, it reads the daemon user's Credential Manager. An unavailable store reports `provider_unavailable`.

## Provider Proxy

`[provider_proxy]` is experimental, user scope only, and applies live. Workspace and profile files that contain
it are refused. Agents cannot change these keys: `compozy__config_set` refuses them. Tell the operator to use
Settings → Providers → Provider proxy or `compozy provider proxy`.

| Key                                 | Default         | Notes                                                                                                    |
| ----------------------------------- | --------------- | -------------------------------------------------------------------------------------------------------- |
| `provider_proxy.enabled`            | `false`         | `true` needs `base_url`.                                                                                 |
| `provider_proxy.kind`               | `"cliproxyapi"` | The only value.                                                                                          |
| `provider_proxy.base_url`           | none            | `https`, or `http` to `localhost`, loopback or a private IP address. No path, query or user information. |
| `provider_proxy.client_key_ref`     | none            | A `vault:providers/…` or `env:` reference. A plain key is refused.                                       |
| `provider_proxy.management_key_ref` | none            | Same rule. Optional: without it, accounts, limits and waiting for quota are not available.               |
| `provider_proxy.recheck_accounts`   | `true`          | Tests accounts when quota returns. Needs the management key.                                             |
| `provider_proxy.resume_sessions`    | `true`          | `false` shows the limit and does not continue the session.                                               |
| `provider_proxy.providers.<id>`     | set on connect  | `automatic` or `direct`. The only IDs are `claude`, `codex` and `agy`.                                   |

States, routes and recovery are in `references/runtime-operations-providers.md#provider-proxy-experimental`.

## Turn Off A Provider

`providers.<id>.enabled = false` turns off a provider the operator doesn't use. It is global and
profile config only (workspace layers are rejected), applies live, and defaults to `true`. Set it with
`compozy config set providers.<id>.enabled false`, `compozy__config_set`, or
`PATCH /api/settings/providers/{name}/enabled`.

- Inventories (`compozy provider list`, `GET /api/providers`, Settings) keep the provider with
  `enabled: false`; selection surfaces (pickers, model catalog, `compozy__provider_models_list`,
  `compozy__subagent_capabilities`, usage) drop it.
- New starts, stopped-session resumes, runtime changes and loop/goal runs on it fail with
  `provider_disabled` (HTTP 409); running sessions continue. Fallback chains and roles skip it.
- The default provider can't be turned off (`provider_default_disable_rejected`); change
  `defaults.provider` first. Re-enabling removes the key and an emptied `[providers.<id>]` block.

## Provider Sign-In Recovery

`session.auth_recovery` controls how long a turn waits when the provider sign-in goes missing mid-turn:
`enabled` (default `true`), `window` (`10m`), `initial_delay` (`15s`, doubles per retry), and
`max_delay` (`1m`). It is global-only (workspace-scope writes are rejected) and restart-required. See
`references/runtime-operations-session-lifecycle.md` for the recovery behavior.
