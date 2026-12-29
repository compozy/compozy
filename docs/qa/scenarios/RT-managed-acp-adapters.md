---
id: RT-managed-acp-adapters
area: RT
title: Install, update, and roll back the ACP adapter of a built-in provider
persona: Runtime Operator
journey: J-12-open-session-fast
expected: Built-in npx providers start an installed adapter directly with Node. Updates apply only to new sessions, a failed version never stops a session, and custom commands stay unchanged.
entry_points: compozy session; compozy provider adapter; /api/providers/{provider_id}/adapter; compozy__provider_adapter_status; compozy__provider_adapter_manage; Settings → Providers
qa_status: untested
bug_ids:
fix_status: implemented
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-acp-adapter-cold-start; MS-provider-detail-modal
---

Use an isolated home and an isolated npm cache. Do not send a prompt and do not sign in.

1. Start a Claude and a Codex session in the empty home. Confirm that the first start installs the
   baseline in `tools/acp/<package>/<version>` and that no `npm exec` process stays beside the adapter.
2. Start a second session. Confirm that npm does not run and that both sessions share one install.
3. Take the network away and use a new empty home. Confirm that the start tries `npx` after the failed
   install and that `compozy provider adapter status claude -o json` reports `failed` with a redacted
   `last_error`.
4. Put an older version in the store, then run `check` and `update`. Confirm that a running session
   keeps its version, that a new session uses the new one, and that `update` returns with the state
   `installing`.
5. Run `rollback`. Confirm `held: true`, that the next automatic check changes nothing, and that
   `update` ends the hold. A second `rollback` without a previous version returns a conflict.
6. Remove the entry point of the active version. Confirm that a new session starts with the previous
   version and that the next check repairs the store.
7. Set `provider_adapters.auto_update` to `false`. Confirm that a check reports the update and that
   no update installs. The change applies without a restart. Repeat with an empty home and a default
   provider that has an adapter. Confirm that only the first session start installs it.
8. Give the provider a custom command, a pinned version, and an `npm_config_registry` prefix. Each one
   runs byte for byte, and the status has no managed adapter. A `CLAUDE_CONFIG_DIR` prefix keeps it.
9. Stop CompozyOS during an install. Confirm that all npm processes end and that no partial version
   stays.
10. Put `package-lock=false`, `save=false`, and `node-options=--no-warnings` in the user `.npmrc`. Confirm
    that an update installs and that the adapter process has these Node options. Then set
    `min-release-age` above the age of the release. Confirm that the installed version stays, that the
    status shows the reason of npm, and that each later check tries the release again.
11. Compare CLI, HTTP, UDS, both native tools, and Settings → Providers for one provider in both
    languages.
12. Set `prefix` in the user `.npmrc`. Add `proxy` and `node-options` to `<prefix>/etc/npmrc`.
    Confirm both values in a new session. Set `proxy=null` and `node-options=` in the project `.npmrc`.
    Confirm that the next adapter process receives neither global value.
13. Remove both project overrides. Set `globalconfig` in the user file and confirm that the selected file supplies the proxy.
    Set `npm_config_globalconfig` in the launch environment. Confirm that the new file takes priority.
14. Configure a local setup wrapper with `--compozy-acp` and the exact built-in Codex command.
    Have the wrapper select a test account, remove the marker and execute the remaining arguments.
    Confirm that the adapter uses that account and that no npm process remains after installation.
    On Unix, verify that only the adapter receives the project bin paths and npm file settings.
    Repeat step 3 with the wrapper. Confirm that the wrapper receives the original `npx` command.
15. Start concurrent sessions in one directory with a Node executable that counts `--version` calls.
    Confirm one version probe for simultaneous cold starts. A second working directory must receive a separate probe.

Owning checks: `TestNodeVersion`, `TestCandidates`, `TestMatch`, `TestUpdates`, `TestNPMRegistryAnswers`,
`TestLaunchEnvironment`, `TestLocalLauncherManagedAdapter`, `TestProviderAdapterService`,
`TestProviderAdapterCLI`. They use a fake npm. CI runs them. Nobody walked this scenario yet.
