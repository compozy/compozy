---
id: ET-api-marketplace-namespace
area: ET
title: Operate the unified marketplace API namespace
persona: Ada
journey: J-agent-marketplace-parity
expected: GET /api/marketplace and /api/marketplace/entries/{entry_id} have matching HTTP and UDS contracts, origin-only installed joins, source state and revision-fenced pagination. Retired kind/grouped-search routes return 404 and any kind query on canonical browse/detail/refresh returns 400. Refresh reports sources, outcomes and stale state. Batch update reports each committed or failed extension without losing progress.
entry_points: GET /api/marketplace; GET /api/marketplace/entries/{entry_id}; POST /api/marketplace/refresh; POST /api/extensions/update
qa_status: pass
bug_ids: BUG-20260715-native-marketplace-extension-parity; BUG-20260715-marketplace-stale-report; BUG-20260729-marketplace-file-cursor-fence
fix_status: fixed
retest_status: pending
fix_commits: 8eeb8a38;351f3535
evidence: docs/qa/evidence/2026-09-13-marketplace-catalog/retired-routes.json
last_report: docs/qa/reports/2026-09-13-marketplace-catalog.md
overlaps: ET-007; ET-008; ET-016
---

QA 2026-09-13: the current hard-cut contract passed the scoped live/API/browser walks and applicable unchanged owning integration checks. See the dated report for exact evidence and boundaries; historical notes below do not redefine the current catalog.


Marketplace catalog tasks01/05 (2026-09-13): Compare HTTP and UDS responses in the same profile and workspace, plus canonical CLI search/info/refresh and native discovery. Exercise stale cursors, unchanged refresh revisions, same-name different-origin records, exact installed_name selection and cached source failure. Refresh has no kind argument and returns sources[]. Verify old /search, /mcp, /extension, /skill and their detail paths return ordinary404 with no dispatch. Reject kind even when empty on canonical endpoints. Preserve non-loopback HTTP refresh denial and the UDS mutation contract. Attempt two updates with the second artifact returning404 and inspect both persisted versions.

Execution is deferred to tasks 09/10 by the loop delivery contract. Earlier evidence and notes below describe the previous surface and do not verify this contract.


## Historical evidence

Skipped in the 2026-07-30 MCP 2026/catalog-v2 closeout: no equivalent HTTP and UDS API read was retained.

Historical QA note: authored parameter, enum, and status contract verification remains pending.

Added by marketplace Task 02. QA should include empty-query idle slices, per-kind error isolation, global and workspace installed-state projection, non-loopback HTTP refresh denial, unguarded UDS refresh, and 404 checks for the hard-deleted legacy routes.

QA impact 2026-07-16: the authored OpenAPI now owns each Marketplace operation's exact parameter
list, scope/kind enums, and success/error statuses; compare generated clients and docs with runtime.

QA impact 2026-08-02: call `compozy__marketplace_search` from two workspaces with homonymous MCP and
extension installs and prove each result projects only the caller's installed state.

QA impact 2026-07-16: inspect the default Repository Orientation extension detail over HTTP and UDS;
both must expose the same `artifact_url`, digest, install slug, and repository metadata.

QA impact 2026-07-18: single-kind browse now returns opaque `next_cursor` continuation and exact
filtered totals where the source can determine them. Prove stable, non-overlapping pages and reject
a cursor replayed with a different kind, query, scope, or workspace.

QA impact 2026-07-18: grouped search no longer advertises an unusable continuation cursor. A
single-kind cursor now carries a projection fence; mutate the curated catalog or remote-skill prefix
between pages and prove the daemon rejects the stale cursor with restart
guidance instead of returning duplicate or skipped entries.

QA impact 2026-07-27: under `make dev`, browse the checkout catalog through HTTP, UDS, CLI, and
`compozy__marketplace_search`; prove each surface returns the same Repository Orientation entry,
reports source unavailability as 503, ignores any fresh remote projection while the local source is
active, and leaves the production `main` default unchanged. Validate the published artifact digest
and current manifest field before install. Status remains untested; no QA session ran.

QA result 2026-07-29: an unchanged file-catalog refetch invalidated the first page's continuation
cursor because freshness was treated as catalog revision. The canonical regression, staged root
fix, and rebuilt cross-plane replay are green; the scenario remains failed until the fix has a
governed commit.

## Compatibility regression (#917)

Use the `0.7.9` daemon that supports bundled Forge inputs. Publish Linear with a minimum of `0.7.10`
and matching digest-bound `v3/compatibility.json`. Verify HTTP and UDS browse and detail return
`installable: false` with a reason naming the required version, and CLI `marketplace info` succeeds
with the same blocked entry. Web must retain the detail view, show Blocked with that reason, and expose no Install action.
Replace the artifact with the regenerated checked-in Linear package, refresh, and verify the new
digest becomes installable and installs successfully. Do not reuse OAuth credentials from another
installation. Check older feeds without the additional document still load; incompatible detail
inspection must return the blocked entry instead of an HTTP error.

Owning automated scenario: `TestDaemonE2EExtensionDistributionAcrossIsolatedHomes/Should_report_incompatible_pinned_manifests_and_install_regenerated_Linear`.

2026-10-24 targeted evidence: the owning scenario passed with `-race` using a real `0.4.0`
daemon, isolated home, HTTP, UDS, CLI, and the checked-in Linear archive. Existing v3 publication
and curated update/integrity scenarios also passed. Browser rendering is blocked by the automatic approval rejection of initial setup model selection; see `docs/qa/reports/2026-10-24-issue-917-marketplace.md`.

2026-10-24 authorized browser re-walk: passed on the isolated 0.4.0 daemon. The real list and
detail render Blocked with no Install action; the badge title exposes the required/current versions.
Inspected 1440 × 900 list/detail and 320 × 800 detail captures. This supersedes the initial setup
blocker above; see the same dated report for retained evidence and upload limitations.
