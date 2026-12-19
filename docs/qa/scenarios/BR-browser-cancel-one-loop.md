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
4. Restart the test daemon and cancel one run. Compare the live list with the recorded IDs.
5. Read a canceled tab in its original scope. Expect HTTP 404 with reason `loop_cancelled`.
6. Repeat from another workspace. Confirm that the response omits the reason.
7. Interact with the surviving pages. Confirm neither lost its browser process.
8. Read an unpinned tab without a viewer until its idle timeout. Expect HTTP 404 with reason `idle`.

2026-12-19 · Local scope. No concurrent provider runs. The local operator opened independent tabs. This does not establish cancellation behavior between Loops.
