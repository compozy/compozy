---
id: BR-browser-restrict-vault-fill
area: BR
title: Limit a Vault fill to its authorized recipient
persona: Vera
journey: J-integrated-browser
expected: Only the approved frame receives the test value and the agent cannot recover it from evidence.
entry_points: Vault; Settings → Browser; compozy__browser_act
qa_status: pending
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
2. Expect `browser_secret_origin_mismatch`. Bind the fixture origin in this CompozyOS profile.
3. Repeat on a frame that redirects focus to another origin. Confirm the field stays empty.
4. Fill the authorized field with `secret_ref`. Check snapshots, logs, screenshots and journal entries for unintended disclosure.
5. Request agent evaluation on the tab and its popup. Expect `browser_tab_tainted_evaluate_denied`.
6. Delete and recreate the test secret. Verify the old policy no longer authorizes a fill.
7. On a 2× display, repeat in a 2500 × 600 CSS pixel viewport. Check the full mask through the last column.
8. Delay a frame acknowledgment before the fill. Resume and reconnect both viewers. Confirm that no queued image exposes the value.
9. Verify that the read-only viewer receives no tainted frame. Check the operator screenshot and annotation crop for the same protection.
   Verify that the viewer shows a lock and the reason in place of the page.

## Profile and All Projects coverage

- Upgrade policies with overlapping origins in two projects and User. Confirm each authorized origin appears once.
- Use the same fixture in both projects and User. Deny a different origin and a different CompozyOS profile.
- Delete one project and repeat the authorized fill in the other project.

## Previous evidence

2026-12-19 · Local scope. A synthetic secret required its exact origin. Recreating it invalidated the grant. Tests covered frame focus and popup taint.
