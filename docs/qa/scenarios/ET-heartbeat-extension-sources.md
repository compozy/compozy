---
id: ET-heartbeat-extension-sources
area: ET
title: Extension check-in sources respect workspace and profile scope
persona: Dora
entry_points: extension scaffold; heartbeat source catalog; manual instance check
expected: Scoped extension kinds appear in the catalog and poll before triage; invalid parameters and provider failures remain visible source statuses.
qa_status: untested
overlaps: MS-always-on-check-in-sources
retest_status: pending
---

1. Scaffold `heartbeat-source-go`, register an `issues` kind with a required string
   `repo` parameter, build it, and enable it in a disposable workspace.
2. Read `agent heartbeat sources <agent> -o json`, HTTP/UDS source discovery and
   `compozy__agent_heartbeat_sources` with `{agent, workspace}`. Verify the same
   namespaced kind, schema, script approvals, and limits.
3. Configure `context.sources` with that kind and valid `with` parameters. Run a dry
   check and verify keyed items reach the digest with source provenance.
4. Use invalid parameters. Verify `source_params_invalid` without calling the provider.
5. Read from another workspace and User scope. A workspace-only installation must
   be unavailable. Enable a profile-global instance and verify User scope uses it.
6. Return a typed `rate_limited` error, then crash the fixture process. Verify
   `source_rate_limited` and `source_extension_failed`; restore it and recheck.

Focused automation covers the manager subprocess, scope selection, schema rejection,
SDK stdio, daemon digest, and HTTP/UDS catalog paths. The full public-interface walk
and `TestDaemonE2EHeartbeatSourceCatalog` run in CI/integration QA.

## Case history from a source signal

Source case fields and attribution (S6):

1. Verify the script receives `features: ["case_key", "status"]`. Leave the new fields absent and confirm the same digest and proposals as before.
2. Return two signal keys with one `case_key`. Confirm one case with two signals. Resolve one, then both: only the second resolution resolves the case.
3. Return only resolved items with a new cursor. Confirm no model call, the next poll receives that cursor, and an unknown resolved key opens no case, even with a known `case_key`.
4. Repeat the same resolution and a conflicting case key. Confirm no additional history rows or case revisions for unchanged observations. Invalid optional fields warn without failing the poll.
5. Return an open signal after resolution. Confirm a new period and “Came back”; returning after delivery alone shows “Seen again”.
6. Delegate a batch with explicit `signal_keys`, including one unknown key. Confirm recorded attribution and a warning. Retry the idempotency key with different signal keys: no additional attempt or attribution is created.

Execution of this S6 extension remains pending on the integrated feature.

1. Poll a synthetic keyed alert and run `compozy case list --search <key> -o json`,
   then `compozy case show <id> -o json`. Compare the HTTP and UDS detail.
2. Poll the unchanged alert repeatedly without proposals. Only `last_seen_at` changes;
   the case revision, list order and check-attempt count stay stable. Remove the item
   from a complete poll, return it, and verify one new occurrence and check attempt.
3. Propose the existing alert, pick it into the main session, and delegate from that
   picked turn. A second case and an unrelated turn in that session must not join it.
4. Refresh an unchanged linked PR, including a refresh without a fetched timestamp.
   Its history stays stable. Change its title or state and verify one new outcome;
   `artifact.ref` is `#<number>`, while the URL identifies the repository and PR.
5. Revoke access to the source workspace while retaining access to a participating
   session. Detail hides origin content and batch data; key, title, URL and source
   searches reveal no match. A wholly denied case responds exactly like a missing case.
6. Upgrade a disposable pre-ledger home and interrupt backfill. After restart, valid
   reports on both sides of an invalid report recover once. Verify retention at its
   exact boundary, with retention disabled, and for old live work. Later main-session
   activity must not extend already-ended case attempts.

Automation owners: `TestCaseLedgerSightings`, `TestCaseLedgerDelegation`,
`TestCaseLedgerBoundaries`, `TestCaseLedgerRetention`, `TestCaseLedgerBackfillInvalidRows`,
`TestGlobalDBCaseLedgerMigration`, and `TestUDSTransportCaseAccessMatchesHTTP`.
Execution remains pending in CI and the conductor's integrated QA journey.

## Bundled GitHub provider

1. Enable `forge-github` and declare `forge-github/issues` with `with.repo` in the
   disposable agent's `HEARTBEAT.md`. Verify the catalog title is "New GitHub issues"
   and its parameter schema lists `repo`, `labels`, `exclude_labels`, `assignee`,
   `exclude_assignee`, `backfill`, and `body_concurrency`.
2. Poll without state: existing open issues produce no items. Open a new issue and
   check again: verify `owner/repo#number`, author, labels, bounded body excerpt,
   URL, and linked open PRs. Closing references have `closes: true`; other PR
   references have `closes: false`; closed PRs are absent.
3. Exceed the batch size. Verify oldest issues arrive first, `more` is true, and
   later checks deliver the remainder. With several pages, verify each poll makes only one issue-page request and resumes without skipping an older issue, including when a page needs several batches. Exclude a label and verify excluded issues
   do not reappear. In a new source, use `backfill: "24h"` and verify its time window.
4. Baseline two new sources. Use `assignee: none` for one and `assignee: ALICE`
   with `exclude_assignee: triage-bot` for the other. Open an unassigned issue, an
   issue assigned to `alice`, and an issue co-assigned to `alice` and `Triage-Bot`.
   Verify the first source delivers only the unassigned issue and the second
   delivers only the issue assigned to `alice` alone. Repeat with fresh sources
   using backfill to check the same issues.
5. Remove credentials, use an expired token, and simulate a secondary rate limit.
   Verify `source_credential_absent`, `source_credential_expired`, and
   `source_rate_limited` respectively. Restore credentials and recheck without
   losing issues. Without `with.repo`, verify GitHub origin inference and the
   actionable `source_params_invalid` error for a non-GitHub origin.

Provider automation: `TestProviderIssues`, `TestProviderIssuesAssigneeFilters`,
`TestProviderIssuesErrors`, and `TestProviderIssuesPagination` in
`extensions/forge/github/provider_test.go` cover UT-050–UT-057 and assignee
filtering through the real HTTP client against an `httptest` GitHub server.
`TestRunProviderForgeProtocolConformanceIT035` also checks source dispatch through
SDK stdio. The live agent check-in journey (declare, Try it now, gate, approval, Web) is
`MS-always-on-check-in-sources`; this scenario keeps the authoring, scope and provider matrix.

Focused SDK regression receipt 2026-11-04: the extension SDK build and typecheck pass with
`exactOptionalPropertyTypes`; describe and initialize omit absent `heartbeat_source_kinds` and
retain supplied kinds. The existing `extension.test.ts` (24 tests) and
`authored-context-contracts.test.ts` (4 tests) passed through Turbo `--only`, including the exact
public `source_poll_in_flight` wake reason. File lint and formatting passed. This repairs the
fixture dependency build from #1247; the real subprocess/profile journey above still belongs to CI.
Impact remains the check-in sources audit in `docs/_memory/change-impact.md`; no wire, native tool,
hook, configuration, isolation or official skill contract changed in this repair.

## Case tracking

2026-12-23 impact flag: reset to untested. Poll the kind from the SDK with `case_key` and `status` only when
`request.features` lists them. Confirm that an invalid `case_key` or `status` shows a warning in the instance source
status while the heartbeat still succeeds.

Inspect the wake prompt. It names the session context and the Loop execution tool. It assigns no work or execution credentials.

Poll GitHub with an old issue watermark and a page of older issues. Confirm an empty backlog does not trigger a check-in.
Create a matching issue during the scan. Confirm that the next poll delivers it once with its body excerpt.
Return 20 matching issues with one second of latency per request. Confirm that all 20 arrive before the poll deadline.
Verify that the next poll starts after the last delivered issue.

Set the daemon clock 30 seconds ahead of the GitHub fixture. Transfer an older issue with a high number.
Return a lower new number on the second page. Verify that both issues arrive once.
Create an issue ten seconds after the first page. Verify that the next scan delivers it.
Omit the first GitHub response date. Verify that later pages do not advance the saved time filter.

Set `with.body_concurrency` to 2. Confirm that no more than two body requests run at once.
Fail a body request. Verify that the error identifies the issue numbers and the saved state stays unchanged.
Repeat with an expired credential and a rate limit. Verify the corresponding source error codes.
