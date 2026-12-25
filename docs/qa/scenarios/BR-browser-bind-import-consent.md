---
id: BR-browser-bind-import-consent
area: BR
title: Name the replacement of the retired cookie import
persona: Dora
journey: J-integrated-browser
expected: The retired commands and routes import nothing, issue no consent and name the replacement until v0.10.0. Settings has no wizard for them.
entry_points: compozy browser profiles import; compozy browser profiles import-sources; Settings → Browser
qa_status: pending
bug_ids: BUG-20261219-browser-user-settings
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0
evidence: evidence/2026-12-19-integrated-browser/settings-user.txt;evidence/2026-12-19-integrated-browser/settings-lt.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps: BR-browser-import-chrome-logins
---

Integrated Browser · S12 · US-023 · Browser login import · IT-006 · IT-008

The login import replaces the cookie import with consent. **BR-browser-import-chrome-logins** covers the new behavior.
Delete steps 1 to 6 when v0.10.0 removes the retired commands and routes.

1. Use synthetic source metadata and a disposable destination. Never select a personal browser profile.
2. Omit `browser.cookie_import_enabled`. Run `compozy browser profiles import-sources` and `compozy browser profiles import`.
   Verify that each command warns about its removal in v0.10.0 and names the replacement.
3. Send a valid request to each retired route, with an `import_consent_id` included. Expect `browser_import_unavailable` (HTTP 503).
   Verify the `Deprecation: true` header and a `Warning` header with the replacement route and v0.10.0.
4. Verify that no answer contains a consent ID and that no browser profile receives a cookie.
5. Set `browser.cookie_import_enabled = false`. Repeat step 3 and expect `browser_cookie_import_disabled` (HTTP 403).
6. Repeat step 3 as an agent. Expect `browser_operator_only`.
7. Upgrade a home that has an explicit `cookie_import_enabled = false`. Verify that the value stays `false`.
   Repeat without the key. Verify that the import is on.
8. Open Settings > Browser. Verify that **Browser logins** replaces the import wizard.
9. Select All Projects. Open Settings > Browser and inspect engine, profiles and Vault policies.
10. Simulate a policy response failure. Confirm the panel stops and waits for Retry.

## Profile and All Projects coverage

- Select All profiles. Verify the active CompozyOS profile appears without a workspace selector.
- Change CompozyOS profiles. Verify that **Browser logins** shows the import of the active profile only.

## Previous evidence

2026-12-19 · Local scope. User settings loaded once. The bundled host returned 403 while disabled and 503 without an adapter. The lab had no consent adapter.
This evidence covers the retired wizard. It does not cover the steps above.
