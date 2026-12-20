---
id: BR-browser-cancel-one-loop
area: BR
title: Stop a Loop without interrupting other browser work
persona: Ada
journey: J-integrated-browser
expected: Only the canceled run loses its tabs while another run and the operator retain responsive pages.
entry_points: Loop run-agent node; compozy browser list
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S11 · US-019 · IT-018 · UT-050

1. Start two Loop runs in the same unused browser profile with `reveal: false`.
2. Confirm both open headless tabs without a window. Record each run's tab IDs.
3. Open a human tab in that browser profile. Leave the other run active.
4. Restart the test daemon. Confirm both background tabs appear as `dormant` with their original IDs before Chromium starts.
5. Cancel one run. Confirm that only its tabs disappear from the list.
6. Read a canceled tab in its original scope. Expect HTTP 404 with reason `loop_cancelled`.
7. Repeat from another workspace. Confirm that the response omits the reason.
8. Interact with the surviving pages. Confirm neither lost its browser process.
9. Read an unpinned tab without a viewer until its idle timeout. Expect HTTP 404 with reason `idle`.
10. Restart with a background tab outside a Loop. Close it from the list. Confirm that Chromium does not start.
11. Repeat with a windowless operator tab. Let the idle timeout expire. Check for one system `close` entry with reason `idle`.
12. Restart with a saved tab from a stopped Loop. Expect one system `close` entry with reason `loop_cancelled`.
13. In a fixture that rejects journal writes, close a dormant tab. Expect `closed: true` and `outcome: applied_unrecorded`.
14. Confirm `journal_warning.retryable` is false. Restart and verify the tab stays closed. Do not repeat the close request.

2026-12-19 · Local scope. No concurrent provider runs. The local operator opened independent tabs. This does not establish cancellation behavior between Loops.
