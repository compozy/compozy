---
id: MS-web-settings-session-defaults
area: MS
title: Session defaults on General pick the provider, model and reasoning for new sessions
persona: Dora
journey: J-administer-runtime-settings
expected: Settings → General opens with Session defaults (Agent, the runtime selector, Smooth streaming) and a profile scope line. Picking provider + model + reasoning and saving writes `[defaults] provider`, `model` and `reasoning_effort` for the acting profile, asks for no restart, and the next session created without a runtime binds exactly that provider, model and reasoning. `/settings/defaults` lands on General. A config with only `[defaults] provider` resolves the provider's default model as before, and changing `defaults.provider` (Settings, `compozy config set`, install) removes the model and reasoning saved for the previous provider.
entry_points: web Settings → General; /settings/defaults; GET/PATCH /api/settings/persona; compozy config set defaults.provider|defaults.model|defaults.reasoning_effort; compozy session new
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-814/general-dark.png; https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-814/general-light.png; https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-814/03-selector-low.png; https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-814/05-saved.png
last_report: docs/qa/reports/2026-10-19-issue-814-session-defaults.md
overlaps: MS-web-settings-takeover-redesign; MS-settings-roles-panel
---

QA impact 2026-10-19 (#814): the Defaults page was retired into General. This scenario owns the
session-defaults save and resolution path; the retired route is a redirect only.

2026-10-19 merge-train review follow-up: after selecting a model and reasoning, choose **Use
provider default**. Saving must retain the provider and omit its model/reasoning refinements;
**Use automatic** must also omit the provider. Deleting `defaults.provider` through config editing
removes both refinements. A saved effort unsupported by the resolved model falls back to that
model's curated default instead of breaking session creation. Owning General and config suites
cover these regressions. The exact Web/Desktop navigation E2E expectations now follow #814's
explicit removal of Defaults; CI re-runs both real journeys on the current head.

QA impact 2026-12-24: the agent, provider, model and reasoning defaults apply to new sessions without a
daemon restart. The prior pass proved the restart path and is reset.

1. Keep one session open. Save a different provider, model and reasoning in Settings → General.
2. Verify that no restart banner opens and that `compozy status --json` has
   `config.restart_required: false`.
3. Run `compozy config set defaults.model <id> -o json`. Verify `lifecycle: "session-rebind"`,
   `applied: true` and `next_action: "new-session"`.
4. Create a session without a runtime, with the same daemon PID. Verify that it uses the saved
   provider, model and reasoning. Verify that the open session keeps its runtime.
5. Change **Time zone**. Verify that the restart banner opens for that key.
