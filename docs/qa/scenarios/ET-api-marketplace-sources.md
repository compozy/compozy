---
id: ET-api-marketplace-sources
area: ET
title: Manage marketplace sources over HTTP and UDS
persona: Ada
journey: J-agent-marketplace-parity
expected: "Both transports enforce privileged mutations and return matching source state, preview, diagnostics and rejection envelopes."
entry_points: "GET/POST /api/marketplace/sources; PATCH/DELETE /api/marketplace/sources/{name}; POST /api/marketplace/sources/{name}/refresh"
qa_status: untested
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: docs/qa/evidence/2026-09-14-marketplace-review-public/step-025.json
last_report: docs/qa/reports/2026-09-14-marketplace-review-public.md
overlaps:
---

QA 2026-09-13: the current hard-cut contract passed the scoped live/API/browser walks and applicable unchanged owning integration checks. See the dated report for exact evidence and boundaries; historical notes below do not redefine the current catalog.


Compare dry-run/config bytes, Add201, duplicate409, invalid422, preset-delete403 and remove204. Exercise concurrent additions, disabled offline refresh and retained installed names. Re-read sources and extension inventory after each mutation.

Task_08 defines the behavior; task_10 owns the live walk and screenshots. Focused integration receipts are not QA verdicts.

## Single-review remediation re-walk

Verify rejected add, disable and remove mutations leave both the persisted source overlay and the
currently browsable catalog unchanged. Preserve unrelated settings and original TOML comments;
a subsequent successful settings edit must survive the rejected mutation. The canonical config and
daemon suites passed with real SQLite failure triggers. Public HTTP/UDS scenario execution remains
assigned to final CI/QA; no heavy local gate was run for this correction.

QA 2026-09-14: CLI/HTTP source maintenance and rejection preservation passed in the isolated review lab, including exact config/comment retention, independent reads, source removal with installed provenance retained, and daemon restart. The dated public report distinguishes reachable rejection paths from the injected SQLite failure suite in CI.

QA impact 2026-12-24: a Git source names the cause of its failure. Status reset to `untested` until these checks are
walked over HTTP, the CLI and the Add source dialog in `en` and `pt-BR`:

1. Add `git+https://` sources for a missing repository, a private repository and a host that refuses the connection.
   Each returns `source_unreachable` with `repository_not_found`, `authentication_required` or `host_unreachable`, and
   a sentence in the selected language. The response has no text of the server and no credential.
2. Add a repository that needs more than 30 seconds for its transfer, also with `compozy marketplace sources add` and
   the default `client.request_timeout`. The source is added.
3. Use a host that accepts the connection and then sends nothing. The request ends after about 30 seconds, and no
   `git` or `git-remote-https` process stays.
