---
id: ET-enforce-extension-command-approval
area: ET
title: Enforce approval and availability for extension commands
persona: Ada
journey: J-run-extension-commands
expected: Extension exec and tool invoke return the same approval or unavailable reason, and a valid single-use approval token allows each path to execute exactly once with trusted scope unchanged.
entry_points: compozy extension exec <extension> --cmd approved; compozy tool invoke <tool-id>; compozy tool approve <tool-id>
qa_status: untested
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-ext-improvs-final-20260729-230047-267985-lab/qa-artifacts/qa/extension-charters.json
last_report: docs/qa/reports/2026-07-29-ext-improvs.md
overlaps:
---

Added by ext-improvs Task 06 as a planning flag; no QA session ran. Compare deterministic stderr and
reason codes across both presentation paths, then prove unavailable backend diagnostics take
precedence over approval metadata and no denied request reaches the extension runtime.

Use an operator-only extension command with a matching tool. From the local shell, select a subject session and invoke both paths.
Verify that each call reaches the handler once with the selected subject and a human caller.
Use a managed session to repeat both paths with the same subject and an approval token.
Verify that the host refuses each call before the handler runs.
Remove one managed identity field in the fixture. Verify that the CLI refuses the incomplete identity locally.
Repeat with an unflagged tool and complete credentials. Compare its caller, subject and approval behavior with the previous version.
