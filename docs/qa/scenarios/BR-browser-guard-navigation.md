---
id: BR-browser-guard-navigation
area: BR
title: Prevent a denied destination from receiving a request
persona: Vera
journey: J-integrated-browser
expected: A required navigation guard blocks the destination before transmission and observers receive sanitized events.
entry_points: Browser window; browser.pre_navigate hook
qa_status: pass
bug_ids: BUG-20261219-browser-popup;BUG-20261219-browser-hooks
fix_status: fixed
retest_status: pass
fix_commits: 33ce93bfa
evidence: evidence/2026-12-19-integrated-browser/browser-observers-before.json;evidence/2026-12-19-integrated-browser/browser-observers-after.json;evidence/2026-12-19-integrated-browser/guard-timeouts.json
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S10 · US-017 · IT-017

1. Configure a required guard that denies a fixture destination. Record its invocations and the fixture request count.
2. Try a link, form, redirect and popup on both runtimes. Repeat with desktop DevTools open.
3. Confirm one guard invocation per request and zero requests at the denied destination.
4. Force a required timeout. Expect `browser_navigation_blocked`. Repeat with an optional timeout and confirm navigation continues.
5. Trigger navigation, a console error, control takeover and a login request on the permitted fixture.
6. Inspect the four observation events for correct ownership and absence of Vault values.
7. After each denial, navigate the original tab to a permitted page. Check for HTTP 200.
8. Confirm each observer receives the correct workspace, tab and timestamp. Exclude query values and console text.

2026-12-19 · Local scope. Headless Chromium blocked the direct URL, link, form, redirect and popup. A required timeout blocked navigation. An optional timeout allowed it. No desktop hook or live login replay.
