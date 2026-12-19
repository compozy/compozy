---
id: BR-browser-restrict-vault-fill
area: BR
title: Limit a Vault fill to its authorized recipient
persona: Vera
journey: J-integrated-browser
expected: Only the approved frame receives the test value and the agent cannot recover it from evidence.
entry_points: Vault; Settings → Browser; compozy__browser_act
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: evidence/2026-12-19-integrated-browser/vault-masked.png;evidence/2026-12-19-integrated-browser/deniedfill.err;evidence/2026-12-19-integrated-browser/repeatfill.err
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S9 · US-015 · IT-015 · E2E-009

1. Create a synthetic `vault:browser/` secret. Request a fill before assigning an origin.
2. Expect `browser_secret_origin_mismatch`. Bind the fixture origin in this profile and workspace.
3. Repeat on a frame that redirects focus to another origin. Confirm the field stays empty.
4. Fill the authorized field with `secret_ref`. Check snapshots, logs, screenshots and journal entries for unintended disclosure.
5. Request agent evaluation on the tab and its popup. Expect `browser_tab_tainted_evaluate_denied`.
6. Delete and recreate the test secret. Verify the old policy no longer authorizes a fill.

2026-12-19 · Local scope. A synthetic secret required its exact origin. Recreating it invalidated the grant. Tests covered frame focus and popup taint.
