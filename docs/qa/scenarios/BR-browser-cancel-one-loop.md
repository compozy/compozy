---
id: BR-browser-cancel-one-loop
area: BR
title: Stop a Loop without interrupting other browser work
persona: Ada
journey: J-integrated-browser
expected: Each terminal run closes only its own tabs. Each closed tab has one journal entry. The operator keeps a responsive page.
entry_points: Loop run-agent node; compozy browser list
qa_status: untested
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
2. Confirm both runs open headless tabs without windows. Record each tab ID, page title and URL.
3. Open a human tab in that browser profile. Leave the other run active.
4. Restart the test daemon. Confirm both background tabs appear as `dormant` with their original IDs before Chromium starts.
5. Cancel one run. Confirm that only its tabs disappear from the list.
6. Read a canceled tab in its original scope. Expect HTTP 404 and one system close with reason `loop_cancelled`.
7. Repeat from another workspace. Confirm that the response omits the reason.
8. Interact with the surviving pages. Confirm neither lost its browser process.
9. Read the metadata of an unpinned, persistent tab without a viewer. After `idle_tab_timeout`, list the tabs.
   Verify that the same ID has state `dormant`. Check that the journal has no `close` entry for this tab.
10. Restart with a background tab outside a Loop. Close it from the list. Confirm that Chromium does not start.
11. Restart with a persistent operator tab that has no window. After `idle_tab_timeout`, list the tabs.
    Verify that the same ID remains `dormant`. Check that the journal has no `close` entry for this tab.
12. Restart with a saved tab from a stopped Loop. Expect one system `close` entry with reason `loop_cancelled`.
13. In a fixture that rejects journal writes, close a dormant tab. Expect `closed: true` and `outcome: applied_unrecorded`.
14. Confirm `journal_warning.retryable` is false. Restart and verify the tab stays closed. Do not repeat the close request.
15. Let the surviving Loop finish. Expect HTTP 404 with reason `loop_ended` for each of its tabs.
16. Confirm each tab has one system `close` entry with `detail.action=loop_ended`. Confirm the human tab still responds.
17. Check the closed tabs in the journal. Compare the saved titles and URLs. Expect no credentials, query strings or fragments.
18. Restart again. Confirm that no closed tab returns and no duplicate close entry appears.

2026-12-19 · Local scope. No concurrent provider runs. The local operator opened independent tabs. This does not establish cancellation behavior between Loops.
