---
id: RT-provider-proxy
area: RT
title: Use the accounts of a CLIProxyAPI server, protect its keys, and continue sessions when quota returns
persona: Rafa
journey: J-provider-usage
expected: One connection routes Claude Code, Codex and Google Antigravity through the proxy and shows each account of the pool. The keys are not in the config, the output, the logs or an agent process. One refusal of the management key stops the requests with that key. When every account of a pool is at its limit, the session waits and then continues once, in order, with no repeated work. Turning the proxy off returns each provider to its direct sign-in from the next turn.
entry_points: Settings › Providers › Provider proxy; Usage; compozy provider proxy connect|status|check|recheck|on|off|disconnect; compozy provider usage list --accounts; /api/provider-proxy*; compozy__provider_proxy_status; compozy session new; web session window
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: APP-provider-usage-tray; ET-provider-usage-surfaces; RT-provider-error-handoff; RT-provider-auth-recovery
---

Added 2026-12-30 for the Provider Proxy spec (`provider-proxy`). **Not verified.** CI covers the behavior with
a controlled server. No person ran the walk below.

- Part A uses a controlled server and synthetic accounts. A QA agent can run it in an isolated lab.
- Part B uses a real CLIProxyAPI server and real accounts. **Only the operator runs Part B.** An agent must not
  start it, ask for the keys, or read the credential files of the server.

## Part A: isolated lab with a controlled server

Use a unique home, port and socket, and the fake server of `internal/providerproxy/proxytest`. Use only synthetic
keys and fictional account names.

1. Connect with a valid client key and no management key. The routed providers read `through proxy`, and the
   accounts read `—`. Usage shows **Accounts are not visible** and **Add management key**.
2. Connect again with both keys. Accounts and limits appear. `config.toml` contains only the two `vault:`
   references.
3. Connect with `http` to a private IP address. The dialog shows **This connection is not encrypted**, and the
   terminal prints the warning. Connect with `http` to a public host. The result is
   `provider_proxy_address_not_allowed`, and nothing is saved.
4. Refuse the management key one time. The state is `management_key_refused`. Wait two poll intervals. The
   server gets no other request with that key. A new session still starts through the proxy.
   Then connect to a server that lists no Antigravity model. The route of Google Antigravity is `direct`. Click **Use the proxy** in
   its row. The result is `provider_proxy_no_account`, and nothing is saved. Add a model on the server and click again. The route is
   `automatic`. Remove the model. A new Antigravity session fails with the same code and does not use the direct sign-in.
5. Stop the server. A new session of a routed provider fails with `provider_proxy_unreachable`, and it does
   not use the direct sign-in. Usage shows **The proxy does not answer** and the last numbers.
6. Put `[provider_proxy]` in a workspace file and then in a profile file. Both are refused. As an agent, use
   `compozy__config_set` for `provider_proxy.enabled`, and call `PATCH /api/provider-proxy`. Both are refused.
7. Read `compozy__provider_proxy_status` and `compozy__provider_usage_list` as an agent. The first has no
   address. The second has hidden account names. From a paired device, `GET` works and each write returns
   `provider_proxy_operator_only`.
8. Put all accounts of one provider at their limit, and prompt three sessions. Each session has
   `waiting_on: "provider_quota"`. Return one account. The oldest session continues first, and the others follow.
   Each session has one copy of its message. `quota_wait.state` changes from `waiting` to `continuing`, and `quota_wait` is
   absent after the first output. In the web, the window shows **Waiting for quota** above the transcript. The session
   list, the board card and a subagent row show `Waiting for quota · 41m`. After the wait, the transcript shows
   `Waited 41m for quota, then continued`. In the phone app, the list row shows the waiting icon. The
   session menu and the session details show **Waiting for quota**. The details also show **Waiting on** with **Provider quota**.
   Repeat, and prevent the start of one session when its turn comes. After one minute, it goes behind the others.
   Repeat, and connect again with a new client key during the wait. The sessions keep their wait and continue.
9. Repeat step 8 after an agent wrote a file. The continuation does not write it again.
   Repeat step 8 with a server that does not answer the turn. After two minutes without progress, CompozyOS stops the turn, and the session
   waits. `quota_wait.attempt` increases by one, also when the next turn is silent. The transcript on the web and the
   phone has no stop sentence for the silent turn. Its `session.turn_quiesced` receipt has `stop_cause: "quota_wait"`. Repeat, but return an
   account before the two minutes end. CompozyOS does not stop the turn. Repeat, and cancel the turn during the automatic stop. The wait
   ends. Repeat with a steer. The wait stays. Repeat with an agent that calls a tool while CompozyOS stops the turn. After the quota returns, the
   agent gets the continuation and not the original message, and the tool runs one time.
   Queue three messages from another agent and refuse their turn. The first message waits, and the other two return to the queue. Return an
   account. Each message runs one time, in order. The sender used `notify_on_complete`. It gets no result during the wait, and then it gets the
   answer of the later turn. An extension that reads the session gets the turn state `running` during the wait.
10. During a wait, restart the daemon. The wait stays, and the session continues when an account returns. Repeat with
    `compozy daemon stop` and a later `compozy daemon start`, and with a killed daemon process. The result
    is the same each time, and each message runs one time. Quit the app during a wait. The daemon and the wait continue. Repeat the daemon
    restart with a child session. The parent gets the answer. Repeat with `compozy daemon stop`. The child continues after the next start,
    its subagent row is `canceled`, and the parent does not get the answer. Stop a session during its wait, then restart the daemon and
    return an account. That session does not continue. Repeat with an archived session, with a deleted one, with a session that
    was already stopped, with a child whose parent you stop, and with a session that its owner stops. Then
    set `session.restart.auto_continue = false` and restart during a wait. No session continues by itself. A wait whose turn already
    did work ends. A message that did not run stays saved, and it runs before
    the next message. Until then, an extension reads the turn state `failed`.
11. Refuse the same session five times. The automatic attempts stop, and the message stays. The notice reads
    **Automatic resume stopped**, and `quota_wait.state` is `attempts_ended`. An extension reads the turn
    state `failed`. Send a new message. The message that did not run goes first. Repeat with a delegated subagent
    whose agent writes some text in the first attempt only, and then stays silent in each attempt. The parent gets one `failed` result. Its error names the attempt limit,
    and its result has the partial text. Restart the daemon. The result stays `failed`. Repeat with a spawned child. It needs attention, and its parent gets one early-stop wake. Repeat with a turn that already
    did work. `quota_wait` is absent. The session shows the provider error with its actions, and the transcript shows `Stopped continuing by itself after repeated quota refusals`.
    Then return an account and make the start of the waiting turn fail. The transcript shows `The queued message still waits.`
    with the cause, and `quota_wait.attempt` increases by one. Restart the daemon and make the session fail to open five
    times. The notice reads **Automatic resume stopped**, the message stays, and the turn state is `failed`. Change the state of the pool. The session
    tries again. Repeat, but send a message in place of the pool change.
    Kill the agent process during a wait while the daemon runs. The session still reads **Waiting for quota**. Return an account. The
    session opens again, and the message runs one time. Set `session.restart.auto_continue = false`, restart the
    daemon, and repeat with a new wait, also after a turn that already did work. The session opens again too. Repeat with an agent that
    exits after each reopen and before its turn. After five attempts, the notice reads **Automatic resume stopped**, and
    the message stays. Send a message. The attempts start again. Repeat with a new client key in place of the message. Stop, archive and delete a session after its agent exits. The wait ends with no **Not sent** mark.
    Make the workspace of a waiting session unreadable and restart the daemon. The session stays in **Waiting for quota**. Correct the
    workspace. The session is in the order again after at most 30 seconds. Kill the daemon after it takes a waiting message and before the turn starts. After the next start, the message
    waits again and keeps its place and its attempt count. It then runs one time. Repeat, but kill the daemon after the turn
    starts and before its first output. The message shows **Not sent**, and it does not run by itself.
12. Click **Don't continue** during a wait. The notice goes away, and a message that did not run shows **Not sent**. Repeat
    with the cancel route. Repeat with a second message in the queue of an open session. The second message runs,
    and the canceled one does not. Repeat on a delegated subagent. The parent gets one result: `failed` for a refused turn, and `canceled` with the
    partial text for a silent turn. Repeat after a daemon restart, before the child opens again. The result is `interrupted`. Repeat with a
    second message in the queue of the child. The parent gets the answer of that message. Then turn off **Continue sessions when quota returns** and refuse a turn. The notice reads
    **Automatic resume is off** and has no **Don't continue**. `quota_wait.state` is `resume_off`, and an extension reads
    the turn state `failed`. Repeat, but turn the setting off during a wait whose message did not run. The turn state is `failed` too. The notice adds that the waiting message runs before the new one, and it has
    **Don't continue**.
13. Run a Loop, a Goal and an automation on the full pool. They keep their own retry rules and do not enter the
    quota wait.
14. Fail one account test, also with a 401 or 403 whose body has `verified: false`. Only that account pauses for 30 minutes. The
    management key stays active, and the other accounts keep their usage.
15. Repeat the Settings and Usage steps in `pt-BR`.

### Temporary fallback during a long wait (IT-016, pending)

1. Leave one free account. Confirm that the model stays unchanged. Then limit all accounts for 30 minutes.
2. Limit the reserve for 20 minutes. Confirm `quota_wait.all_limited` and the earlier `next_selection_at`.
3. Restart before either reset. Confirm one continuation on the reserve, then a return after the original reset.
4. Repeat with a silent turn and a simultaneous refusal. Confirm one row for the source turn.
   Repeat with a refusal after the reserve gets its permit. Confirm one reserve prompt before the probe timeout.
5. Repeat with no account and no reset. Open the original pool and confirm return on the next turn.
6. Stop a waiting session. Change the fallback list and open both pools. Confirm that no prompt starts.

## Part B: operator walk with the real server

**Who:** only the operator, on the computer that runs CompozyOS.

**Quota:** about ten short turns, plus at most two account tests. Use a small model and the prompts below. Do not
use up an account to make it reach its limit. If no account is at its limit on the day of the walk, do B1 to B5
and B9, and record B6 to B8 as not run.

**Management key:** the server blocks an address for 30 minutes after five wrong keys. This walk sends one wrong
key. Do not send another one.

**Before you start**

- CLIProxyAPI with the v8 management API runs, with two or more Claude Code accounts, one or more Codex accounts,
  and one Antigravity account if you have it.
- Write down the versions of CompozyOS, CLIProxyAPI, and the Claude and Codex adapters
  (`compozy provider adapter status claude`, then `codex`).
- Save a copy of `~/.compozy/config.toml`.
- Turn on **Hide account names** in Usage before each screenshot.

### B1. Connect

1. Run `compozy provider proxy connect http://127.0.0.1:8317`. Type both keys at the prompts.
2. Run `compozy provider proxy status` and `compozy provider usage list --accounts`.

Expected: the terminal does not show the keys. The account count of each provider agrees with CLIProxyAPI. The names
are hidden. `config.toml` has no key.

Evidence: the output of the two commands, and a screenshot of Settings › Providers › Provider proxy.

### B2. Run each real adapter

1. For Claude Code, Codex and Antigravity, start a session and send `Reply with the word ready.`
2. Send `Create a file named proxy-check.txt with the word ready.` to the Claude Code and Codex sessions.
3. Look at the request log of CLIProxyAPI.
4. Open the provider usage of Antigravity. Compare the weekly limit of one account with the Antigravity app.

Expected: each turn completes. The session details show **Through the provider proxy**. The server log has a request for
each turn. The session keeps its provider name and model. The Antigravity process starts as `agy acp --gemini-dir <dir>`.
Its usage shows the Gemini weekly limit and the Claude and GPT weekly limit, and each value agrees with the app.

Evidence: a screenshot of each session, and the time and model of each log line without account names.

### B3. Look for the key in the agent process

1. Keep one session of each provider open. Find the process ID of its agent.
2. Run these commands for each provider. Type the client key at the hidden prompt. The key does not enter an argument.

   ```bash
   read -rs KEY
   agent_tree() { echo "$1"; for child in $(pgrep -P "$1"); do agent_tree "$child"; done; }
   read_tree() { agent_tree "$1" | while read -r p; do ps eww -o command= -p "$p"; done; }
   read_tree <pid> | grep -c 'PATH='
   read_tree <pid> | grep -cF -f <(printf '%s' "$KEY")
   grep -rlF -f <(printf '%s' "$KEY") ~/.compozy/provider-proxy ~/.compozy/logs ~/.compozy/config.toml
   unset KEY
   ```

Expected: the first count is 1 or more. It proves that `ps` can read the environment. If it is `0`, record this step as not verified.
The second count is `0` for each provider, also for the processes that the adapter starts. The last command prints no file name.

Evidence: the two counts for each provider. Do not save the output of `ps`. It contains the temporary token.

### B4. Compare the numbers

1. Open Usage. Compare the remaining quota and the reset time of one Claude Code and one Codex account with the page of
   the provider.
2. Compare the same accounts with `compozy provider usage list --accounts`.
3. Click **Show reset windows**.

Expected: the remaining value in the app and the used value in the CLI add up to 100%, with a rounding difference of at
most one point. The reset times agree with the provider.

Evidence: a screenshot of Usage with hidden names, and the CLI table.

### B5. Refuse the management key one time

1. In Settings, enter one wrong management key. Click **Check and connect**.
2. Confirm that nothing was saved and that `compozy provider proxy status` still reads `connected`.

Expected: the dialog reports the refused key. The previous connection continues to work. The server is not blocked.

Evidence: a screenshot of the error in the dialog.

### B6. Wait for quota

Only when one account is already at its limit.

1. In CLIProxyAPI, turn off the other accounts of the same provider. Confirm that `compozy provider proxy status` reads
   `waiting` for this provider, with a next return time.
2. Start two sessions. Send `Reply with the word ready.` to each one.
3. Read `compozy session status <id> -o json`.

Expected: both sessions read `waiting` with `waiting_on: "provider_quota"`, and their windows show **Waiting for quota**. No session fails, and no request repeats in the
server log. The return time agrees with the provider.

Evidence: the `quota_wait` object of each session, and a screenshot of the session window.

### B7. Continue

1. In CLIProxyAPI, turn on one of the other accounts.
2. Do nothing in CompozyOS for one minute.

Expected: the older session answers first. The second one follows. Each transcript has one user message and one answer.

Evidence: the end of both transcripts, with the times.

### B8. Test an account

Do this step after the return time of the account that was at its limit.

1. Wait at most 15 minutes. Read `compozy provider usage list --accounts`.
2. If the account still reads `waiting`, open its row in Usage and click **Test now**, or run
   `compozy provider proxy recheck <account_id>`. Get the ID from `-o json`.

Expected: the account reads `available`. CLIProxyAPI uses it again for a new turn. An early test, before the account has
quota, does not occur.

Evidence: the table before and after, and the metric `provider_proxy_recheck_total` if the metrics export is on.

### B9. Return to the direct sign-in

1. Run `compozy provider proxy off`. Send `Reply with the word ready.` to the Claude Code session of B2.
2. Run `compozy provider proxy on`, and send it again.
3. Turn on the CLIProxyAPI accounts that you turned off. Compare `config.toml` with your copy.
4. If you do not want to keep the connection, run `compozy provider proxy disconnect --yes`.

Expected: the first turn uses the direct sign-in, with no new line in the server log. The second uses the proxy. The
conversation stays the same.

Evidence: the two log times.

### Record

Save the evidence under `docs/qa/evidence/<date>-provider-proxy/`. Look at each file first. Remove a file that shows a key, a
token or a real account name. Then write the report, and set `qa_status`, `evidence` and `last_report` here.

Repeat B2, B3 and B6 to B8 when a managed adapter gets a new major version. CI cannot check the real `providers/set`
behavior, because it needs accounts.
