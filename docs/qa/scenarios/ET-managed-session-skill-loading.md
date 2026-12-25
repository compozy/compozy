---
id: ET-managed-session-skill-loading
area: ET
title: Load an omitted skill in a managed session
persona: Ada
journey: J-load-skill-in-managed-session
expected: A real managed Codex session whose startup is delayed beyond the hosted-MCP bind TTL and whose provider-aware catalog suppression omits an installed skill still discovers and loads its exact marker-bearing body through compozy__skill_view, without invoking the operator CLI or reading the skill file directly; managed environment markers make every compozy skill command fail before resolution or UDS access, while an operator can still read the same body with compozy skill view.
entry_points: delayed managed session prompt; `compozy__skill_view`; managed-env `compozy skill`; operator `compozy skill view`
qa_status: untested
bug_ids: BUG-20260805-hosted-mcp-cold-start-nonce-expiry
fix_status: fixed
retest_status:
fix_commits: PR #323 remediation commit
evidence: /Users/pedronauck/dev/qa-labs/compozy-skill-sources-final-rebased-20260825-20260825-230120-931206-lab/qa-artifacts/qa/observation-summary.json;/Users/pedronauck/dev/qa-labs/compozy-skill-sources-final-rebased-20260825-20260825-230120-931206-lab/qa-artifacts/qa/skill-sources/tool-skill-view.json
last_report: docs/qa/reports/2026-08-25-skill-sources.md
overlaps: ET-003
---

The current targeted run re-walked all twelve managed CLI verbs and the adjacent operator read/list
canary against the rebuilt binary. The unchanged delayed provider and native-tool legs retain their
full-walk evidence in the prior report.

QA impact 2026-08-13: reset because extension-published agents now fall back to their concrete session definition after authored lookup reports `agent not found`. Re-walk prompt catalog injection and `skill_list/search/view` through hosted MCP.

QA evidence correction 2026-08-13: the prior pass is not valid evidence for PR #372 because its build predates this PR head. It is historical only and does not set this scenario status.

QA verdict 2026-08-13 (fresh native-CLI lab): passed. A real operator-home Codex `reviewer` session exposed the exact ten-name catalog (`compozy` plus the nine `spec-cycle` skills) in prompt, command, hosted `skill_list`, empty `skill_search`, and all ten `skill_view` calls; the provenance-filtered extension subset was exactly the nine `spec-cycle` names. This is a substantive persona-walk verdict only: the QA report remains blocked on C14 until a successful final gate exists.

QA impact 2026-08-25 (skill sources): reset because the skill-sources cycle changed the exact seam this scenario depends on. Provider-aware injection suppression now omits skills from the prompt *by design* when the session's provider already reads their winning root natively, so "the catalog omitted it" is no longer only a truncation symptom — and `compozy__skill_view` gained `origin`, `owner_scope`, and `exposures[]` in its header, with fresh schema digests. This is the cycle's adjacent canary: the journey's whole promise is that an agent still reaches a skill the prompt left out, which is precisely where a suppression bug becomes invisible. Re-walk the delayed managed session, the native-tool load, the managed-environment CLI refusal, and the operator read. Charter: `CH-skill-sources-managed-session-canary`.

QA clarification 2026-08-26 (main rebase): the bounded catalog contract now preserves every
non-suppressed identity and shortens descriptions instead of dropping trailing skills. This scenario
continues to own deliberate provider-aware omission and retains its 2026-08-25 pass; the separate
`ET-session-skill-catalog-budget` scenario owns budget preservation.

User-scope regression (#1311): create a managed User session with no registered project and
invoke `compozy__skill_view` with `{"name":"compozy","file":"references/tools-and-skills.md"}`.
Repeat with explicit `workspace: "@user"`. Both calls must return the complete bundled resource,
`owner_scope: "user"`, and `exposures: []`, without a workspace lookup or `skill_exposure_read`
backend failure. Repeat in a project session as a control. Exposure roots must follow the same
profile and scope as skill discovery; no home-directory workspace registration is needed.

Verification 2026-11-05 (#1311): the native registry regression passed for inferred User scope and
explicit `@user`, using the real bundled resource projection and isolated SQLite. The existing
`TestHarnessContextIntegrationMeasuresDeliveredSkillCatalogs/Should_load_a_managed_skill_resource`
scenario also passed with a real session manager and ACP fixture subprocess under `-race`.
This focused verification does not repeat the historical full provider walk above.

QA impact 2026-12-24 (short manuals): the bundled manuals `native-tools`, `runtime-operations` and
`tools-and-skills` are now short indexes with family files. Walk these steps in a managed session:

1. Give the agent a task that needs one native operation, for example "delegate a review to a subagent".
2. Confirm that it reads the two tool indexes and then only the matching family file, here
   `references/native-tools-subagents.md`. The three reads must total less than 48 KB.
3. Call `compozy__skill_view` with `{"name":"compozy","file":"references/loops.md","outline":true}`.
   Expect `outline[]` with `level`, `heading` and `bytes`, and no `content`.
4. Call it with one `section` from that outline. Expect only that heading with its subsections. The
   length of `content` in bytes must equal `bytes` of the outline entry.
5. Call it with a section that does not exist, then with `outline: true` and `section` together. Both
   calls must return `tool_invalid_input`. The first message tells the agent to use the outline.
6. Call it without the two inputs. Expect the complete document, as before.
7. Start a session with skills disabled. Its startup prompt must contain both indexes one time, with the
   denial rules, and no family file.
