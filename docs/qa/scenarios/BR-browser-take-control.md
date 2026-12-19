---
id: BR-browser-take-control
area: BR
title: Interrupt an agent action and return control
persona: Marina
journey: J-integrated-browser
expected: The operator can interrupt agent input and the agent can resume only after release.
entry_points: Browser window; agent session
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S3 · US-011 · E2E-007

1. Watch an agent move the cursor and start a drag on the fixture.
2. Click inside the tab during the drag. Check the driver banner and the agent's `browser_control_lost` result.
3. Confirm the old drag stops. Read the page from a second session and verify it cannot send input.
4. Release control. Confirm the owner becomes unclaimed.
5. Have the agent obtain fresh references and perform one new action. Verify only that action reaches the page.

2026-12-19 · Local scope. The operator took and released control. TestFenceTakeover covered stale input. No concurrent agent drag.
