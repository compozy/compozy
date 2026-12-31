---
id: MS-web-settings-providers-redesign
area: MS
title: Providers page toolbar, status copy, and provider cards
persona: Dora
journey: J-22
expected: The Providers settings page renders ready/needs-setup/not-installed meta counts, a toolbar (provider search, Status filter button), and one provider card grid (no Rows/Cards toggle) with the pcard anatomy — glyph, display name + Default badge, status line where "Ready · N models" stays neutral (muted text, neutral dot) and only states needing attention ("Needs setup" / "Needs sign-in" / "Not installed") carry warning or danger color, and the auth summary foot ("Uses your local login" / "Key stored in Vault" / "No sign-in needed") with Edit or Set up action. New provider lives in the window head.
entry_points: web settings window Providers section
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-11-07-provider-enable-toggle.md
overlaps: MS-058; MS-web-settings-takeover-redesign
---

Introduced by the opendesign settings redesign (docs/design/opendesign/settings/settings-providers.html, implemented 2026-07-21). Visual contract evidence: .compozy/tasks/os-shell/evidence/visual/opendesign-redesigns/VC-S2/.

2026-09-28 qa-impact (ui-normie-pass settings): Rows/Cards toggle and the mono launch command were removed from the list (the command stays in the provider detail's Technical details); a filter with no matches shows "No providers match" with a "Clear filters" action. Status remains blocked-verify until re-walked.

2026-10-19 qa-impact (OpenCode launch availability): With the inherited OpenCode command, an
`opencode` file lacking execute permission and an executable `npx` on PATH must produce
`command_available: false`; Settings must not count that provider as launch-ready through npm.
Removing the native file permits npm fallback, and an executable native command remains available
without npx. Backend regression coverage lives in `TestProviderListCommandAvailableHonorsOpenCodeNPMLaunchFallback`
and `TestProviderListCommandAvailableRejectsNonExecutableOpenCode`; browser status remains
blocked-verify until re-walked.

QA impact 2026-11-07 (issue #1326, provider enable toggle): Settings → Providers gains an "Enabled" switch per provider card. Turned-off providers collapse into a "Disabled (N)" group, the header adds "· N disabled", and the Status filter gains a disabled state. Walk E2E-002 steps 1 and 4 (turn Gemini off, then back on from the group). Status reset to
`untested`; `RT-provider-enable-toggle` and the spec task_07 own the walk.

QA 2026-11-07 (issue #1326): walked in an isolated lab — see `docs/qa/reports/2026-11-07-provider-enable-toggle.md`.

## Responsive provider cards and switch feedback

1. Open Providers in a wide Settings window. Check that loading placeholders and loaded cards use the available columns and that rows stay compact in a tall window. Expand Disabled and compare its column widths with the active grid. Narrow the Settings window while keeping the browser wide. Both grids should reflow to one full-width column without horizontal scrolling. Each card shows Edit or Set up before hover. The switch sits on the center line of the logo, and Edit or Set up stays on the same line as the sign-in summary, also when the summary wraps.
2. Focus the help button beside the default provider switch. Check its provider-specific name and read why the switch is locked. Press Escape, tap the button, then tap outside. The card stays closed and the provider stays enabled.
3. In the rejected toggle case from RT-provider-enable-toggle, check that the error is announced and remains readable below the card content. The switch returns to its saved state. Open the provider and repeat in the modal.
4. Repeat in a right-to-left window. Check that the switch and its loading placeholder move to the trailing edge. Open the default provider and verify that its help and switch stay clear of the title. In Configure, check the spacing between labels and optional markers in Simple and Advanced.

## Automatic adapter updates

1. Open Settings → Providers. Below the provider cards, the Adapters group shows **Update adapters automatically**. It is on by default.
2. Turn it off. The switch keeps the new state after a reload, and a provider with a newer adapter shows the available update without an install.
3. Reject the save (for example, with a read-only config file). The switch returns to its saved state and the row shows the reason.

Validation status: the route page tests cover the save and the failure. The rendered application walk is pending.

## Provider proxy group and cards (spec `provider-proxy`, 2026-12-30)

Not walked. Use an isolated lab with the controlled proxy server of `RT-provider-proxy`.

1. Open Settings → Providers without a connection. The **Provider proxy** group shows one line and **Connect…**. The provider cards
   are the same as before.
2. Select **Connect…**. Enter an address and the client key, then select **Check and connect**. A failed check keeps the dialog open,
   and shows the error at its field or at the end of the form. Nothing is saved.
3. Connect. The group shows the address, the state, one row for each provider that can use the proxy, the two switches, **Check now**,
   **Edit…** and **Disconnect…**. Without a management key, it shows **Accounts are not visible** and **Add management key**.
4. A card of a routed provider shows its route and accounts in place of the sign-in, with **Provider proxy settings**. A provider on its
   direct sign-in keeps its card.
5. Filter by status. The filter uses the state that the card shows, also for a routed provider.
6. Turn off **Use the provider proxy**. The state reads **Off**, and the cards return to their own sign-in. The address stays.
7. Open the page on a paired device. The switches are disabled, the actions are absent, and the group says where to make the change.
8. Repeat steps 1 to 6 in `pt-BR`, at 375 px and with the keyboard only.
