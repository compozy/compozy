---
id: BR-browser-bind-import-consent
area: BR
title: Limit import consent to one fixture source and destination
persona: Dora
journey: J-integrated-browser
expected: Import starts disabled. An enabled host needs an adapter before it can issue consent for one source and destination.
entry_points: Settings → Browser → Import cookies
qa_status: pending
bug_ids: BUG-20261219-browser-user-settings
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0
evidence: evidence/2026-12-19-integrated-browser/settings-user.txt;evidence/2026-12-19-integrated-browser/settings-lt.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S12 · US-023 · UT-049 · E2E-014

1. Use synthetic source metadata and a disposable destination. Never select a personal browser profile.
2. Omit `browser.cookie_import_enabled`. Check that Settings disables import and the API returns `browser_cookie_import_disabled` (HTTP 403).
3. Set `browser.cookie_import_enabled = true` on the bundled host. Check that Settings reports import as unavailable.
4. Confirm that the API returns `browser_import_unavailable` (HTTP 503) without issuing a consent ID.
5. On a host with a fixture adapter, select a listed source, host filter and persistent destination.
6. Change the destination before confirmation. Verify the original consent cannot authorize the changed request.
7. Repeat after 60 seconds and after one use. Confirm both attempts require new consent.
8. Check rejection of unlisted sources, incognito destinations and nonoperator callers.
9. Compare the summary counts and test account state with the fixture. Record skipped adapter coverage separately.
   Repeat with the built-in **Agents** profile (`compozy_agents`) as the destination. Verify **Agentes** in Brazilian Portuguese.
   Select **Review import**. Verify the destination before you select **Allow and import**.
   Confirm that the agent sees the fixture account and the operator's **Default** profile stays unchanged.
10. Select All Projects. Open Settings > Browser and inspect engine, profiles and Vault policies.
11. Simulate a policy response failure. Confirm the panel stops and waits for Retry.

## Profile and All Projects coverage

- Select All profiles. Verify the active CompozyOS profile appears without a workspace selector.
- Confirm that import identifies the destination profile without a workspace row. Change profiles and verify consent expires.

## Previous evidence

2026-12-19 · Local scope. User settings loaded once. The bundled host returned 403 while disabled and 503 without an adapter. The lab had no consent adapter.
