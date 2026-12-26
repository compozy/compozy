---
id: ET-ext-secrets-binding
area: ET
title: Bind extension secrets without exposing them
persona: Bruno
journey: J-extension-kit-lifecycle
expected: A declared environment key binds to an existing Vault reference or hidden input at the exact extension instance scope, while list and every transport expose only bound key names.
entry_points: /docs/extensions/secrets, /docs/extensions/install and CLI extension secrets reference; compozy extension install (TTY input prompt); compozy extension secrets set --value-stdin|bind|list|unset [--workspace] -o json|jsonl|toon; GET|PUT|DELETE /api/extensions/:name/secrets[/env] over HTTP and UDS; compozy doctor --only extension
qa_status: untested
bug_ids: [BUG-20261122-install-enable-500, BUG-20261122-unset-input-binding-resurrected, BUG-20261122-workspace-enable-reads-global-inputs]
fix_status: fixed
retest_status: pass
fix_commits: [331c6f564, 016f0f6f5d]
evidence: docs/qa/evidence/2026-11-22-gh-1845-pr-a; docs/qa/evidence/2026-11-22-gh-1845-pr-a-rewalk
last_report: docs/qa/reports/2026-11-22-gh-1845-pr-a-extension-inputs.md
overlaps: ET-019; ET-web-extension-detail; ET-extension-setup-inputs
---

QA impact 2026-08-02: new secret-binding lifecycle. Walk global and workspace instances, update
survival, stale declarations, unset/remove GC, deterministic 400 binding classes, and
plaintext/reference redaction across output, logs, events, SSE, and transcripts. No native tool may
write a secret.

QA impact 2026-11-22 (#1845, subprocess inputs): the extension subprocess now receives inputs bound
to a `requires_env` key. Status reset to `untested` until this addition is walked; the earlier walk
above still stands for bindings.

Fixture: a local extension with `requires_env = ["ACME_TOKEN"]`, one required `secret` input
`api_token` bound to `{type="env", name="ACME_TOKEN"}`, `min_compozy_version` at the subprocess-inputs
floor, and a subprocess that writes whether `ACME_TOKEN` is set (never the value) to its log.

Steps:

1. In a real terminal, `compozy extension install <path> --enable`. The CLI refuses with
   `extension_inputs_required`, prompts `API token for Acme (secret): ` with hidden input, and retries;
   the extension installs and starts. The log shows `ACME_TOKEN` present.
2. Repeat the install with stdin redirected (`</dev/null`) and with `-o json`: no prompt, the message
   names `api_token` with the `--input`/`--input-file` guidance, exit code 2, nothing installed.
3. Press Ctrl-C at the prompt: exit without a retry, nothing installed.
4. Install a second instance (`--workspace`) with `--input api_token=...`, then
   `compozy extension secrets unset <name> --env ACME_TOKEN --workspace <ws>` followed by
   `compozy extension secrets set <name> --env ACME_TOKEN --workspace <ws>`: `compozy extension setup
   <name> --workspace <ws> -o json` shows `api_token` `set`, and after restart the subprocess still
   receives `ACME_TOKEN`.
5. Disable and re-enable the workspace installation in the same profile. Setup still shows
   `api_token` as set and the restarted subprocess reports that it received `ACME_TOKEN`.

Pass: the value never appears in CLI output, logs, events, SSE or transcripts; the daemon's own
`ACME_TOKEN` environment variable never reaches the subprocess.

QA impact 2026-12-24: CompozyOS keeps `COMPOZY_VAULT_KEY` and `COMPOZY_INTERNAL_*` away from
extensions. Status reset to `untested` until step 6 is walked.

6. Start the daemon with `COMPOZY_VAULT_KEY`, `LOOKUP_MODE=fast` and `SIGNING_KEY=qa` in its
   environment. Install two local extensions, each with one MCP server. `key-reader` sets
   `env = { KEY = "{{env:COMPOZY_VAULT_KEY}}" }`. `neighbor` sets
   `env = { MODE = "{{env:LOOKUP_MODE}}", KEY = "{{env:SIGNING_KEY}}" }`. Restart the daemon. It starts,
   the server of `neighbor` is available and the server of `key-reader` is not. The daemon log names
   `key-reader` and the refused variable, and it holds a warning about `SIGNING_KEY`.
   `compozy extension provenance neighbor` lists `daemon_env:LOOKUP_MODE` and `daemon_env:SIGNING_KEY`.

## Explicit subprocess mappings

1. Give the daemon two nonsecret fixture variables, `REGION` and `ZONE`. Declare both in `requires_env`.
2. Set `REGION = "{{env:REGION}}"` under `[subprocess.env]`. Confirm the process receives only `REGION` of the two names.
3. Confirm status lists only `ZONE` in `daemon_env`. Check that JSON and CLI output omit both values.
   Call `compozy__extensions_info` and `compozy__extensions_list` in both views. Confirm the same names and no values.
4. Bind `ZONE` for the instance. Confirm the warning disappears and the process receives both names.
5. Delete only the fixture's `ZONE` item through the Vault API. Keep the binding and the daemon variable.
6. Confirm `ZONE` appears in both `bound_env_keys` and `missing_env`. Check that status omits the value and Vault reference.
7. Restore the binding. Add `HOME` to `requires_env` without a template. Start the daemon with a nonempty `HOME`.
8. Confirm the process receives `HOME` and status omits it from `daemon_env`. Record only whether the variable exists.

src: .compozy/tasks/extension-inputs-setup-deps/_tests.md

QA 2026-11-22 (#1845 subprocess inputs): steps 2–4 pass, with no value in any transcript or log
and the daemon's own environment absent from the subprocess. Step 1: the hidden prompt, retry and
install work, but the install-time enable fails with a masked 500
(BUG-20261122-install-enable-500); a later `enable` starts the extension and it receives
`ACME_TOKEN`. Details in the dated report.

Re-walk 2026-11-22 (lab build `331c6f564` stamped v0.7.9): step 4 passes. A workspace installation
in `ws-b` went through `secrets unset --env ACME_TOKEN` and then `secrets set --value-stdin`.
Setup read `api_token` `set`. The next `setup --input project=true` reported `Updated 1 input` and
restarted the instance under a new PID, and the subprocess logged `ACME_TOKEN` present. The
daemon's own `REGION`/`ACME_TOKEN` never reached it. A restart through `disable` then `enable` is
refused by BUG-20261122-workspace-enable-reads-global-inputs, so the setup write did the restart.
Step 1 was not re-walked; BUG-20261122-install-enable-500 is still open upstream (compozy/compozy#1959).
Evidence: docs/qa/evidence/2026-11-22-gh-1845-pr-a-rewalk/cli/r5-sb4.txt, r8-sb4-restart.txt.

QA 2026-11-22 (GH-1845 PR B re-walk, head `0cb8b750d`, `[automation] enabled = false`): the
no-input fixture `acme-plain` installed with `--enable` and started in one step, so
BUG-20261122-install-enable-500 (compozy/compozy#1959) is verified (report `docs/qa/reports/2026-11-22-gh-1845-pr-b-extension-dependencies-rewalk.md`). The input-bearing
install in this scenario's step 1 was not re-walked.

QA impact 2026-12-25: a program that prints its bound secret and ends before the handshake gives
`422 extension_activation_failed` with the cause. Check that the message, `compozy extension status` and the
daemon log show `[REDACTED]` in place of the secret. Not walked yet.

Start a background daemon with a disposable Vault key and a test webhook secret. Restart it. Confirm that both bindings still work.

Disable and enable forge-github with only a GitHub CLI login. Confirm that Setup offers an optional token.
For a bare name present only in the daemon, confirm status warns that the process cannot receive it.
Bind that name and verify that the warning disappears for this instance only.
