---
id: RT-compozy-claim-token-redaction
area: RT
title: Keep CompozyOS claim tokens inside the lease boundary
persona: Dora
journey: J-validate-compozy-hard-cut
expected: Internal Loop execution lease generation produces a case-insensitively protected compozy_claim_ raw secret while claim_token_hash remains redacted-safe; no raw token crosses logs, diagnostics, HTTP, UDS, CLI, native tools, SSE, events, transcripts, Web responses, `compozy tasks-archive export` JSONL output, or persisted diagnostic payloads, and hashes plus correlation ids survive redaction.
entry_points: Loop execution inspection (`compozy loop executions`, `GET /api/workspaces/{ws}/loop-runs/{run}/executions`); `compozy tasks-archive export`; daemon logs; SSE; diagnostics; Web `LoopExecutionSheet`
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-compozy-migration-beta-20260727-135201-116083-lab/qa-artifacts/qa/gate-test-integration-rerun.log; /Users/pedronauck/dev/qa-labs/compozy-compozy-migration-beta-20260727-135201-116083-lab/qa-artifacts/qa/gate-test-e2e-runtime.log
last_report: docs/qa/reports/2026-07-27-devtool-oss-launch.md
overlaps: RT-secret-redaction-boundary; TA-exact-claim-single-owner
---

QA impact 2026-07-26: the raw claim-token identity moved to `compozy_claim_` across
generation and every leak fence. Planning flag only; the next QA cycle must plant both
lowercase and uppercase-shaped Compozy tokens and prove zero raw hits across all listed
surfaces without renaming the stable public fields.

For transcript display and replay, include a nested claim field, a public session ID,
and a JSON integer above the JavaScript safe integer limit. Read the event through the
daemon. The claim field must disappear. The ID and integer must retain their original values.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Public Task claim routes and `compozy__task_run_claim_next` were removed. Redaction continues to protect internal `compozy_claim_` Loop execution tokens across `compozy loop executions`, `compozy__loop_executions`, logs, SSE, transcripts, and `compozy tasks-archive export` JSONL records (which redact archived claim tokens). Reset to `untested`.
