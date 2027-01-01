---
id: BR-browser-wake-on-error
area: BR
title: Wake the owning session when a monitored page fails
persona: Ada
journey: J-integrated-browser
expected: One matching watch wakes its owner and the session can distinguish an unavailable tab from a page failure.
entry_points: compozy__monitor_create; browser tab
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: reports/2026-12-24-browser-quality.md
last_report: reports/2026-12-24-browser-quality.md
overlaps:
---

Integrated Browser · S10 · US-016 · IT-016 · UT-035

1. Create a browser monitor for `http_error` with `status_min` 500. Repeat the same request and compare monitor IDs.
2. Add a watch with threshold 503. Confirm it has another ID.
3. Leave the tab unattended beyond its idle timeout. Trigger a fixture response with status 500.
4. Check that only the first watch fires. Confirm the wake contains no Vault value.
5. Close the tab. Verify `browser_closed` reaches the remaining watch.
6. Repeat with `console_error`, `url_match` and `text_match`. Check each corresponding event.
7. Set a new `console_error` watch. Emit 100 warnings and one log message. Confirm that the watch stays pending.
8. Select the warning filter with a limit of 100. Check that the page contains exactly 100 warnings.
9. Emit another warning. Resume from `next_after_seq`. Check that only the new warning appears.
10. Emit one console error. Confirm that the watch wakes its owner once.
11. Set a new `console_error` watch. Throw one uncaught timer exception. Confirm one wake and one redacted stack.
12. Reject a promise. Confirm `source: "rejection"`. Load a missing image. Confirm only one network entry for that request.
13. Restart the daemon with a watch pending. Confirm the resumed owner receives `daemon_restarted` once. Reopen the dormant tab.

2026-12-19 · Local scope. TestBrowserMonitors ran. The fixture generated a console error. No managed session received a live wake.
