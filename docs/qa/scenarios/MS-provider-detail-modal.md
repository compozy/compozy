---
id: MS-provider-detail-modal
area: MS
title: Provider detail opens as a centered modal with overlay dismissal
persona: Dora
journey: J-22
expected: In Settings → Providers, opening a provider presents a centered modal (width 720px token) on the shared entity-dialog shell — gear icon well, "Provider" eyebrow, the provider display name as title with its status and Default pills under it, Overview | Configure lane tabs mapping to inspect/edit, and a ruled footer with one primary action (Edit settings on inspect, Save provider / Create provider while editing). Overview opens on a status summary (state, sign-in, default model, and the next step when the provider is not ready) with the raw configuration in a closed "Technical details" fold. The inspect footer offers "Delete provider" / "Reset to default" only for providers that can be removed. Editing adds a Simple/Advanced toolbar (the config-source badge shows only in Advanced): Simple carries provider basics and auth ownership, Advanced appends runtime and models (harness, runtime provider, transport, base URL, default model, curated models, env and home policy). The provider name renders as locked identity on edit, never a disabled input. Clicking the overlay or pressing Esc dismisses it; Configure seeds the edit draft and Overview returns to inspect without saving.
entry_points: web Settings window → Providers → row/card click
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: web/src/systems/settings/components/provider-detail-dialog.tsx;/Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-11-07-provider-enable-toggle.md
overlaps:
---

## Steps

1. Open the Settings window → Providers.
2. Click a provider card: a centered modal opens (not a side sheet) on the Overview status summary, with "Technical details" closed.
3. Switch to Configure — the edit form appears with the name as locked identity; switch back to Overview — inspect view returns.
4. In Configure, switch to Advanced — runtime and model fields appear and the basics stay visible.
5. Click the scrim outside the modal — it closes without saving.
6. Reopen, press Esc — it closes.

2026-08-20 qa-impact: Simple/Advanced sits on a recessed `--color-canvas-tint` chrome strip against the `--color-canvas-soft` shell. Status remains untested.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Declared session environment (#828)

Use an isolated QA home and a native-CLI provider with a required Vault reference and an
optional absent `env:SSH_AUTH_SOCK` declaration. Seed only a disposable test secret.

1. Open Overview → Technical details. Session environment lists the target names and references;
   the Vault entry reports Set and the absent socket reports Optional. No resolved value or
   secret-editing input appears.
2. Compare with `compozy provider inspect <provider> -o json`: presence and source agree with
   Settings. Search the response for the disposable secret value; it must be absent.
3. Change the provider display name in Configure and save. Reopen Technical details and verify
   both declarations remain. An omitted `session_env` in the provider write preserves the map.
4. Through the settings API, send an explicit empty `session_env` object with the provider's
   launch command. Reopen the provider and verify the declarations are removed.

Validation status: focused backend and Web component tests cover these contracts; the isolated
rendered application walk remains pending.

## Refetched settings when entering Configure (#1250)

Open a provider Overview, update its command and ACP authentication method from
another settings client, and refresh the collection. Enter Configure: both
fields must show the refreshed values. Clear the authentication method and save;
the request must explicitly clear the current method rather than preserve it.

Validation: covered by the existing provider-page hook suite; rendered application
walk not run in the overloaded-host repair scope.

QA impact 2026-11-07 (issue #1326, provider enable toggle): The provider detail dialog gains the Enabled switch. The default provider's switch is locked with the hint to change `defaults.provider` first; a 422 `provider_default_disable_rejected` rolls the switch back with a toast. Full edits (PUT) never carry `enabled` and keep it. Status reset to
`untested`; `RT-provider-enable-toggle` and the spec task_07 own the walk.

QA 2026-11-07 (issue #1326): walked in an isolated lab — see `docs/qa/reports/2026-11-07-provider-enable-toggle.md`.

## Native sign-in guidance

1. Select a provider that uses its CLI for sign-in. Before the first check, switch between English and Brazilian Portuguese.
2. Confirm that Overview, Technical details, and Configure show the sign-in instructions in the selected language.
3. Run a check that returns a provider diagnostic. Confirm that a language change preserves the diagnostic.

## Responsive configuration and model sources

1. Open Configure on a provider that uses native sign-in. With a wide dialog, compare the paired status and sign-in method fields. Narrow the window until they stack in the same reading order. The default method behavior stays visible.
2. Edit a draft. Open **About sign-in method** by keyboard, then press Escape. Confirm the dialog stays open with the draft intact. Repeat with a tap and dismiss by tapping outside the tip.
3. In Advanced, choose `pi_acp`. The runtime provider input becomes required and its visible description explains why. Switch back to `acp` and verify that requirement clears.
4. Select **Key saved in CompozyOS**. Each slot has individually named help. Check that key sources, storage consequences, and missing credential warnings remain visible without opening help. Tab to both alternative sign-in modes and verify that the warning about clearing draft credentials is visible and announced before switching. Check that the launch command explains its effect even when filled in.
5. In Overview, expand Technical details. Compare each model source with its last update, count, and state. An unsuccessful first refresh shows the time of the attempt. Check that a stale source shows one warning and a failed refresh leaves its recovery message visible. Refreshing disables the action until it completes.

## Managed adapter

Use an isolated QA home and a provider whose adapter CompozyOS installs.

1. Open the provider Overview. The Adapter section shows the package, the state, the installed version, and the last check. The available version appears only when it differs from the installed version.
   At 320 and 2560 px, verify the complete package name and versions in both themes and languages.
2. Select **Check for updates**. The last check changes. When a newer release exists, the state is "Update available" and an "Update to" button shows its version.
3. Select the update button. The state changes to "Installing", then to "Up to date", without a page reload. The running sessions continue.
4. Select **Roll back to** the previous version. The installed version changes, and the section says that automatic updates wait.
5. Disconnect the network and select **Check for updates**. The section shows the reason and keeps the installed version.
6. Open a provider that uses its own command. No Adapter section appears.
7. Repeat step 1 with the app in Portuguese.

Validation status: component tests cover the states and the actions. The rendered application walk is pending.

## Provider that uses the provider proxy (spec `provider-proxy`, 2026-12-30)

Not walked. Use an isolated lab with the controlled proxy server of `RT-provider-proxy`.

1. Connect the proxy and open the Overview of Claude Code. The status is the state of the proxy route, for example **Ready**. The
   **Sign-in** row reads `Through the provider proxy · 3 of 5 accounts`. The sign-in steps, the sign-in action and the time of the
   last sign-in check are absent.
2. Select **Provider proxy settings**. The modal closes, and the **Provider proxy** group has focus.
3. Put all accounts of the provider at their limit. The status reads `Waiting for quota · 41m`. Stop the proxy. The status reads
   **The proxy does not answer**, with the cause below it.
4. Set the provider to its direct sign-in. The Overview shows its own sign-in state and steps again.
5. Repeat steps 1 to 3 in `pt-BR`.
