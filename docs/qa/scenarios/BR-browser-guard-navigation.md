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

9. Open a permitted login popup. Confirm one child tab and one request. Send a message to the opener.
10. Close the opener. Confirm its child closes. Repeat at the tab limit and verify no hidden child remains.
11. Follow a link that changes the title asynchronously. Change history in the page and an iframe.
12. Restart without resizing. Check the main URL and title. Verify Back and Forward at each history boundary.
13. Stop a slow load. Start another load. Repeat the old Stop request and confirm the new load continues.
14. Open an unreachable address. Check the error and retry in the same tab. Confirm a successful load removes the error.
15. Find repeated text in both directions. Close Find. Confirm control and the journal did not change.

2026-12-19 · Local scope. Headless Chromium blocked the direct URL, link, form, redirect and popup. A required timeout blocked navigation. An optional timeout allowed it. No desktop hook or live login replay.
