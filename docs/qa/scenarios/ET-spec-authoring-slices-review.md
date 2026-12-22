---
id: ET-spec-authoring-slices-review
area: ET
title: Author a spec with slices and optional peer review
persona: Bruno
journey: J-deliver-through-agents
expected: cy-create-spec writes _slices.md, asks the peer review questions once after approval, stops at the first round without blockers, and declining review leaves no review artifacts; after approval and review (or declining it), the next question offers delivery: a starts a spec_conductor session with an explicit runtime and reports its ID, b starts nothing and prints Web and CLI steps, and without session-create permission a falls back to b.
entry_points: skill cy-create-spec; .compozy/tasks/<slug>/_slices.md; .compozy/tasks/<slug>/qa/peer-review-findings-round<N>-<reviewer>.md
qa_status: partial
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-11-02-spec-cycle/QA.md
last_report: docs/qa/reports/2026-11-02-spec-cycle/QA.md
overlaps: TA-spec-conductor-delivery
---

Spec QA-003, covering US-004.

Author one small spec. Confirm `_slices.md` lists slice, layer, dependencies, scope and spec references.
After approval, the agent asks once for review, reviewers with a runtime each, and maximum rounds, with
1 as the default.

Run one clean round and confirm no later round starts. Run a second spec with a blocker and two rounds
allowed: the later round covers changed blockers only, and a blocker that needs an operator decision is
escalated. Interrupt a reviewer and confirm its findings file keeps what it wrote. Decline review once
and confirm no review artifact appears.

QA impact 2026-11-21 (#1612): after the spec and `_slices.md` are approved and any review is settled,
`cy-create-spec` asks the next numbered question in grill-protocol format: start a `spec_conductor`
session now, or not now. Decline review once and confirm the question still appears. Answer `a` and confirm a new `spec_conductor` session exists, received `Deliver .compozy/tasks/<slug>`, and
runs on the reported effective runtime, and its ID is reported. Answer `b` and confirm no session starts and the reply names the Web UI path and
`compozy session new --agent spec_conductor`. Without session-create permission, `a` falls back to `b`.
Planning flag only; the next QA cycle owns execution.

QA impact 2026-12-22 (spec page): after the inline self-check and before the approval request,
`cy-create-spec` makes the spec page with `cy-spec-page`. Confirm the reply names the absolute path
of `_overview.html` with the summary, and that the page exists before the approval question. Change
one spec file after approval questions start and confirm the page is rendered again. With
`spec-cycle` tools withheld, confirm the agent says that the page tool is not available and still
asks for approval. Page content and the tool contract belong to `ET-spec-overview-page`.
Planning flag only; the next QA cycle owns execution.
