---
id: MS-profile-credential-fallback
area: MS
title: Override and remove one profile credential safely
persona: Dora
journey: J-layer-profile-resources
expected: A non-default profile stores provider credentials under its own Vault prefix, never reveals a value, refuses environment import, uses the override for new work, and falls back to the user credential only after an acknowledged removal; extension secret binding is covered by ET-ext-secrets-binding.
entry_points: compozy --profile <name> secret set|rm; compozy --profile <name> provider inspect; provider-backed session start; HTTP/UDS Vault and provider status
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-027; ET-ext-secrets-binding; ET-profile-cli-lifecycle
---

Flagged by Profiles task 08. Task 13 owns the isolated real-provider walk and verdict.

Set different user and profile credentials through standard input, inspect redacted source metadata,
and start work in both profiles against a controlled provider endpoint. Require profile-qualified
cache and usage identity. Prove `--from-env` returns `profile_secret_env_forbidden`. With owned work,
prove interactive removal warns about fallback and structured removal requires `--yes`; after removal,
new work uses the user credential while existing secret output and logs remain redacted.

Expected evidence: structured set/remove/status transcripts, Vault metadata without values, endpoint
credential fingerprints, usage attribution, and post-removal fallback output.

Also examine the provider status and the model list, because they use the key of the profile:

1. Give the profile its own key and leave the user without one. The Providers settings, `GET /api/providers?profile=<name>`
   and the model picker of the profile are ready. The default profile still reports a missing credential.
2. Give both a key of a different account. Each profile lists the models of its own account.
3. Replace the key of the profile. The model list changes without a manual refresh and without a daemon restart.
4. Remove the key of the profile. The model list becomes the list of the user account.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.
