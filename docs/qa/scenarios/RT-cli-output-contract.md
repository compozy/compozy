---
id: RT-cli-output-contract
area: RT
title: Read the result, the error, and the progress of any CLI command
persona: Ada
journey: J-15
expected: Stdout has only the result. A failed command writes one error in the requested format to stderr and exits with a code that a script can use. A person gets one line for each configuration warning, progress lines during a long wait, and a table that fits the terminal.
entry_points: compozy <any command> -o human|json|jsonl|toon; compozy <list command> --wide; compozy daemon start|stop|restart|status; compozy workspace|session remove; compozy vault delete; compozy tool invoke; compozy logs --follow; compozy session events --follow; compozy open
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-001; RT-002; RT-018; RT-023; ET-extension-cli-error-remediation
---

QA impact 2026-12-24: new owner of the CLI output contract. Use a disposable home.

## Errors and exit codes

1. Run `compozy session status missing -o json`. Verify an empty stdout, one JSON object with `error` and `code`
   on stderr, and a non-zero exit code. Repeat with `-o jsonl`. Verify one line with `type: "error"`.
2. Repeat step 1 with `--output=json`, `--json`, and the flag before the subcommand. Verify the same object.
3. Run `compozy session stop <id> -o xml`. Verify exit code 2, and verify that the session still runs.
4. Run `compozy session lsit`. Verify exit code 2 and a suggestion. Repeat with `-o json`. Verify
   `code: "usage_error"`.
5. Run `compozy session new something`. Verify exit code 2, a hint, and no new session.
6. Stop the daemon. Run `compozy session list -o json`. Verify exit code 69 and `code: "daemon_unavailable"`.
7. Run a command that takes longer than `COMPOZY_CLIENT_TIMEOUT=5s`. Verify exit code 69, the code
   `daemon_request_timeout`, and a text that names the setting. For a change, verify the sentence that the daemon
   can still complete it.

## Warnings and progress

1. Put a deprecated key in `config.toml`. Run `compozy session list`. Verify one `warning:` line on stderr.
2. Repeat with `-o json`, `-o toon`, and shell completion. Verify an empty stderr.
3. Run `compozy config validate -o json`. Verify the same warning in `warnings`.
4. Run `compozy daemon start`, `restart`, and `stop`. Verify the progress lines on stderr. Repeat with `-o json`.
   Verify no progress line.
5. Occupy the HTTP port. Run `compozy daemon start`. Verify the last lines of the start log and the path of the log.
6. Run `compozy daemon status` and `compozy status`. Verify the same output.
7. Run `compozy open` on a host without a browser. Verify the URL.

## Long waits

1. Set `COMPOZY_CLIENT_TIMEOUT=5s`. Run `compozy terminal exec --yield 20s -- sleep 12`. Verify the result after 12
   seconds and no `daemon_request_timeout`.
2. With the same limit, take control of a tab in the app. Run
   `compozy browser wait <tab_id> --control-available --timeout-ms 60000`. Release the control after 40 seconds.
   Verify that the command returns then.
3. With the same limit, run `compozy provider usage refresh --wait 20s` and an extension install that downloads for more
   than 5 seconds. Verify that both complete. Repeat the install and press Ctrl-C. Verify that no extension is installed.

## Questions before a permanent deletion

1. In a terminal, run `compozy workspace remove <name>` for a project with a stopped session. Verify that the question
   names the project, its folder, and `compozy workspace archive`. Answer `n`. Verify that the project and the session
   still exist. Repeat and answer `y`. Verify that the project is absent.
2. Repeat step 1 with `session remove`, `loop delete`, `vault delete`, `automation jobs delete`,
   `automation triggers delete`, `extension remove <built-in> --permanent`, and `computer remove`. Repeat one of them
   with `--yes`. Verify no question.
3. Run `compozy vault delete <ref> -o json` without `--yes`. Verify the JSON result on stdout and one warning on stderr
   that names `--yes` and v0.10.0. Run it again with `--yes`. Verify an empty stderr.
4. Press Ctrl-C at the question of step 1 and at the hidden prompt of `compozy secret set <path>`. Verify that each
   command ends, that nothing changed, and that the terminal shows the text that you type next.
5. Repeat step 1 with `COMPOZY_LANG=pt-BR`. Verify the translated question, and that `s` confirms it.
6. Run `sleep 10 | compozy tool invoke compozy__tool_info -o json`. Verify a note on stderr after 2 seconds. Run
   `echo '{"tool_id":"compozy__skill_view"}' | compozy tool invoke compozy__tool_info --input - -o json`. Verify the
   result.

## Follow commands

1. Run `compozy logs --follow`. Restart the daemon. Verify one note on stderr, new lines after the restart, and no
   duplicate line. Repeat with `compozy session events <id> --follow` and `compozy extension logs <name> --follow`.
2. Stop the daemon and wait about two minutes. Verify exit code 69.
3. Press Ctrl-C. Verify `error: stopped by the user`.

## Tables

1. Run `compozy session list` in a terminal with 80 columns. Verify that no row wraps, that each ID is complete, and
   that columns without a value are absent.
2. Repeat with `--wide`. Verify each column at full width.
3. Pipe the command to `cat`. Verify the complete table.
4. Give a session a name with a line break and a terminal escape sequence through the API. Verify one clean row.
5. Repeat steps 1 and 2 with `COMPOZY_LANG=pt-BR`. Verify translated headers.
