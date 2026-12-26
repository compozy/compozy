---
id: ET-extension-setup-inputs
area: ET
title: Complete an installed extension's inputs from the CLI and an agent without overwriting set values
persona: Bruno
journey: J-extension-kit-lifecycle
expected: compozy extension setup prompts only for missing, invalid and daemon-environment inputs (or every input with --all), writes them to the selected instance, restarts it when enabled, and points to mcp auth login for OAuth servers; an agent through compozy__extensions_setup fills only missing, invalid or daemon_env inputs and is refused with extension_input_overwrite_denied for a set one.
entry_points: /docs/extensions/install#complete-inputs-after-install and CLI extension setup reference; compozy extension setup <name> [--scope] [--workspace] [--profile] [--all] [--input|--input-file] [-o json|toon]; GET|PUT /api/extensions/:name/inputs over HTTP and UDS; compozy__extensions_setup
qa_status: fail
bug_ids: [BUG-20261122-unset-input-binding-resurrected, BUG-20261122-install-enable-500, BUG-20261122-workspace-enable-reads-global-inputs]
fix_status: fixed
retest_status: pass
fix_commits: [331c6f564, 016f0f6f5d]
evidence: docs/qa/evidence/2026-11-22-gh-1845-pr-a; docs/qa/evidence/2026-11-22-gh-1845-pr-a-rewalk
last_report: docs/qa/reports/2026-11-22-gh-1845-pr-a-extension-inputs.md
overlaps: ET-ext-secrets-binding; ET-web-marketplace-installed-management
---

Covers US-005, US-006 and US-007 (#1845).

Lab: `eng-qa-bootstrap` isolated lab (unique `COMPOZY_HOME`, ports and socket) built from the
integrated `feat/extension-inputs-setup-deps` head, with one real provider session for the agent step.
Capture every command with timestamp, output and exit code.

Fixture: a local extension `acme-tool` with
- `api_token` (`secret`, required, bound to `ACME_TOKEN` in `requires_env`);
- `project` (`identifier`, required, default `default-project`);
- `region` (`string`, optional) referenced by a stdio MCP server `acme` and by the subprocess;
- a second packaged HTTP MCP server with `auth.method = "oauth"` whose URL template uses `project`.

Steps:

1. Install with `--input api_token=... --enable`, with `region` unset but `REGION` exported in the
   daemon environment. `compozy extension setup acme-tool -o json` exits 0, shows `region` as
   `daemon_env`, `missing: []`, and `mcp_auth_servers` with the OAuth server; no value or Vault ref
   appears.
2. In a real terminal, `compozy extension setup acme-tool`: it prompts only for `region`; Enter prints
   `Acme region: still using the daemon environment; the extension process does not receive it.`;
   nothing is written and the output ends with `Sign in: compozy mcp auth login <server>`.
3. Change the `project` input type in a package update so the stored value no longer fits. Setup
   prompts for `project` (state `invalid`); entering a valid value prints `Updated 1 input of
   acme-tool. Restarted acme-tool.`
4. `compozy extension setup acme-tool --all`: every input is prompted; `api_token` shows
   `(secret, set — Enter keeps it)`; Enter on all keeps everything and changes nothing. Rerun the
   default mode: no prompt, `All required inputs of acme-tool are set.`, no restart.
5. `compozy extension setup acme-tool --input project=platform-2` with stdin redirected: writes
   without prompting and exits 0. Remove the `api_token` binding with `secrets unset` and rerun
   setup with stdin redirected: it lists the inputs, names `api_token`, and exits 2. Unset the
   `REGION` binding of the dual-consumer `region` input: setup reads it as `daemon_env` or
   `missing`, never `set`, and a later write of another input reports `Updated 1 input` and leaves
   `REGION` unbound. With `REGION` also absent from the daemon environment, `region` reads `missing`
   and blocks start: that write does not restart the instance, and enable refuses with
   `extension_inputs_required` naming `region`. Remove and reinstall in the same cell without a region value: `region` starts
   from its default (or missing), not the old value.
6. Repeat step 5's write on a `--workspace` instance and with `--profile <other>`; the global
   instance and the other profile are unchanged. `compozy extension setup acme-tool --workspace <W>`
   against the global installation fails before any prompt and names `--scope global`.
7. From the agent session, call `compozy__extensions_setup {name: "acme-tool"}` on the global
   installation: the read succeeds, and a write is refused as a scope error with nothing written.
   Install `acme-tool` in the agent's workspace, then read, write a value for the `daemon_env` input
   `region` (accepted, now `set`; only that workspace's runtime restarts), then write `project`
   (already `set`): refused with `extension_input_overwrite_denied` listing `project`, nothing
   written. The global instance and other workspaces stay unchanged.
8. Install a workspace-only copy with its required inputs set in the selected profile. Disable it
   and re-enable it with `-o json`. Enable succeeds and the subprocess starts with the stored
   inputs. Another profile without those inputs still gets `extension_inputs_required` on enable.
   Unbind a required input so the workspace runtime reports an error, then verify disable succeeds.
9. Bind `REGION` for the global installation in one profile. Export it in the shell and stop the daemon.
   Run `compozy extension list --profile <name> -o json` for that profile and another profile without the binding.
   Only the second profile lists `REGION` in `daemon_env`. Neither command shows the value or a Vault reference.
10. Use a separate fixture with required nonsecret `region` for the MCP server alone. Supply `REGION` through the daemon.
    Enable the extension. Confirm the CLI suggests `compozy extension status <name>` and omits `secrets set`.
    Save the input with `compozy extension setup <name>`. Confirm the warning disappears.

Pass: values never appear in output, logs, events, SSE or transcripts; the installed version,
attachments and enablement never change.

src: .compozy/tasks/extension-inputs-setup-deps/_tests.md

QA 2026-11-22 (#1845 PR A, lab build f9f47e42b stamped v0.7.9): steps 1, 2, 4 and 5 pass. Step 3
as written is unreachable: an update that leaves a required stored value invalid is refused at
install preflight (`invalid: ["project"]`); the optional-invalid variant passes through `--all`.
Step 4's default rerun prompts a `daemon_env` input by design, so its "no prompt" holds only once
`region` is bound. Step 6 passes for the global refusal, the workspace write and profile isolation;
a local-path package cannot hold global and workspace installations at once. Step 7's agent
identity rules are unverified (no provider in the lab); operator `tool invoke` read/write passes.
Fails on BUG-20261122-unset-input-binding-resurrected. Details in the dated report.

Re-walk 2026-11-22 (lab build `331c6f564` stamped v0.7.9, after the
BUG-20261122-unset-input-binding-resurrected fix): step 5 passes. `--input project=…` with stdin
redirected writes and exits 0. With `api_token` unbound, the redirected setup lists the inputs,
names `api_token` and exits 2. After `secrets unset --env REGION`, `region` reads `daemon_env`.
The next one-input write reports `Updated 1 input` and leaves `REGION` unbound. A reinstall in the
same cell starts `region` from `daemon_env`, both after an unset and after removing a bound value.
Steps 3, 6 and 7 were not re-walked. The scenario stays `fail` on the open
BUG-20261122-install-enable-500 (filed upstream as compozy/compozy#1959) and the new
BUG-20261122-workspace-enable-reads-global-inputs. Evidence:
docs/qa/evidence/2026-11-22-gh-1845-pr-a-rewalk/cli/ (r1–r4).

QA 2026-11-22 (GH-1845 PR B re-walk, head `0cb8b750d`, `[automation] enabled = false`): the
no-input fixture `acme-plain` installed with `--enable` and started in one step, so
BUG-20261122-install-enable-500 (compozy/compozy#1959) is verified (report `docs/qa/reports/2026-11-22-gh-1845-pr-b-extension-dependencies-rewalk.md`). The input-bearing
install in this scenario's step 1 was not re-walked.
