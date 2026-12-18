---
id: BR-browser-bind-import-consent
area: BR
title: Limit import consent to one fixture source and destination
persona: Dora
journey: J-integrated-browser
expected: Consent applies once to the selected fixture and cannot authorize another workspace or an incognito tab.
entry_points: Settings → Browser → Import cookies
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S12 · US-023 · UT-049 · E2E-014

1. Use synthetic source metadata and a disposable destination. Never select a personal browser profile.
2. Disable `cookie_import_enabled`. Confirm the wizard disappears and requests return `browser_cookie_import_disabled`.
3. Enable the setting. Select a listed fixture source, host filter and persistent destination.
4. Change the destination before confirmation. Verify the original consent cannot authorize the changed request.
5. Repeat after 60 seconds and after one use. Confirm both attempts require new consent.
6. Check rejection of unlisted sources, incognito destinations and nonoperator callers.
7. Where a fixture adapter exists, compare the summary counts and test account state with the fixture.
8. Record missing adapter coverage separately. Consent alone does not demonstrate a successful import.
