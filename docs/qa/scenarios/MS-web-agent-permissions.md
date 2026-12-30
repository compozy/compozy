---
id: MS-web-agent-permissions
area: MS
title: Agent Permissions page and Settings share one five-level vocabulary
persona: Dora
journey: J-31
expected: An agent's home lists Permissions under Setup with the current level as its summary. The Permissions page shows the five levels in one column with descriptions — Ask before every action, Ask before changes, Accept edits, Auto-review, Full access. An existing always-on agent without a level keeps Accept edits and offers Auto-review. A new always-on agent uses Auto-review by default. An on-demand agent adds Follow Settings naming the current Settings level. Both agent types use the daemon action review role. Auto-review stays selectable when the reviewer is unavailable. The card explains when the operator must decide. Full access shows no provider-reviewer note on any provider, Codex included, because approve-all runs the provider unrestricted (#1473). Always-on agents show "Whose requests can it answer?" with Only its own sessions and Any session it can reach. Exceptions start closed; Add an exception adds an action, path and Allow/Never row, a path outside the project blocks Save with the reason, and listed exceptions show the coverage note. Save writes `permissions`, `session_approval` and `permission_rules` in one digest-guarded update and the values survive a reread and `agent show -o json`. An extension-owned agent shows the page read-only. Settings → General → Permissions shows the same five labels in one column, and New agent's Advanced section uses the same labels.
entry_points: Settings → Roles; companion panel → Activity → Without a question; compozy agent instance decisions; web desktop shell → Agents → agent home → Permissions; Settings → General → Permissions; New agent → Advanced
qa_status: partial
bug_ids: BUG-20261103-reviewer-mode-omitted
fix_status: fixed
retest_status: verified
fix_commits: 2f5647d5b, 4056dbcc2
evidence: web/src/systems/agent/components/__tests__/agent-editors.test.tsx (Permissions); web/src/routes/_app/settings/__tests__/-general.test.tsx; Storybook systems/agent/components/AgentEditors Permissions* stories; docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-vocabulary-alignment-qa.md
overlaps: MS-web-agent-create-simple-advanced, ET-web-agent-detail-tab-parity
---

Always-on hardening S5, S6, S14, S15. In an isolated lab, open an always-on agent with no `permissions`,
confirm Accept edits is selected with Default, switch to Ask before changes, choose Any session it
can reach, add an Edit files exception for `docs/**` set to Allow and a Delete files exception set to
Never, and save. Reread the agent (`compozy agent show <name> -o json`) and confirm `permissions`,
`session_approval: workspace` and both `permission_rules`. Remove both exceptions, save, and confirm
`permission_rules` is gone. Try `../secrets` as a path: Save stays blocked with the reason. Open an
on-demand agent and confirm Follow Settings names the level from Settings → General. Open an agent
installed by an extension and confirm every control is disabled. Instructions, Heartbeat and
Permissions show the same notice, and it says to duplicate the agent to make changes.

For an existing always-on agent at Accept edits, select **Not now**. Reopen Permissions.
Confirm that the offer stays hidden for that agent and that the definition did not change.
Open a second agent at Accept edits. Select **Use Auto-review** and confirm that the definition now contains `permissions: auto`.
Repeat these steps for an always-on agent and an on-demand agent in the same workspace.

1. Select **Auto-review** with a provider that has no reviewer. Read the `action_review` role in `GET /api/roles` for that workspace.
2. With the role enabled and no diagnostics, expect “If no model can review, you decide.”
   Expect the same text if the daemon cannot confirm the role status.
3. Disable `roles.action_review.enabled` in the lab configuration. Confirm that **Auto-review** remains selectable.
   Expect “No model can review now. All these actions will wait for you.”
   Expect the same message when the role reports diagnostics.
4. Restore the previous setting. Confirm that the provider's `reviewer_mode` does not control the notice.

## Native Antigravity and isolated calls

1. Use an active lab agent with native `agy acp` and Full access. Leave both role providers empty.
2. Send an operator turn. Check `compozy doctor --only runtime.background` in English and Brazilian Portuguese.
3. Expect one warning for the instance with `roles.background.provider`. Confirm no background ACP start or charge.
4. Set `roles.background.provider` to a controlled provider that enforces `deny-all`. Confirm the warning disappears and pending extraction resumes.
5. Use an active lab agent with Auto-review on a host-mediated provider. Set `roles.action_review.provider` to native `agy`.
6. Check `compozy doctor --only runtime.action_review` for the affected instance and the exact provider setting.
7. Request an action that requires review. Confirm the operator decides and no review process starts.

## Creation, review and saved decisions

Use an isolated workspace named `site` and a controlled provider. Route all external actions to lab fixtures.
Record each review decision, question and actual tool invocation separately.

1. Create an always-on agent in Web, then repeat through the CLI and chat with different names.
   Omit the level. Expect `permissions: auto` on each definition and no extra confirmation.
2. Create another agent from a session at Accept edits. Confirm the child cannot exceed that level.
3. Restart with existing agents at each level and one without a level. Compare their original and current definitions.
   Expect no changes. The unconfigured main instance retains Accept edits.
4. Use the existing agent `assistant` that accepted the offer. Confirm **Auto-review** after a reload.
5. Run `git status` and `git log | head` in the project. Read a public page through the Compozy browser.
   Expect no question at Accept edits or Auto-review. Repeat with a denied path. Expect refusal.
6. Request a project build with a controlled reviewer that allows it. Delay the review for three seconds.
   Expect **Reviewing**, no approval card, one build and one decision under **Without a question**.
7. Compare the time, action, target, reviewer and reason with the following command.

   ```sh
   compozy agent instance decisions assistant --workspace site --since 24h
   ```

8. Select **Always ask for this tool** on a named hosted tool. Repeat the action after a reload.
   Expect one held request and no execution. Deny it. Select **Stop asking always** and repeat.
   Expect a new review. Check a second tool and a different agent for unintended changes.
9. Repeat with **Always ask for git push** in a lab repository. Confirm `git status` still runs without a question.
   Check that unnamed actions have no rule menu. Full access disables the menu and explains why.
10. Change the arguments of a reviewed call. Expect a new review. Check a refusal for a readable reason.
    Test missing, invalid, uncertain and late replies separately. Each must leave the action for the operator.
11. Force three consecutive reviewer denials. The next eligible action must wait for the operator.
    Send a new operator message and confirm reviews resume. Repeat after 20 nonconsecutive denials in one session.
12. Stop the daemon during a review. After restart confirm zero effects. Retry and expect a fresh decision.
13. Use a provider with its own reviewer. A provider escalation must reach the operator.
    A hosted tool in the same session must still use the Compozy reviewer.
14. With no saved grant, request a payment and an access change against lab fixtures.
    Below Full access, expect an operator decision without a review. A deny rule must still refuse at Full access.
15. Test a fixture message with suspicious instructions. Full access must add no question. Verify the decision record.
16. Check a list with more than 50 decisions. Page through it. Confirm no duplicates or exposed secret values.
17. Restore the initial settings and rules. Capture the offer, decision row and repeated action in both themes at narrow and wide widths.

## Historical evidence

The dated observations below describe earlier builds. Use the current always-on reviewer criteria above for a new walk.

QA verification 2026-11-03 (always-on hardening S5/S6/S15, soh/qa 583415ef5, isolated acpmock lab): Partial. An always-on agent with no `permissions` showed Accept edits with Default, and the five levels sat in one column with descriptions. Saving Ask before changes, Any session it can reach, `docs/**` Allow and a Delete files exception set to Never on `qa-courier` read back as `approve-reads`, `session_approval: workspace` and both `permission_rules`. Settings → General shows the same labels (`05-s5-permissions-levels.png`, `06-s6-approval-reach.png`, `15-s15-settings-levels.png`). Fail: Auto unavailable can never show, because `GET /api/providers` omits `reviewer_mode` for every provider without a reviewer and the Web only warns on an empty string (BUG-20261103-reviewer-mode-omitted). Not walked: removing exceptions, the `../secrets` block, Follow Settings on an on-demand agent, and an extension-installed agent.

Re-walk 2026-11-03 on 4056dbcc2 (S5/S15): BUG-20261103-reviewer-mode-omitted is verified fixed. `GET /api/providers` sends `reviewer_mode: ""` for providers without a reviewer, and an always-on Gemini agent's Permissions page marks Auto-review as Not available (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/05-s5-permissions-levels.png`). Settings → General now shows the same level icons as the agent page (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/15-s15-settings-levels.png`). Difference from the draft: a pill replaces the draft's alert naming the provider. Still not walked: the `../secrets` block, Follow Settings and an extension-installed agent.

QA impact 2026-11-03 (#1199 vocabulary, v0.5.1): the levels read Ask before every action, Ask before changes, Accept edits, Auto-review and Full access in the agent Permissions page, Settings → General and New agent's Advanced section; the saved values (`deny-all` … `approve-all`) are unchanged. The agent home lists Permissions under Setup. Not walked; S4 walks it on the integration head.

QA impact 2026-11-04 (#1265 agent permission override): an operator `[agents.overrides.<agent>]`
changes the effective level without changing the authored `permissions`. The agent payload reports it
in `effective_runtime.permissions` with source `config_override`; this page still reads the authored
level. Walk the page against an overridden agent once the Web shows the effective level; see
ET-agent-permission-override.

At 360px, tab through an exception in action, path, decision and remove order. Enter an invalid path
and verify that the inline error and blocked Save reason remain visible. Widen the pane and check
the four controls share a row. In the access panel check the unrestricted warning, read-only source
explanation and tool fields at narrow and wide sizes. Leave permissions unchanged after the walk.

QA impact 2026-12-25: in a project, make a link whose target does not exist in a folder outside the project.
At each level, ask the agent to write to the link. Confirm that the write is refused with the name of the
link and that no file appears outside the project. A link to an existing file in the project still works.
