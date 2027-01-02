## Always-on agents that start fast and work longer (spec `always-on-parity`) — 2027-01-01

- **Behavior.** A follow-up names the answer that closes it. A check with a failed read says so and tries again. A delivery check names the gap.
  A schedule can run one approved action, and a job can start only when its source changes. Triggers get templates, filter rules and a list of discarded events.
  One day card for each agent and local day joins the briefings. Ignored proposals slow their kind, and each agent has a daily notice limit.
  `/goal` in the main session runs in a linked session. An always-on agent can lead a Swarm. A long provider limit can start a temporary model change.
  A notice of the default profile can alert a phone that permits it. The alert stops when the operator sees the notice on the desktop.
  Requests go first. Quiet hours delay a notice, unless it reports a deadline or an access failure. Muted projects and notices above the daily limit send no alert.
  A person can move an always-on agent to another linked computer. Only one computer runs the agent at a time.
  New screens and commands cover the first task, the import of an agent, deliveries, memory changes and desktop apps.
- **Changed rules that a user can notice.** All three are in the release note.
  1. The rule "a turn failure never runs the reserve list" changes. A provider limit of at least `min_wait` now selects the next reserve model.
     An agent without `fallback_chain` waits as before. `[session.provider_fallback] on_limit = false` restores the old rule.
  2. A scheduled or quiet check with a failed read no longer ends in silence. It ends as `incomplete_read` and runs up to three times.
     Evidence of a possible write stops the repetition. Equal failures in one job make one report.
  3. `compozy__notify` can return `held-daily`. Each agent sends at most six notices in a local day, and the day card keeps the others.
     `notices_per_day = 0` removes the limit. Questions, approvals, failures, deadlines and skill reviews are exempt.
- **Native tools.** New: `compozy__agent_deliveries`, `compozy__agent_instance_goals`, `compozy__agent_instance_day_cards`, `compozy__agent_memory_changes`, `compozy__automation_discarded_events`,
  `compozy__automation_precheck_test`, `compozy__automation_trigger_templates`, `compozy__agent_instance_move_propose`, `compozy__agent_instance_move_status` and the toolset `compozy__native_apps` (`status`, `list`, `windows`, `snapshot`, `open`, `act`).
  Changed with optional fields: `follow_up_add` and `follow_up_update` (`expects`), `automation_jobs_create` and `_update` (`action_id`, `precheck`, `clear_precheck`),
  `automation_triggers_create` and `_update` (`template_id`, `template_config`, `filter_rules`), `goal_control` (`request_id`) and `agent_instance_proposal_kinds` (`ignored`, `hold_reason`, `notices_today`, `notices_per_day`).
  Without a tool, because only a person can do them: first task, agent import, start, cancel and restore of an agent move, undo of a memory change, run of a discarded event and a change of desktop app permissions.
- **CLI.** New: `agent deliveries`, `agent import`, `agent instance day-cards`, `agent instance goals`, `agent instance move-to-computer` (`status`, `cancel`, `restore-here`), `agent memory changes`, `agent memory undo`, `automation discarded run`,
  `automation jobs discarded list`, `automation triggers discarded list`, `automation jobs precheck test`, `automation triggers templates`, `first-task` and `native-apps`.
  New flags: `--expects` and its source fields, `--action`, `--precheck-file`, `--clear-precheck`, `--template`, `--template-config`, `--filter-rule`, `--clear-filter-rules` and `--request-id`. `session goal pause`, `resume` and `stop` accept `--expected-run-id`.
- **HTTP and UDS.** New routes under `/api/agent-imports`, `/api/first-tasks` and `/api/native-apps`, and for deliveries, memory changes, day cards, Goals of an instance, prechecks, templates and discarded events.
  New `POST /api/workspaces/{workspace_id}/sessions/{session_id}/notices/seen` with `notice_id` (`markSessionNoticeSeen`), also in both SDKs. Agents and apps cannot call it.
  New `/api/agent-instances/{id}/computer-move` with `/preflight`, and `/api/agent-instance-moves/{id}` with `/cancel` and `/restore-here`. Linked computers use the signed routes below `/api/agent-instance-moves/peer/`.
  A computer without the capability `agent_instance_move/1` gets `move_unsupported_version`. Work for an agent during or after a move gets `instance_moving` or `instance_moved`.
  `/api/settings/always-on` reads and changes `notices`, `move_max_payload_bytes` and `move_phase_timeout`. Existing payloads get optional fields: `expects`, `answer_*`, `gap`, `next_action`, `evidence`, `read_status`, `action_state`, `precheck_result`, `limit_fallback`, `quota_wait.all_limited`, `day_card_ref`, `goal_session_id` and `instance_team`.
  `request_id` makes a repeated Add of a follow-up return the first item. The daemon reports `follow_up_request_id.v1` in `GET /api/status/identity`, and the CLI refuses `--request-id` before the POST without it. `expected_run_id` protects Pause, Resume and Stop of a Goal: another open Goal returns 409 `goal_control_stale`.
  A day card marks the present day with `today`, and `new_revision` keeps its new items until a person sees the card. An agent import reports `created`, which is `false` when the agent existed.
  A move refuses a discarded event that contains a secret with `move_discarded_event_secret`. The reason `delivery_unknown` marks a phone notice whose delivery has no confirmation.
- **Doctor.** New codes `automation_precheck_failed`, `native_app_permission` and `agent_move_unfinished`. The second one names no app and no window.
  The third one comes from the probe `runtime.agent_moves`, which only the operator can read. It has the move ID and the phase, and no decision token.
- **Hooks.** New async `automation.job.prechecked` with the result and the counts. It has no source content.
  New async `agent_instance.moved` after the confirmation, with the move ID in `action_id` and the destination computer ID in `reason`. `turn.delivery_checked` omits the gap, the next step and the evidence.
  `remote.push.sent` and `remote.push.failed` can have the kind `notice`. They have no notice text.
- **Extensions.** The manifest gets `resources.precheck_kinds` and `resources.trigger_templates`. Both grant no permission. `sessions/status` adds `instance_team`.
  `sessions/annotate` accepts `require_child_eligible` and `required_child_tools`. An always-on main session can now create children, within its own limits and one worktree for each child.
  Swarm stores the owner of its lead in `00027_instance_lead.sql`. A Swarm that is open before the upgrade keeps its limits.
- **Config.** New keys, all with defaults: `[agents.always_on]` `notices_per_day` and `memory_tidy`, `[agents.always_on.swarm]`, `[agents.always_on.move]`, `[session.provider_fallback]`, `[automation.prechecks]`, `[native_apps]` and `[remote.push]` `notices` (default `true`, global only).
  All apply live, except `automation.prechecks.max_concurrent`. `[native_apps]` is global only and starts with `enabled = false`.
- **State.** Local migrations `00293` to `00311`. Some copy a table to change a constraint (jobs, triggers, suggestions, follow-ups and delivery checks) and keep each row.
  `00307` adds `notice_pushes`, the queue of phone alerts. Earlier notices do not enter it.
  `00308` adds the owner generation and the destination to `agent_instances`, and the move journal `agent_instance_moves`. `00309` adds `agent_instance_carried_usage`, so that daily and monthly limits continue after a move.
  `00310` adds the attempt to the saved results of automation writes. `00311` adds `native_app_stops`, which keeps a stop of desktop input until the next message of the person.
  Cloud migration `00021_agent_owner_generations.sql` keeps the owner of each moved agent. Its rollback stops when the table has rows. The signed Cloud route `POST /v1/computers/{id}/agent-instance-moves/preflight` checks the source before either computer pauses. Cloud deploys it before the release of the daemon.
  `00301` adds the existing numbered pull requests to the deliveries. Files count only from the upgrade. An older binary refuses the upgraded database.
- **Isolation and security.** New tables have a profile, directly or through their session or parent row, and project data also has a workspace. Deliveries, discarded events, day cards and memory changes respect the project access of the caller.
  An agent sees no line that the operator forgot. Scripts, MCP reads and Vault references in a check need the operator. HTTP checks refuse private addresses.
  The computer encrypts the text of a phone notice. A seen receipt needs the operator, or a linked device with `sessions:operate` and access to the session.
  A move needs two computers of one Pro account and, for a project agent, the same `origin` repository. The copy has no secret value, login, approval, permission or conversation. The plan shows names of secrets and logins only.
  A webhook trigger moves without its address and secret. The destination creates a new address and refuses each delivery until the operator saves a secret there.
  A return to an earlier computer uses the address and secret of that computer. Discarded events move without the source address.
  The decision token stays in the daemon and does not enter a response. The metric `compozy.agent.move.phases` has only the phase.
  A desktop app permission belongs to one profile, project, agent, platform and app. Linked computers and remote sessions have no desktop app access.
- **Compatibility (SD-013).**

  | Change | Regime | Treatment |
  | --- | --- | --- |
  | Local and Swarm migrations | 1, user state | Lossless and forward only. Each row stays. |
  | New tools, commands, routes, hook, manifest and config keys | 2, public surface | Additive. No old shape changes. |
  | Optional fields of existing tools and payloads | 2, public surface | Additive. An omitted field keeps the old behavior. |
  | The three changed rules above | 2, public surface | Release note. A config key restores rules 1 and 3. Rule 2 has no switch. |
  | `goal_on_instance_main` | 2, public surface | New daemons do not send it. Clients keep the code until v0.10.0 (`internal/retired/shims.go`). |
  | Go packages, `web/`, `@compozy/ui` and mobile code | 3, internal | Renamed with each consumer. No alias. |

- **Web and mobile.** New screens for the items above, **Settings → Desktop apps**, the dialog **Move to another computer**, and changes in the companion panel, the automation editor, the agent page, Memory and Home. Both locales ship together.
  The phone app has the **Agent notices** switch, which starts off. It shows a held action from its alert and declares the reasons that iOS requires for its APIs.
- **Skill and docs.** `skills/compozy/references/` has a new `native-tools-check-ins.md` and a new `computers-phone.md` for phones and push. It has updated always-on, computer, desktop, management, memory, Loop, Swarm, configuration and extension files.
  New pages `desktop/native-apps.mdx` and `agents/move-to-computer.mdx`. Updated pages in `agents/`, `automation/`, `computers/`, `configuration/`, `extensions/`, `getting-started/` and `loops/`, in both locales.
- **Release order.** Desktop apps stay off by default. Ship app control only after the desktop release that accepts both Apple teams, and only on systems with both input proofs.
  See `desktop/src/native-apps/README.md`.
  Deploy Cloud before the daemon release. An agent move needs the Cloud owner record. The phone app has no agent move.
  Phone notices need the Cloud deploy with the kind `notice` and a new phone build. Older Cloud versions do not accept the switch, and older phones get no notice.
- **Moved to a later spec.** Connected apps (Gmail, Calendar, Drive, Outlook and OneDrive) do not ship. See PE-006 in the [extension catalog](../gtm/ecosystem/extension-opportunities.md).
- **QA.** [Always-on journey](../qa/scenarios/always-on-unified.md), [session fallback chain](../qa/scenarios/RT-session-fallback-chain.md), [automation editor](../qa/scenarios/TA-web-automation-editor.md),
  [first run of Home](../qa/scenarios/RT-home-zero-inventory-first-run.md), [agent memory](../qa/scenarios/RT-agent-memory-startup.md), [check-in sources](../qa/scenarios/MS-always-on-check-in-sources.md),
  [phone notifications](../qa/scenarios/ET-mobile-push-notifications.md), [Swarm](../qa/scenarios/ET-swarm.md) and [tool permissions](../qa/scenarios/ET-native-tool-approval-grants.md). The walks with a person, real providers and desktop input remain open.
- **Glossary.** [Always-on work](glossary.md#always-on-work) has the new terms.

## Copy-on-write checkouts for every new worktree (`worktree-cow-checkouts`) — 2027-01-01

- **Behavior.** Every worktree that CompozyOS creates can share the disk blocks of unchanged files with an existing checkout of the
  repository. This extends `swarm-cow-checkouts`, which covered `caller_head` children only. CompozyOS selects the nearest checkout. A
  `caller_head` child keeps the caller's checkout. Paths, content and modes equal plain Git, and all shared files get the start time of the checkout.
  Any condition that prevents sharing leads to plain Git, not to an error. Adopted and existing worktrees do not change.
- **User state (SD-013).** No SQLite, layout or workspace file change. The selected checkout is not stored. A saved
  `worktrees.clone_child_checkouts` loads as `worktrees.clone_checkouts`, without a removal release, and the file is not rewritten.
- **Public surfaces.** New live config key `worktrees.clone_checkouts` (boolean, default `true`). `compozy config get`, `set` and `unset` accept the
  older name until v0.10.0 and warn on stderr. No verb, flag, route, DTO or creation error changes.
  An older daemon rejects a file with the new key. The release note and the Worktree configuration page give the `unset` commands.
- **Native tools.** `compozy__config_get`, `compozy__config_set` and `compozy__config_unset` accept the new key, and the older name until v0.10.0.
  No tool ID or schema changes. The shim records are in `internal/retired/shims.go`.
- **Extensibility and hooks.** A child session that an extension creates gets the behavior for every base. The host API, manifests, SDKs, MCP,
  CompozyOS hooks and worktree events do not change. The Git `post-checkout` hook runs once and can receive `GIT_DIR` for every worktree.
- **Observability.** The INFO event `worktree checkout ready` replaces `worktree child checkout ready` and covers each creation.
  It reports `method`, then the source and file counts, or `reason`.
- **Workspace isolation.** The shared checkout can belong to another session, profile or extension of the same repository.
  CompozyOS reads only tracked paths of the target commit, and accepts only bytes that equal a blob of that commit. The creator can already read
  that blob through Git. Sharing brings no local edits, untracked files, ignored files or extended attributes to a ready worktree.
  The separate `copy_list` step can still copy ignored files from the workspace root.
  Accepted risk: a daemon stop can leave up to 4 files with local edits in the kept, locked folder of an extension child.
- **Cancellation.** Rollback keeps a new branch that another checkout has, and records an incomplete rollback.
- **Web, docs, skill and QA.** No Web change. Both site locales and the official `worktrees.md`, `worktrees-shared-files.md`,
  `configuration.md` and `swarm.md` references describe the behavior. `MS-worktree-config-bootstrap`, `RT-worktree-reconcile-branch-safety` and `ET-swarm` contain the results of the QA-001 walk.
  The walk gives no conclusion about time. `ET-swarm` step 6 is pending.
  Linux reflink and repositories above 50,000 files were not measured.

## Antigravity launch and quota through the provider proxy — 2026-12-31

- **Behavior.** A routed `agy` session starts as `agy acp --gemini-dir <dir>`. The CLI refuses the flag before `acp`.
  The quota summary request names the Google Cloud project of the login, on the proxy route and on the direct route.
  The proxy route reads `project_id` from the credential list. A server without it gets the earlier empty request.
- **Native tools, hooks, config, wire shapes and storage.** No change. `provider_usage_list` can return more windows for `agy`.
- **Isolation and security.** The project ID stays in the daemon. It does not enter a log, an account DTO or an agent process.
- **Web, site docs and official skill.** No change. They do not name the argument order or the request body.
- **QA.** `RT-provider-proxy` B2 and `RT-agy-acp-provider` step 8. The live walk needs an operator account.

## Provider proxy, new Usage and waiting for quota (spec `provider-proxy`) — 2026-12-30

- **Behavior.** One CLIProxyAPI connection routes the built-in `claude`, `codex` and `agy` through a server of the operator.
  Second-account and `bound_secret` providers stay direct. `agy` with a custom command stays on it. `claude` and `codex` use the proxy also with one.
  Agents get a loopback address and a temporary token of a local bridge. The client key does not enter an agent process.
  The bridge asks for uncompressed answers, decodes gzip and refuses each other `Content-Encoding` with 502.
  A session whose pool is at its limit waits and continues by itself, oldest first. It stops the attempts after five refusals without progress.
  An attempt that fails before the turn starts counts as a refusal, and so does a silent turn that CompozyOS stops. Five failed reopens stop the timer, and the wait stays.
  An agent that exits again after a reopen counts as a failed reopen. An operator message, or a change of the pool state, the route or the client key, starts the attempts again.
  The wait survives each end of the daemon: a restart, a stop, a reboot and a crash. An operator stop, archive or delete of the session ends it, and so does the stop of its parent or a stop by its owner.
  An agent process that exits by itself and a fatal prompt failure keep the wait. After **Don't continue**, the next queued message of a live session runs.
  A silent turn continues when its pool stops waiting before the stop. A stop, archive or delete adds no `not_sent` marker.
  A refused batch keeps its first message in the wait row and returns each follower to the queue. A reply watch and a subagent result follow the message to the turn that answers it.
  A turn that did provider work does not get its message again, also when the work arrives during the stop of a silent turn. Its continuation replaces the kept message in one transaction.
  If that write fails, the wait ends. Known limit: after a daemon crash between the first output and the end of such a turn, the kept message can run again.
  After the attempt limit in a delegated subagent, its parent gets `failed`. For a silent last turn, the error names the limit, and the result keeps the last partial text. The extension turn state and the reply watch read `failed` too.
  The parent of a spawned child gets the early-stop wake at that limit, not a `failed` result.
  After **Don't continue** on a delegated subagent, its parent gets `failed` for a refused turn, or `canceled` with the partial text for a silent turn. A child that a daemon restart stopped, and that did not
  open again, gives `interrupted`. A queued message keeps the subagent open.
  `compozy daemon stop` cancels each open delegate, as before. A child that waits continues after the next start, but its parent does not get the answer. A daemon restart, also for an update, keeps the delegate open.
  The saved route ID uses the server address and the provider, so a new client key keeps the waits. Without an Antigravity model, a connection saves `direct` for `agy`, and an explicit request is refused.
  After a crash of the daemon during the start of a waiting message, the message returns to its wait when the turn provably did not start.
  In each other case it is marked `not_sent`, and the turn can have run.
  `session.restart.auto_continue = false` ends a continuation at the next daemon start and keeps a message that did not run. It has no effect after an agent exit while the daemon runs.
  Loops, Goals, automations and direct sign-ins keep their own retry rules.
- **Model catalog.** A turn no longer waits for the live model probe of another provider. A refresh of all providers now blocks
  the other refreshes only while it reads a source that serves several providers. This applies also without a proxy.
  The saved catalog uses the durable proxy route, so a daemon restart or a new client key on the same address keeps it. The new key also refreshes the models of the
  routed providers in the running daemon. No contract, config or schema change.
- **Native tools.** New `compozy__provider_proxy_status` (read-only, no address). `compozy__provider_usage_list` adds `pool` and `accounts` with hidden names.
  It also hides e-mail addresses of direct sign-ins. `compozy__subagent_status` adds `waiting_for_quota` and `until`. No agent write.
- **CLI, HTTP and UDS.** New `compozy provider proxy connect|status|check|recheck|on|off|disconnect` and six routes under `/api/provider-proxy`.
  `compozy provider usage list` adds `--accounts` and `--show-accounts`. Usage reads add `account_names=masked|full`. All of these are experimental.
  New `POST /api/workspaces/{workspace_id}/sessions/{session_id}/quota-wait/cancel` on both transports. It has no CLI verb and no native tool.
- **Session contract.** `waiting_on` gets `provider_quota`, before `sessions` and `monitor`. The payload gets `quota_wait` and `runtime.provider_route`.
  `quota_wait.state` is `waiting`, `resume_off`, `continuing` or `attempts_ended`, and `message_waiting` marks a kept operator message.
  `attempts_ended` has no `provider_quota` in `waiting_on`. The `error` event of a refusal that a wait handles gets `provider_error.quota_wait`, and the evidence of `prompt_not_sent` gets
  `user_turn_id`. Old events do not have these two fields.
  `stop_cause` gets `quota_wait` for a silent turn that CompozyOS stops. A session has it only when that stop failed.
  The TTL of a spawned session stops during the wait.
- **Hooks and extensions.** No change to hooks, manifests, the Host API or the SDK surface. An extension reads the turn state `running` while the input of a refused turn waits.
  After the attempt limit, after a paused reopen, or with automatic resume off, it reads the recorded state, which is `failed` for a refusal. A silent turn at the attempt limit is `failed` too. A message kept at the attempt limit, and each message behind it, runs only after a person continues. A delegate, a reply watch, a child wake and a session monitor do not wait for these messages. A live child at the limit gives its creator one early-stop alarm. After a daemon restart, the creator of an instance child can get one more `failed` wake for the same turn.
- **Config and state.** New `[provider_proxy]`, live, user scope only. Workspace and profile files that contain it are refused. Agents cannot change it.
  Both keys are Vault entries. Migration `00292` adds two columns to `session_input_queue`: the nullable `quota_wait_json`, and `quota_restored_turn_id` with an empty default. Account state stays in memory.
- **Isolation.** The connection belongs to the installation, and all profiles share its accounts. Only the local operator writes or reads full account names.
  Paired devices can read the state. Logs and metrics have no account name.
- **Compatibility (SD-013).** The migration and the payload changes are additive. `used_percent` keeps its meaning on the API, the CLI and the tools.
  Without a connection, routes and provider behavior stay the same. The old Usage view is deleted with no shim, because it is internal web code.
- **Web and docs.** Settings › Providers gets the **Provider proxy** group. **Usage** has a new view for all operators, also without a proxy: remaining quota,
  accounts by provider, reset windows, a pin, **Test now** on an account at its limit and a new menu bar item.
  A session that waits shows a notice above the transcript with **Continue with another agent…** and **Don't continue**. The session list, the board and
  subagent rows show the wait with its time. The transcript records the end of the wait and a message that was not sent.
  On web and mobile, a turn with `stop_cause: "quota_wait"` shows no stop sentence and folds as plain work. The fold of a turn that CompozyOS stops for another cause reads "Stopped after 7s", not "You stopped after 7s".
  When the stop for quota fails, the web status row of the session reads "couldn't stop the turn to wait for quota". The mobile session menu, the session details and the screen reader label of a list row name the quota wait. The visible list row shows only the waiting icon. The phone has no notice, countdown or **Don't continue**. New `agents/provider-proxy.mdx`, and updated `provider-usage.mdx` and `providers.mdx`, in both locales.
- **Skill.** `references/native-tools*.md`, `runtime-operations*.md` and the new `configuration-providers.md` cover the state, the wait, and what an agent must not do.
  `configuration-providers.md` takes the provider sections of `configuration.md`, which was at its size limit.
- **QA.** New [walk with the real server](../qa/scenarios/RT-provider-proxy.md), not verified, for the operator only. Updated [Usage](../qa/scenarios/APP-provider-usage-tray.md),
  [surfaces](../qa/scenarios/ET-provider-usage-surfaces.md) and [provider errors](../qa/scenarios/RT-provider-error-handoff.md).
- **Glossary.** [Provider proxy](glossary.md#provider-proxy), [Pool](glossary.md#pool) and [Waiting for quota](glossary.md#waiting-for-quota).

## Agent messages beside the conversation (spec `agent-messages`) — 2026-12-30

- **Behavior.** A mark replaces consecutive agent messages in a session window. Its number opens the messages drawer at the first message.
  A face selects the first message for that session at the mark. The drawer follows transcript order.
  The opening message keeps its card. Operator requests and this session's text stay visible. Transcripts without a drawer keep their cards.
- **Native tools.** On the same computer, the provider header gives the recipient a message ID when it can use `in_reply_to`.
  The `compozy__session_prompt` description explains where to find it. An explicit answer leaves the automatic reply watch active.
  Agents read history with `compozy__session_history` or `compozy session history` and receipts with `compozy__session_messages`.
- **History and events.** A `session_reply` wake can include `synthetic.reply_interim` and `synthetic.reply_watch_ids`.
  An interim reply leaves one watch open. For a local reply, `wake_event_id` identifies that watch.
  A local reply lists the watch IDs only when it answers several requests.
  A remote reply lists one stable watch ID in `reply_watch_ids`. Its `wake_event_id` identifies one revision of the reply.
  CLI verbs, HTTP and UDS routes, DTOs, OpenAPI and generated clients stay unchanged.
- **Hooks and extensions.** No changes to hooks, manifests, the Host API, Go or TypeScript SDKs, session panels or MCP.
  Automated extension messages keep their cards.
- **Isolation.** The Web app reads only the loaded transcript of the current session.
  The daemon still verifies the original sender and recipient for a text reply across workspaces. The header grants no new access.
- **Config and state.** No new key, table or column. The limits remain fixed at six faces, four dots per face and ten minutes of context.
- **Compatibility (SD-013).** Older versions ignore the optional fields. Earlier transcripts need no migration.
  The daemon does not rewrite messages or infer missing links. No removal, shim or removal release applies.
- **Web and mobile.** The transcript and drawer share one index. Hidden rows take no space. The transcript retains loaded pages while the drawer is open.
  Check scroll position during live updates and older history loads. Only one drawer can open per window.
  Find and global search can open a message. "See the talk" opens the message that started a question's turn.
  Narrow Web windows use an overlay. The native mobile transcript stays unchanged.
- **Skill and docs.** The official CompozyOS skill covers the header and `in_reply_to`.
  Both site languages cover replies, marks and the drawer in [Session Orchestration](../../packages/site/content/docs/sessions/orchestration.mdx).
  See [Session Message Terms](../../COPY.md#session-message-terms) and the [glossary](glossary.md#session-message).
- **QA.** [Web messages](../qa/scenarios/ET-web-session-message-card.md), [origin](../qa/scenarios/RT-session-message-origin.md),
  [replies](../qa/scenarios/RT-session-message-reply.md) and [reload](../qa/scenarios/RT-session-message-reload.md).

## One place for each team on the sessions map — 2026-12-30

- **Behavior.** On Web, a leader and the sessions below it take one place, with counts by state. A child that asks stands beside its leader.
  Up to three children stand there when some failed. A press on the team opens its room. Escape returns.
  Two or more live children of a leader on another computer, or of one that the map does not have, take one place too.
  Work without a live state keeps its place for 10 minutes. Then two or more quiet teams on one computer fold into one group.
  Two or more always-on agents at rest fold into another group. This applies to Offices, City and Islands.
- **State.** The room of a window lives in the page, like the camera. No saved layout, preference, SQLite or `config.toml` change.
- **Public surfaces.** No change to native tools, CLI, HTTP, UDS, SDKs, hooks or extensions. The map reads the same session catalog.
- **Isolation.** The filters, profile and workspace of the window select the sessions before the map groups them.
- **Skill and docs.** The official skill does not describe the map. Both site locales and `docs/qa/scenarios/ET-web-sessions-map.md` cover the change.
  CI owns automated evidence. No manual walk for this change.

## Always-on autonomy (spec `always-on-autonomy`, #2652) — 2026-12-29

- **Behavior.** New always-on agents start at Auto-review. Existing agents keep their level. Independent work continues while an action waits.
  Web and chat start new schedules in Act mode. Check-ins retain their separate permissions and read audit.
- **Native tools.** List or cancel eligible requests, manage follow-ups, inspect automatic decisions and proposal kinds, and reconcile uncertain operations.
  A hosted call can return `awaiting_approval`. The agent cannot approve its own action. A main agent retains its bounded child decision path.
- **API and SDKs.** HTTP and UDS share handlers for approvals, operations, follow-ups, decisions, content, budgets, memory and settings.
  CLI, Go and TypeScript clients use the same contracts. Extension and MCP tools can declare editable fields, payments and an idempotency key.
- **Hooks.** Observe reviews, holds, execution, follow-up changes, suspicious content, delivery checks and uncertain outcomes.
  Existing permission and tool hooks retain their refusal rights.
- **Isolation.** Bind each action to the instance, session, profile and workspace. Validate the current policy before execution.
  Memory keeps its profile and agent origin. Extraction queues persist references and maintain separate cursors for each instance and extractor.
- **Config and state.** The review and background roles, inspection rules, reminders, quiet hours and agent limits apply live.
  Open approvals retain their expiry. Global migration 00283 and search migration 00005 preserve prior state. Older binaries refuse the upgraded databases.
- **Compatibility (SD-013).** Through the transition, omitted schedule modes select Check and older triage responses still decode.
  Both paths warn and have a removal target of v0.10.0 in `internal/retired/shims.go`.
- **Web and mobile.** The dock and paired phones accept one decision, including permitted edits. The companion groups pending items and shows outcomes.
  Agent settings include follow-ups, memory and limits. Full access keeps its existing precedence.
- **Skill and docs.** The official CompozyOS skill and both site locales cover actions, recovery, schedules, memory and settings.
  See [release notes](../../.release-notes/always-on-autonomy.md) and [the day-away scenario](../qa/scenarios/RT-always-on-day-away.md).

## Agent reach and the sessions map (spec `agent-reach`, #2611) — 2026-12-28

- **Behavior.** Full access now permits reads and changes across projects, profiles, All projects and linked, enabled computers.
  Intermediate levels ask at the source for each new destination. Deny all stays local to the starting scope.
  Explicit wider access bypasses that question even at Deny all. Check-ins cannot change work elsewhere.
- **Isolation.** The destination key includes the workspace and profile, aggregate or computer.
  A session decision covers that place. Explicit folder limits block computers and aggregates. Generated folders impose no such limit.
  Creator limits, device scopes, tool policy and operator-only operations still apply. Remote creation records `started_by` without a stop cascade.
- **Native tools.** `compozy__session_messages` lists received message, answer and file receipts without text.
  Session wait, clarification answers, continue, fork and instance tools accept `computer`.
  Remote terminal exec, open and list require `workspace`. Session and terminal monitors stay on the source.
  An offline target gives unknown state. A reply watch works over a one-way link.
  The source redacts secrets in remote tool results and remote terminal monitor output before an agent receives them.
- **HTTP, UDS and SDKs.** Add `GET /api/sessions/messages`, `compozy session messages` and catalog event `session.message`.
  The receiver scope selects receipts. An unreadable sender has only `hidden: true`.
  OpenAPI and the Go and TypeScript clients include the new fields and routes.
  Device routes exchange reach capabilities and poll, find and acknowledge replies.
- **Hooks and extensions.** No new hook or extension method. A spawn hook that narrows folders creates an explicit limit.
  The source handles tool approval. The destination recognizes `approved_on_source`.
  Extension tool dispatch identifies a remote session with its sender key and the `agent_session` actor kind.
- **Config and state.** No new `config.toml` key. AGENT.md accepts character heads and an optional body for always-on agents.
  Global migration 00282 preserves sender keys and watches, records folder intent, creators, computer models, remote monitors, replies and receipts.
  Workspace migration 00012 adds the caller computer to terminal commands. Older binaries refuse the upgraded databases.
  The saved-state decoder handles earlier policies without `workspace_paths_mode`.
- **Compatibility (SD-013).** Without `agent_reach/1`, supported reads remain available. The source refuses writes with `computer_update_required`.
  An old source without caller identity can appear as the operator. Session link and unlink remain local.
  A managed `session prompt --computer` uses its own session. A local prompt without `--from-session` kept operator identity with a warning
  through v0.8.22. From v0.8.23, it uses the calling session. Use `--from-session none` to send as the operator.
- **Web and mobile.** Web adds the upgrade notice, destination questions, computer models, sender and creator details, and Map beside List and Kanban.
  Offices, City and Islands share one style preference across windows. The editor selects heads and always-on bodies.
  Mobile shows character heads and destination questions. The map and body chooser belong to Web.
- **Skill and docs.** `skills/compozy/references/agent-reach.md` covers destinations, levels, receipts, replies, terminal commands and monitors.
  Both site locales cover the changed behavior. See `.release-notes/agent-reach.md` and `docs/qa/scenarios/ET-web-sessions-map.md`.
  CI owns automated evidence. No manual walk for this change.

## ACP scheduling, schema 1.39.1 and daemon performance — 2026-12-29

- **Native tools.** A queued `compozy__subagent_delegate` can return before child creation. The delegation ID remains stable. Terminal starts can wait under CPU pressure.
- **Extension and configuration.** Hosted tools retain the same authorization, hooks and UDS service. The wrapper flag is optional. The live key `tools.hosted_mcp.schema_max_bytes` controls listed schemas. Calls still use full validation.
- **Isolation.** Recheck the parent, runtime generation, workspace, profile, worktree and permission ceiling at admission. Revoke each hosted binding separately.
- **Data and public contracts.** Existing SQLite rows remain readable. Add scoped session rows and tool detail reads over HTTP and UDS. Inline details remain the default. Extend doctor evidence and tool information.
- **Web and documentation.** The app reconciles visible rows and requests large tool results on demand. Both site locales and the official skill describe the behavior and settings.
- **QA.** Cover hosted MCP, adapter startup, delegation, terminal limits, checkpoint recovery, worktrees, host pressure, ACP bursts and usage. Exercise list, board, transcript, search, memory and process journeys. See [ACP performance](../performance/acp-harness.md) and [daemon performance](../performance/daemon-performance.md).

## Spec delivery through Swarm (spec `spec-cycle-on-swarm`) — 2026-12-28

- **Delivery.** The spec conductor leads one Swarm. Each ready slice has a separate checkout. Reviewers share integration. Git trailers identify integrated slices after interruption.
- **Compatibility.** Remove the experimental Spec Cycle panel, `ext__spec_cycle__attach` and `ext__spec_cycle__panel_read` under SD-013. Keep overview rendering and generic session panels.
- **User state.** Ignore a saved selection for the removed panel. Preserve sessions. A new Swarm lead can replace its own obsolete binding on first use.
- **Isolation.** Swarm migration 25 adds an optional landing ID. Existing runs keep the lead checkout. Only a ready checkout in the same workspace and profile qualifies.
- **Host API.** Extend `worktrees/get`, `sessions/children/create` and `worktrees/remove` and both SDKs. Landing grants no removal rights. The Go SDK marks cancellations before dispatch. No new native tool, hook or config key.
- **Runtime.** Record the turn end during an escalated stop. Swarm migration 26 stores the pending caller until the host confirms the stop. If different roles can share one host stop, leave the caller unknown. Suppress duplicate notices for a stop sequence. Use a schema 26 binary for recovery after either migration.
- **Web and docs.** Use the Swarm panel. Update both site locales, the official skill, extension instructions and the conductor, Swarm and child session scenarios.

## 1Password credential approval (spec `onepassword`) — 2026-12-26

- **Behavior.** An agent asks for a password or a one-time code from 1Password. The operator approves on a confirmed phone, desktop app or
  browser after the system check of that device. Open requests stay above the composer. The daemon gives the value to one command or one detected
  hidden prompt, and removes it from the terminal output. No call without a device proof can approve. An approval is for one use, or for up to 8
  hours of one session. The approved process can still disclose the value.
- **Rewind.** The existing `has_open_decision` field includes pending password requests. The web preview warns about cancellation and loss of password access
  even between turns.
- **User state (L-040).** Global `00278` is additive: seven `credential_*` tables, two triggers and `sessions.pending_credential_count`. It rebuilds the
  attention index and the four navigator indexes with equal results for existing rows. New Vault namespace `vault:credentials/`. No user data is
  deleted. An older binary refuses the upgraded global database.
- **Public surfaces, additive.** `/api/credentials/*` and the session route for requests, over HTTP and UDS. `compozy credential`. New optional
  inputs on `terminal exec`, `terminal respond`, the exec route and the input answer route. Doctor probe `runtime.credentials`. OpenAPI and both SDK
  clients carry the routes. App tokens are refused.
- **Compatibility (SD-013).** No removal and no changed meaning. A phone shows the feature only for a computer with `mobile_credentials.v1`. For an older
  computer, it shows one disabled row in Settings. The web app, the desktop app and the CLI use it only with `credentials.v1`.
- **Desktop release.** The build embeds a provisioning profile and a keychain access group when the release supplies the profile. This release
  supplies none, so the Mac app starts and cannot hold an approval key. The bundle ID does not change.
- **Native tools.** New: `compozy__credential_list`, `_request`, `_status` and `_cancel`. `compozy__terminal_exec` takes `credentials` and
  `compozy__terminal_write` takes `credential`. No tool approves, connects 1Password or revokes access.
- **Extensibility, hooks and config.** Hooks `credential.requested`, `credential.decided` and `credential.used` observe only. When a session ends, CompozyOS sends
  one `credential.decided` event per request it closes, without a wake. New table `[credentials]` with `request_ttl` and `max_grant`, user scope only. A change applies
  live. No extension Host API.
- **Isolation.** A connection belongs to a profile. A request and its access belong to one session on one computer. Approval devices belong to the
  computer. The token resolves only in the credential service. Session environments, hooks, MCP servers and extensions cannot read the namespace.
- **Web, phone and docs.** Both locales: Vault → 1Password, the request above the composer, device setup, the phone card, row and setup, the guide
  `guides/approve-1password-passwords` and the reference pages. The official skill adds `credentials.md` and updates `SKILL.md`, `terminal.md`,
  `computers.md`, `configuration.md` and `runtime-operations-session-prompts.md`.
- **QA.** New: `ET-credential-approval-phone`, `ET-credential-approval-mac`, `ET-credential-delivery-terminal` and `ET-credential-setup-1password`. Changed:
  `ET-mobile-needs-you-answers`, `ET-mobile-operation-boundary`, `ET-mobile-push-notifications`, `ET-terminal-redaction-boundaries`,
  `ET-web-session-permission-dock`, `ET-web-vault-opendesign-listing`, `RT-conversation-rewind`, `RT-session-attention-catalog` and
  `RT-web-attention-bell-jump`. No walk has run with a real vault, phone, Touch ID or Windows Hello.

## Browser window selection and close behavior — 2026-12-26

- **Web.** Select a page in All Projects in the current window. Reuse an existing owner window when available.
  Reserve local desktop pages before the app requests a guest. Keep explicit splits.
- **Latency.** Preload the Start list for its actual owner. Refresh only the affected Browser lists after a page opens.
  The daemon reuses the validated layout only for an identical stored value. It still checks the revision on every write.
  Reconciliation copies changed collections. A layout update counts workspace keys only when it inserts a new key.
  The desktop and headless drivers now accept the same event burst. An overflow still stops a page before it can lose a required event.
- **User data.** Close personal pages only after the last window for that Browser closes. Preserve pinned, shared and session pages.
  Keep the existing leave prompt, tab identity, recovery policy and workspace, profile and computer boundaries.
- **HTTP and SDKs.** The operator tab list advertises optional `window_close` support. The optional close parameter requires the tab lifetime.
  The daemon checks the current protection again before it closes the page. Clients keep pages on computers without this support.
  The daemon refuses new monitors and agent activity after it grants native close permission.
  A window waits for each native prompt or acknowledgment before closing another page.
  A lost response stops the sequence. The daemon keeps the guard until a prompt, an acknowledgment or the end of the page.
  A desktop guest without dialog support keeps the document. A journal failure preserves the close result and returns a warning.
  The native close waits for the caller or the desktop. The cleanup deadline applies after acknowledgment.
  Reopen tracks the prompt even when a window restore starts first.
  After a failed restore, the shortcut retries the same page ID and lifetime in the prompt window after Stay or Leave.
  A successful close through Retry updates the original window's recovery target.
  Only the window ID reserved for this prompt allows Leave to close other pages after a conflict.
  A new view of the same Browser stops further automatic closes even if that view closes before the next response.
  A guarded close returns `closed: false` without a tab if another client already closed the page.
  Reopen keeps the page ID and lifetime if the Window Manager refuses the command or restores another window.
  If another client restores the original window first, Retry uses it without a second window command.
  The shortcut retries a failed page request without consuming another window from history.
  After a lost Reopen reply, Retry reads the matching catalog page again before it selects a tab.
  If the tab moves to the next batch, Retry follows the new cursor. It checks the ID, lifetime and Browser home.
  Older computers without lifetime support restore only the layout. The latest closed page can belong to another client.
  The operator can select the saved page under **All tabs** > **Recently closed**.
  After a lost Leave reply, closed history can confirm the page for Reopen. Other pages stay open.
  A journal warning after a committed close appears in the operator's language without a retry action.
  Reopen accepts an optional `life` parameter. It identifies the tab lifetime immediately before the close.
  The OpenAPI document and the Go and TypeScript SDKs include the new fields. Explicit page closes keep their previous behavior.
- **Native tools, hooks, extensions and config.** Existing open, close, wake and window commands keep their behavior.
  The official skill already tells agents to respect operator closes. No agent instruction changes.
- **Docs and QA.** Both Browser guides explain the behavior. The close and restore scenarios cover the new paths.

## Performance observability (PR #2589) — 2026-12-26

- **Behavior.** The daemon logs slow SQLite statements and slow requests with a time limit from the config. A log line shows the masked statement
  shape and never a value. Background CPU, heap and trace captures can start on their own when the CPU stays high. Session checkpoints no longer
  read each clean Git LFS file again on each turn, so large checkouts can complete a checkpoint inside the time limit.
- **Checkpoint coverage.** A checkpoint leaves out clean LFS files above a budget of 256 MiB. A restore stops with `skipped_path_conflict` when one
  of those files changed. It never overwrites the file. `compozy doctor` reports `runtime.checkpoints` when most recent attempts fail.
- **Public surfaces, additive.** New CLI commands: `compozy daemon storage`, `compozy daemon profile list` and
  `compozy daemon profile trace|goroutineleak`. `POST /api/client-performance` (`recordClientPerformance`) accepts batches from the local Web app
  and desktop. It is HTTP only, needs the signed-in account and rejects app tokens. OpenAPI and the generated clients carry it.
- **Config, additive and global only.** `[observability.slow]` has a default of 1 second. `[observability.capture]` and
  `[observability.pyroscope]` are off by default. All three need a daemon restart. The Pyroscope address must be a loopback address.
  Agents cannot write these keys with the native config tools.
- **User state.** No SQLite migration and no change to existing rows. Automatic captures use `$COMPOZY_HOME/captures` with mode 0600, a file limit
  and a size limit.
- **Privacy and isolation.** Metrics and the profiles that leave the daemon carry fixed labels only. Client samples carry route templates, not URLs,
  titles or paths. Local profiles and traces stay on the machine and can contain session IDs and source paths.
- **Native tools, hooks and extensions.** No tool ID, hook event, manifest or SDK behavior changes.
- **Web, skill and docs.** The Web app and the desktop send samples and add no screen. The guides change in English and Brazilian Portuguese with
  the official skill. The local Grafana stack gains panels and Pyroscope.
- **CI.** The search p95 limit of 100 ms fails the job again. Pull requests measure only the packages that they change, and a daily run on `main`
  measures all of them.
- **QA.** `OBS-otel-export`, `RT-compozy-global-database` and `RT-conversation-rewind` have the new steps.

## Catalog, extensions and operator workflows (PR #2575) — 2026-12-25

- **Native tools and CLI.** An agent can remove an MCP server by name. A saved reference and its Vault credentials have separate lifetimes.
  The CLI now records the calling session for `session new` inside a managed session. Use `--from-session none` to select the operator.
  Outside a managed session, the operator remains the default. Version 0.8.19 provided the transition notice.
- **Extensions and config.** Keep the selected Git release asset for updates. Distinguish daemon environment values from extension bindings.
  Existing catalog versions keep their original archive bytes. The new versions reach installed clients through the normal catalog refresh after merge.
- **User data and isolation.** A server change applies to the selected agent. Swarm recovery holds the repository lock.
  The update preserves Vault entries, existing checkout contents and saved GitHub facts during a failed read.
- **Public surfaces.** Clients can read a pull request lookup cause. Older computers keep the previous attachment controls.
  No hook event, native tool ID or existing catalog field changes its meaning.
  Session links keep the project origin and PR number. The picker and native tools reject a different base.
  A branch lookup can still use a confirmed parent. Its results cannot replace a saved PR from the fork.
  The picker accepts both URLs after a GitHub rename. A successful origin lookup stores its verified rename with the PR facts.
  SQLite keeps the optional origin observation beside the branch status. Historical branch rows keep their original meaning.
  A numbered link can reuse an older observation only when the project, URL and PR number agree.
  Cases applies the same identity check to origin updates, backfill and repair. The observation and case write share a transaction.
  Failed refreshes preserve the last origin observation across capability expiry and restarts. They cannot make a PR ready to merge.
  Worktree exit pauses on another branch. The plan reports an unavailable parent comparison until the selected ref resolves to a commit.
- **Web, skill and documentation.** Align the agent editor, Marketplace, official skill, guides and references in English and Brazilian Portuguese.
  The QA records distinguish implementation evidence from a completed scenario. CI covers the catalog, provider fixtures, commands and Browser flows.

## Production readiness sweep (PR #2560) — 2026-12-25

- **Behavior.** One damaged session, project, agent file, Loop, attachment or remote access setting no longer stops the daemon start. The start
  holds the item back, and `compozy doctor` names it. Terminal limits refuse new terminals and no longer stop a command that runs. Git and forge
  commands have separate time limits. A failed provider turn is a failure in each surface. New worktrees start from the current default branch of
  the remote.
- **User state (L-040).** Global `00273` adds `automation_jobs.failure_limit` with 0, so an existing job never pauses. A new dynamic job gets 5.
  Cloud `00017` is additive. The loader changes a stored `limits.max_concurrent_agents = 20` into a comment one time, because no release applied it.
  No user data is deleted. An older binary refuses the upgraded global database.
- **Public surfaces, additive.** `listSessionAgentChoices`, `readSessionTranscriptImage` and `readGlobalSessionTranscriptImage` are new operations.
  Transcript entries name an image instead of its bytes. New config key: `mcp.tool_call_timeout` (5 minutes). New CLI flag:
  `compozy session new --from-session`. The operator remained the default creator in v0.8.19. The next release records the managed caller by default.
- **Compatibility (SD-013).** An unknown subcommand or an extra argument ends with exit code 2, and a request without an answer in time with 69.
  With `-o json`, errors are JSON objects. Delete commands ask for confirmation in an interactive terminal. `daemon.reload_timeouts`,
  `observability.transcripts` and `session.limits.timeout` have no effect, still load, and leave in v0.10.0.
- **Native tools.** No ID or input is removed. `compozy__terminal_write` asks for approval at `approve-reads`. New errors:
  `browser_page_crashed`, `remote_tunnel_limit`, `ssh_install_busy` and `attachment_not_found`.
- **Extensibility, hooks and config.** Hooks of a profile and of the User scope now run. A skill in a profile folder needs the same hook consent as
  one in the User scope. A config change restarts only the extension that it affects. Manifests and SDKs do not change.
- **Isolation.** Reads, writes and caches keep the profile, workspace and owner checks. Loops and Goals in the User scope use the same checks. A command
  in the shell of a managed session never runs above the permission mode of that session.
- **Web and docs.** English and Brazilian Portuguese change together in the web app, the phone app, the desktop app, the CLI, the site and the docs. CI now
  rejects a daemon error code without a sentence in one of the languages. The official skill splits its manuals by topic.
- **Terminal exit compatibility (PR #2574).** HTTP and UDS omit cleanup flags unless the client requests `include_cleanup=true`.
  This also applies to both catalog streams. The CLI and Web request these details without changing the request body.
  The Go and TypeScript clients expose the optional parameter. The official skill and both terminal guides describe mixed versions.
  Native tools use the domain result directly. Workspace scope, user state, hooks, extensions and config stay unchanged.
- **QA.** The changed scenarios are in `docs/qa/scenarios/`. A step that needs a real device, a signed build or a provider account is marked as not walked.

## Swarm panel: result, four tabs and member view — 2026-12-23

- **Behavior.** The Swarm panel has four tabs: Overview, Activity, Conversation and Team. Overview tells if the operator must act and, after the
  end, shows the result. Activity replays the run in five views. A member opens in a view inside the panel. The row of a lead in the session
  list shows the outcome and the open left items. `status` counts a task as finished only when the member reported it, so the number of an old
  swarm can go down.
- **Public surfaces.** `GET .../sessions/{session_id}/trace` on HTTP and UDS, `compozy session trace` and `compozy__session_trace` read turns and
  tool calls. The panel read takes `part` and `cursor` (`--part`, `--cursor`). The session catalog returns `outcome` and `left` of a lead. OpenAPI and both
  SDK clients carry them.
- **Native tools.** `ext__swarm__finish` takes `outcome`, `result`, `links`, `proof` and `left`. `post` takes `headline`, `reply_to` and the kinds
  `question`, `decision` and `handoff`. `done` takes `headline`, and `read` takes `highlights`. `plan` groups take `kind`. `status` returns `result`.
  New: `ext__swarm__mark_handled`, for the operator only. An agent call returns `tool_denied`.
- **Compatibility (SD-013).** All inputs are additive, and the old inputs keep their behavior. `tab: "progress"` of `ext__swarm__panel_read` returns its full
  content with a warning in v0.9.0. v0.10.0 removes the value and `panel_progress.go`. An older Web client draws the same tree with the base blocks.
- **User state (L-040).** Swarm migrations 18 to 21, global `00268` and session `00018` are additive. Swarm migration 22 drops two tables of derived activity
  counts. Their source rows in `turn_spans` and `messages` stay, so no user data is lost. An older binary refuses the upgraded Swarm store. The Web maps a stored panel tab `progress` to `overview`.
- **Extensibility, hooks and config.** The panel contract gets `presentation`, block `role`, `part`, `next`, `deferred` and `warnings` in Go and TypeScript. The
  `Parts`/`parts` handler answers a part. `sessions/annotate` accepts `outcome` and `left`. Tools can declare `operator` visibility. No new hook or config key.
- **Isolation.** The trace and each part use the profile, workspace and owner checks of the session read and of the panel. A part of a swarm that the
  session does not own returns `swarm_not_found`. The Web keys both caches by workspace, profile and session.
- **Web and docs.** Both locales update Swarm, Session Panels, the manifest page, the control plane page and the CLI reference. The official skill
  updates `swarm.md`, `session-panels.md` and `extension-authoring.md`. The lead and member instructions teach the new fields.
- **QA.** `ET-swarm` gets new steps 8–13 and 15, a result section and a schema 17 upgrade. `ET-session-panels` gets a team section. `ET-swarm-spend` and
  `ET-web-session-sidebar-threads` change. `ET-spec-cycle-panel` is not affected: it keeps the standard blocks. No new step is walked.

## Browser quality (PR #2511) — 2026-12-23

- **Behavior.** Chromium renders streamed pages at density 2 and sends its own pictures. A screenshot is only a fallback. Only a viewer that
  waits 150 ms for credit gets smaller pictures. Actions and input continue at the document commit, and a new address replaces a pending one.
  The page stays visible during a load. Control and load state are in the toolbar. After a commit on a streamed page, pictures and page input
  wait for the first paint of the new document. A title or address change without a new document no longer stops them. **Back** after a blocked
  link returns to the page that had the link.
- **Public surfaces, additive.** `TabSnapshot` gets `stream` (single reads of a streamed tab with a viewer), `waiting_for_server` and
  `load_error.certificate`. `act` returns `warning` and `leave`. Log entries get `source`, `line`, `column` and `stack`. `browser_stale_ref`
  gets `cause: "target_covered"` and `cover`. `browser_operator_typing` is a new error code. A main document that a rule or hook blocks reports
  `net::ERR_BLOCKED_BY_CLIENT` in `load_error`. OpenAPI and the SDKs carry the new shapes.
- **New operation.** `browserTrustCertificate`, `POST /api/workspaces/{workspace_id}/browsers/{tab_id}/certificate-trust`, over HTTP and UDS.
  The CLI verb is `compozy browser trust-certificate <tab-id> --challenge`. Only the operator can use it. A changed page or certificate
  returns `browser_control_lost`. `act` accepts `dialog.username` and `dialog.password` over HTTP and UDS, for the operator only.
- **CLI output.** `compozy browser get` adds a `Stream` line and a `Waiting` line to its human output, in both CLI locales.
  JSON output returns the same fields as HTTP.
- **Stream wire.** `client_features` lets a client declare `wide_window` (16 pictures in flight, 6 without it) and `page_info`. A client can
  acknowledge a picture on arrival or after the paint. The daemon also offers `key_details` (`repeat`, `location`, `keypad` and `platform` of a
  key) and `pointer_left` (`left` of a pointer move). All are optional, and an older client keeps its present input.
- **Config.** User config only: `browser.stream_max_fps` (30, 1–60, at once) and `browser.render_density` (2, `1` or `2`, at the next
  Chromium start). Agents can set both with the config tools. The default of `browser.remote.max_fps` goes from 15 to 30. A fixed limit of
  12 hid the old default, so a default remote viewer goes from 12 to 30 pictures each second. An explicit value stays and now takes effect.
  `browser.remote.max_fps = 12` is the way back. `max_quality` and `max_width` do not change.
- **User state (SD-013, L-040).** Workspace migration `00011` rebuilds `browser_tabs` with `position_json` (default `{}`) and copies each row.
  Global migration `00266` adds `browser_certificate_trusts`. No user state is deleted. An older binary refuses the upgraded databases.
- **Compatibility and removal.** Internal delete targets have no shim. Public fallbacks:
  - `navigation` in place of `page_info` for a client without that feature: deprecated in v0.8.17, removed in v0.8.18. The daemon logs
    `browser.stream.legacy_client` one time for each connection. A client then still gets pictures and sends input.
  - A `press` key name outside the shared table: dispatched with `warning` in the release of this change, rejected in the next one.
  - An older desktop app or daemon lacks the relay capabilities below and keeps its present behavior. The certificate message
    box of the app for an older daemon goes away in v0.10.0. The other cases have no removal release.
- **Native tools.** No ID or input is removed. `compozy__browser_get`, `_logs`, `_act`, `_evaluate` and `_navigate` return more data. The
  `dialog` input of `_act` refuses unknown fields, so it cannot carry credentials. No tool trusts a certificate.
- **Extensibility and hooks.** `browser.pre_navigate` keeps its payload and order. The `browser.console_error` hook and the `console_error`
  monitor now also fire for uncaught exceptions, rejected promises and browser errors. Host API `browser/get` and `browser/logs` return the
  new fields. Its dialog type has no credentials. Apps cannot trust a certificate. Manifests, consent scopes, the bridge SDK, the
  marketplace and MCP sidecars do not change.
- **Isolation.** Saved positions stay in the workspace database of the tab. A certificate exception belongs to one CompozyOS profile, one
  browser profile, one origin, one fingerprint and one error code. Profile deletion and **Clear** delete it. An Incognito exception stays in
  memory. A streamed page can trust only a loopback origin, and its exceptions are in the global database. A page on **This computer** can trust
  each HTTPS origin, and its exceptions stay in the partition file of the browser profile. That exception also covers the resources of the
  same origin with the same certificate and error, as in Chrome. Before, only the main document used it. Incognito tabs save no position.
- **Page identity.** On both runtimes, the user agent has no `HeadlessChrome`, CompozyOS or Electron name. A streamed page reports the version of
  the Chromium binary that runs, also in its client hints. `navigator.webdriver` does not change.
- **Desktop.** A native page is on the document, above the desk. Page prompts, notices, the find bar, the agent layer, annotation marks and
  the load line are in layers above it that follow the window. An opaque failure or certificate card hides the page, which stays loaded.
  The narrow annotation panel stays below the page, as before.
  Reload acts on the guest only. Before, Chromium loaded the CompozyOS window again. After a POST, the app gets the address and sends no form.
  Each guest has a white canvas and its own zoom. Copy, full screen and pointer lock need page focus and a recent press
  of the operator, without a prompt. Escape in the page ends select mode. The app and the daemon negotiate new relay capabilities:
  - `input_lease`: an agent action waits for a two-second pause while the operator types in the app. It stops when the operator types again.
  - `page_dialogs` and `http_auth`: page dialogs and HTTP sign-in use the Browser prompt, not an Electron message box. After **Leave**, a
    navigation that the page started needs the action again (`repeat_action`). While DevTools is open, Electron still shows its own box.
    `prompt()` works again on a guest page, but not in an `about:blank` frame or in a dependent window.
  - `hook_workspaces`: the app asks the daemon for each resource only if a hook applies to the workspace of the tab. A protected port always
    needs a daemon decision. The relay runs at most 32 guard checks, and 8 for one tab.
  - `page_position`: the app restores the saved history of a page, and the daemon restores its scroll position.
  - `certificate_trust`: the certificate card of the page replaces the Electron message box. A dependent window, such as a sign-in pop-up, has
    no card and keeps the box. The app saves the exception only when the load after the decision fails on the same certificate.
- **Logs.** `browser.stream.closed`, `browser.stream.legacy_client`, `browser.density.unavailable`, `browser.server_wait.ended` and
  `browser.certificate.trusted`. None has a credential or a page address with a path.
- **CI.** `go-integration.yml` gets a stream report on Linux, macOS and Windows. The web E2E lane keeps the browser stream trace.
- **Web and docs.** The `browser` catalog has all new text in both locales, and three `desktop_dialog` messages are deleted. Both site locales
  update `browser/index`, `browser/automation` and `browser/settings`, and add `cli/browser/trust-certificate`. The official skill updates
  `browser.md` and `native-tools.md`. Release note: `.release-notes/browser-quality.md`.
- **QA.** `BR-browser-reconnect-remote-viewer`, `BR-browser-take-control`, `BR-browser-keyboard-shortcuts`, `BR-browser-wake-on-error`,
  `BR-browser-guard-navigation`, `BR-browser-use-page-files`, `BR-browser-restore-window`, `BR-browser-open-worktree-server`,
  `BR-browser-review-style-preview`, `BR-browser-switch-runtime`, `BR-browser-send-annotation` and `BR-browser-move-between-displays` have new
  or changed steps. No new step is walked.

## Session search: titles, messages, files and commands of every session — 2026-12-23

- **Behavior.** One search reads the titles and the messages of the sessions in scope, archived sessions and Later included. Filters are
  `from:`, `project:`, `agent:`, `before:`, `after:`, `is:`, `file:` and `cmd:`. The palette, its Sessions view and the session list use it. A
  result opens the session at the message with Find active.
- **Public surfaces, additive.** HTTP and UDS: `GET /api/sessions/search`, `GET /api/sessions/search/preview`, `GET /api/sessions/search/index`
  and `POST /api/sessions/search/index/rebuild`. The transcript search route gets `match=literal|words`. CLI: `session search --all`,
  `session search --match` and `session search-index status|rebuild`. OpenAPI and both SDK clients carry the routes.
  The two index routes and `search-index` are operator-only: an agent identity receives `403 agent_scope_denied`.
- **Changed match of an existing parameter.** `q` of `GET /api/sessions` and `session list --query` now need each word in any order, ignore
  accents, and also match a branch and a pull request number. Filter words are plain text there. The archive and Later defaults do not change.
- **User state (SD-013, L-040).** No migration of the global, telemetry or session databases. The new file `<global db>.search.db` has its own
  `search` stream, mode `0600`, and `-wal` and `-shm` companions. `<global db>.search.db.hidden.json` exists only while a removal waits for a
  repair and has session IDs only. Both are derived. A damaged or newer file is deleted and built again, so a downgrade loses no user data.
  The upgrade backup and a computer move do not copy them.
- **Stored text.** The index has finished messages, sender titles, file paths and commands of every session of the computer, side chats included.
  It has no tool output, tool input or reasoning. Delete, clear and rewind remove the text before they report success. `secure_delete` and a WAL
  scrub also remove it from the file.
- **Native tools.** New read tool `compozy__session_search_all` in `compozy__sessions`. It leaves out the calling session and its children by default.
  `compozy__session_search` gets `match`.
- **Events and logs.** `session.search.index_ready` (`sessions`, `failed`, `duration_ms`) and `session.search.index_reset` (`reason`). No event
  or log line has query text or message text.
- **Extensibility, hooks and config.** No new hook, permission, Host API method or config key. `compozy mcp serve` does not change.
- **Isolation.** The catalog gives the sessions that the caller can read before the text search runs. A filter value outside that scope is equal to a
  value that does not exist. Side chats and internal check sessions are not in the results. Message text stays on its computer.
- **Remote and phone.** The app asks each connected computer and joins the answers. An older computer answers with titles only. The mobile
  gate refuses the new routes. Pairing and grants do not change.
- **Web and docs.** Both app locales. The site gets `sessions/search`, and `sessions/control-plane`, `sessions/events`, `operations/database` and
  `configuration/file-locations` change in both locales. The official skill updates `SKILL.md`, `runtime-operations.md` and `native-tools.md`.
- **QA.** New `ET-session-search-all` and `RT-session-search-index`. `ET-palette-sessions-view-switch`, `ET-palette-nested-views`,
  `ET-palette-registry-driven-root` and `RT-session-archive-catalog` get new or changed steps. No new step is walked.

## Files app: live HTML, tabs, one file menu and Add to chat — 2026-12-23

- **Behavior.** Files keeps files in tabs with a history and a start view. The tree filter also finds files in folders that were never
  opened. The tree, the Git status and the open file refresh on focus and at the end of a turn. One menu serves the tree, the viewer and
  the Changes header. Add to chat fills a session composer and never sends. Files stays read-only.
- **HTML preview.** `POST .../files/previews` gives a capability URL for one HTML file. The daemon serves the page in an opaque origin
  (CSP `sandbox` without `allow-same-origin`), so its scripts have no access to the app, the API or a credential. The page loads assets from its
  root and data files from its own folder and below. `revision` moves when one of the first 256 files that it loaded changes.
- **Public surfaces.** New HTTP operations `createFilePreview`, `createWorktreeFilePreview` and `readFilePreview`. The raw-bytes routes get
  `?download=1`. OpenAPI and both SDK clients carry them. No CLI verb changes. UDS does not mount the preview routes.
- **Security headers.** The app CSP changes `frame-src` from `'none'` to `'self'`. Every response except a preview has
  `X-Frame-Options: DENY`. The preview token never reaches a log or a trace, and the read route drops cookies and `Authorization`.
- **Remote tunnel.** The remote boundary refuses both mint routes and the read route with `404 route_not_remote`. A remote computer
  and a hosted address keep the static preview without scripts.
- **Desktop.** Open in gets more editors, terminals and Default app. Default app refuses programs, scripts, installers and shortcuts, and asks
  for an unknown type. A desktop app from before this change shows its own shorter list. On macOS, an app counts as installed only when its
  real path is below `/System/Applications`, `/Applications` or `~/Applications`, so a bundle in a project is never listed or launched.
- **User state (SD-013, L-040).** No SQLite, `config.toml` or layout migration. Browser storage only: `compozy:files:v1:*` gets `roots` with the
  tabs and keeps `worktreeId` and `path`, so an older client still opens the last file. New keys are `compozy:files:tree:v1` and
  `compozy:files:viewer-wrap:v1`. `compozy:files:viewer-mode:v1` gets `htmlWidth`. Preview URLs are in daemon memory only.
- **Compatibility.** The HTTP change is additive. In the Files menus, **Copy relative path** replaces **Copy path**.
- **Native tools.** Not affected. No tool reads, lists or previews a file.
- **Extensibility, hooks and config.** No new hook, permission or key. App tokens cannot mint a preview. An extension panel is not a preview
  and does not change. A page that framed the CompozyOS app from another site was already refused by `frame-ancestors`.
- **Isolation.** The mint route uses the profile and workspace checks of the other file routes. A preview is confined to its root, refuses
  sensitive files, and ends when its workspace or worktree is removed or moved. A mention to a session outside the file's root becomes
  an absolute path in plain text. A drag between computers is refused.
- **Web and docs.** Both site locales update the Files pages, except the Review panel page. The official skill updates `SKILL.md`,
  `runtime-operations.md` and `app-sdk.md`.
- **QA.** `ET-files-app` gets steps 14–25, `ET-files-search` steps 15 and 16, and `APP-open-in-targets` steps 11–13.
  `ET-transcript-paths-files-app` and `APP-open-transcript-paths-in-editor` carry an impact note. No new step is walked.

## Import of Dia logins in the Browser (issue #2561) — 2026-12-25

- **Behavior.** The operator chooses Chrome or Dia as the source of a login import. With one browser installed, no choice appears. One
  CompozyOS profile still has one import, so a new source replaces the earlier one. The logins that came from the earlier source stay.
- **User state / SQLite (L-040).** No migration. `browser_login_imports.source` exists and has no list of values. An import and its records
  from Dia store the source profile as `dia/<profile>`. Chrome keeps the plain profile ID. An earlier version knows only Chrome and refuses
  a profile with a slash, so after a downgrade it pauses the sync with `source_missing`. The imported logins stay, and no account changes.
- **HTTP, UDS and CLI.** `source` is a new optional field of the import, source, site and sync requests. A request without it means Chrome. An
  unknown value is a validation error. The status gains `sources`, and its `source` can be `dia`. `compozy browser logins status` shows the browser. No route
  or code is new.
- **Desktop relay.** The optional capability `dia_files` is separate from `chrome_files`. An older app or daemon keeps its behavior.
  If the open app is too old for Dia, the import returns `browser_login_import_unprotected`, which asks for an update.
- **Native tools, hooks, extensions and config.** No change. `browser.cookie_import_enabled` applies to both browsers. The environment
  variable `COMPOZY_BROWSER_DIA_USER_DATA_DIR` is for tests only.
- **Permissions and isolation.** The rules of the Chrome import apply. **Allow sync** names the browser of its notice. If the
  import has a different browser by then, no prompt opens. macOS asks for `Dia Safe Storage` separately, and the answer is stored
  for each source. Logs, events, notices and Journal entries do not name the source profile.
- **Web.** The start card, the site list, the request card, Settings, notices and Journal labels use the name of the browser in English and
  Brazilian Portuguese. The group is now **Browser logins**.
- **Docs and skill.** The Browser pages in both languages, the glossary entry **Login import** and the official `browser.md` reference name
  both browsers. The page keeps its address.
- **QA.** `BR-browser-import-chrome-logins` gains **Choose the source browser** and steps for macOS. They are not walked. The prompt and the
  folder access of Dia need the operator and a signed build.
- **Profile list (issue #2582).** The Dia profiles have the order of `profile.profiles_order` in `Local State`, and a text says that Dia can
  show a different name. Dia keeps the names that it shows in an encrypted store, which CompozyOS does not read. Chrome does not change.
  No route, field, stored value, native tool, hook or config key changes.

## Import of Chrome logins in the Browser (`browser-login-import`, PR #2508) — 2026-12-23

- **Behavior.** On a Mac, the operator imports Chrome logins into **Default** and **Agents** from the start view, Settings or a sign-in
  request. **Keep in sync** copies later changes from Chrome every 30 seconds. **Remove imported logins** deletes them from each jar.
- **User state / SQLite (L-040).** Migration `00267` adds `browser_login_imports`, `browser_login_import_sites` and
  `browser_login_records`. No existing row changes. The keychain record key seals each record. `app_metadata` gains three
  `browser.login.*` keys. The deletion of a CompozyOS profile deletes its rows.
- **Desktop cookie store.** The signed macOS app encrypts a cookie at its next write. This change is one-way: an earlier app cannot read
  these cookies and can damage the store. The release note says so. The `macos_signing_check` input of the release workflow builds and signs
  the app without a publication.
- **Config.** `browser.cookie_import_enabled` is `true` by default. An explicit `false` stays, stops the sync and hides the import. Agents
  still cannot write it.
- **HTTP, UDS and CLI.** `/api/browser/logins*` and `compozy browser logins status|sync|remove` are new. An import starts only in a
  registered app window. A sign-in request gains `login_import` and `completed_by`. An attention notice gains `resource` and `action`.
- **Compatibility (SD-013).** `compozy browser profiles import`, `compozy browser profiles import-sources` and their routes stay for one
  release. They still parse the old fields, import nothing and name the replacement. **Delete them, their contract types and the shim in
  v0.10.0.** No shipped host could complete an import with them.
- **Native tools.** `compozy__browser_status` gains `login_import` with `supported` and `state`. `compozy__browser_request_login` keeps its
  outcomes. An import returns `completed`.
- **Permissions and isolation.** One import belongs to one CompozyOS profile. Projects and User share its jars. Agents read only the coarse
  state. Extensions and app tokens get `browser_operator_only`. Remote clients get `browser_login_import_local_only`. Only the local
  operator sees sites and Chrome profile names. Logs, errors, events, notices and Journal entries name none of them.
- **Accepted risk.** A process of the same macOS user is not an isolation boundary. The site page lists this limit and the others of ADR-005.
- **Hooks, extensions and SDKs.** No new hook, permission or extension method. The generated clients gain the new routes and fields.
- **Web.** The start card, the site list, the request card, the Settings row, the Journal labels and the notice text are new in English and
  Brazilian Portuguese. The consent wizard of the cookie import is gone.
- **Docs and skill.** The page `browser/chrome-logins` is new in both languages. The Browser and `desktop-release` pages, the glossary entry
  **Login import** and the official `browser.md` reference change. The anchor `#import-cookies-for-agents` is gone.
- **QA.** `BR-browser-import-chrome-logins` owns the new walk. `BR-browser-bind-import-consent` now covers the retired commands and routes.
  `BR-browser-resolve-login` and `BR-browser-isolate-accounts` get new sections. They are not walked. The macOS prompt needs the operator and
  a signed build.
- **Folder access (2026-12-24, ADR-006).** If macOS denies the Chrome folder to the daemon, the daemon asks the desktop app for the encrypted
  files. The relay gains the optional capability `chrome_files`. An older app or daemon keeps its behavior. No route, DTO, code, config key,
  hook or native tool changes. `browser_import_file_access` gets a new message, a retry and a link to System Settings. On macOS 27, the
  import and the sync need the open app.

## Phone app links and remote updates — 2026-12-22

- **Links.** A link from another app or a web page no longer opens a screen of the phone app. A link that launches the app shows the first
  screen, and a link to the open app changes nothing. The app still reads the sign-in callback, the Android notification link and the links of
  E2E builds. Navigation in the app and notification taps do not change. `openLink` opens only `http` and `https` URLs.
- **Remote updates (operator decision).** `updates.enabled` is `false` in every build variant, with no update URL and no channel. The app runs
  only the JavaScript of its build. No update was ever published. Each fix now needs a store build. A later version can turn updates on again,
  with a code signature of our own.
- **Compatibility (SD-013).** No release documented a link to a screen of the app, and no CompozyOS surface makes one. The app has no public
  store release yet. A test build from before this change keeps its old settings until a new native build replaces it.
- **Build.** `eas submit` gets the public App Store ID from `eas.json`. The `runtimeVersion` policy does not change.
- **User state (L-040), native tools, extensibility, hooks, config, skill and isolation.** Not affected.
- **Web and docs.** The web client and the site do not change. `mobile/README.md` lists the links and the update rule.
- **QA.** `ET-mobile-app-lock` gets step 10, and `ET-mobile-store-review` gets step 9. `ET-mobile-push-notifications` and
  `ET-mobile-sign-in-sign-out` name the steps to walk again. They are not walked.

## Smaller phone responses — 2026-12-22

- **Behavior.** A session list for a phone has an empty `available_commands` and an empty `lineage.permission_policy` in each row, and no
  `runtime.acp_caps`. The detail read of one session keeps `available_commands`. The app reads none of these fields from the list.
- **Compression.** Remote callers that send `Accept-Encoding: gzip` receive compressed event streams and eligible JSON responses.
  This applies to phones, hosted browsers and other computers through the bridge. Each stream event keeps its original payload.
  The phone bridge requests and decodes gzip in the native build.
- **Public surfaces.** No new field, route or query. Desktop, web, CLI, SDK and native tool reads return the same bytes as before.
- **Compatibility (SD-013).** The fields stay present with their documented types, except the optional `runtime.acp_caps`. An installed app
  asks for no encoding and gets plain bytes. A new app works with an older computer, which ignores the request header.
- **User state (L-040), native tools, extensibility, hooks, config and isolation.** Not affected.
- **Web and docs.** The web client and the site do not change. The official skill updates `computers.md`.
- **QA.** `ET-mobile-sessions-list` gets step 16. It is not walked.

## Tool images in phone reads — 2026-12-22

- **Behavior.** A phone gets no bytes of inline images in tool output. Each image block keeps its fields and its media type, and the bytes
  field is empty. The rule covers the transcript page, the turn history and the session stream (snapshot, delta and raw frames).
- **Public surfaces.** No new field, route or query. Desktop, local, CLI and native tool reads return the same bytes as before.
- **User state (SD-013, L-040).** None. Stored events and shared transcript entries do not change: the response copies before it edits.
- **Native tools, extensibility, hooks, config and isolation.** Not affected.
- **Web and docs.** The web client and the site do not change. The official skill updates `computers.md`.
- **QA.** `ET-mobile-transcript-prompt-stop` gets step 35. It is not walked.

## Phone request limits — 2026-12-22

- **Public surfaces.** A phone request that changes data accepts no query parameter, except those that its operation lists.
  `GET /api/workspaces/{workspace_id}` answers a phone with the workspace registration only. The payload keeps its shape, and the other fields stay absent.
  Desktops, browsers, CLI, UDS and SSH clients do not change.
- **Cloud.** The sign-in quotas count one IPv6 /64 network as one client. IPv4 does not change, and no stored row needs a migration.
- **Released apps (SD-013).** No released app build sends these query parameters or reads the workspace detail.
- **User state, native tools, hooks, extensions, config, skill, Web and docs.** No change.
- **Isolation.** A phone starts sessions in the default profile only.
- **QA.** No visible behavior changes. The gate, handler and cloud integration suites own the checks.

## CompozyOS mobile app (PR #2470) — 2026-12-22

- **Release order.** Deploy the production cloud first, then release the computer, then build the app. The push payload changed.
  An older cloud sends no device kind. The new computer then counts a desktop as a phone and refuses its new SSH and direct sessions.
  The app needs a new native build for Skia, localization, the notification extension and the permission texts.
- **User state (SD-013, L-040).** Cloud migration `00016_mobile.sql` is additive and lossless. It adds the Apple provider, phone device data,
  store purchases, push registrations, the push outbox and re-authentication codes. The daemon has no SQLite migration: the push emitter keeps no state.
- **Public surfaces.** Additive only. The cloud adds `/v1/mobile/*`, `/v1/devices/self/push`, `/v1/computers/{id}/notifications`,
  the store billing routes and the Apple callback. Account responses get new fields. Account deletion can return
  `fresh_auth_required` and `store_subscription_active`. The computer adds `POST /api/remote/push/test`, `GET /api/mobile/session-options`,
  `GET /api/mobile/runtime-options` and one interaction read. `GET /api/remote` gets `push`. Device lists get `kind`, `platform` and `model`.
  The CLI adds `compozy remote push test` and a push block in `compozy remote status`.
- **Cloud and computer wire.** The new `remoteproto` fields are optional, and released computers ignore them.
  The cloud gives no phone grant to a computer that did not report `mobile_gate.v1`.
- **Phone boundary.** `mobileOperationGate` limits a phone to the mobile operation set and its request fields. Terminal, file contents, settings,
  ACP options and label definitions stay refused. A phone manages only the default profile. A runtime change never raises the permission mode.
  Phones connect only through the hosted route. The computer access of a phone ends with its cloud session.
- **Push and account deletion.** The cloud checks push access again before each send. A test push can return `access_unconfirmed`.
  Account deletion retries an unreadable Apple credential for 24 hours.
- **Native tools.** `compozy__remote_push_test` is new and open world. `compozy__remote_status` gets `push`. A phone cannot call native tools.
- **Extensibility, hooks and config.** The events `remote.push.sent` and `remote.push.failed` are new. `[remote.push]` adds `enabled` (true)
  and `preview` (`full`). An older release refuses a `config.toml` that contains this section. The extension SDK, MCP serve and the marketplace do not change.
- **Isolation.** A phone creates a session only in a registered workspace. An alert carries its workspace ID only for routing.
  The computer seals the alert text for one phone. No new path exists between accounts or workspaces.
- **Web and packages.** Session logic and identity colors move from `web/` and `packages/ui` to `packages/client-core`, without aliases.
  Sign-in adds "Continue with Apple". Settings adds the phone app line. `mobile/` and `packages/client-core` are new workspaces.
- **Skill and docs.** The official skill updates `computers.md`. Both site locales add the phone app guide and update the remote guides.
- **QA.** `J-operate-from-phone` and 15 `ET-mobile-*` scenarios are new. They are not walked, because they need store and push credentials.

## Managed ACP adapters (#2408) — 2026-12-21

- **User state (SD-013, L-040).** No SQLite migration. `$COMPOZY_HOME/tools/acp` is new and can be rebuilt.
  A home without it installs the baseline at the first start. An older release ignores the directory.
- **Public surfaces.** Additive only. Provider reads have an optional `adapter`. HTTP and UDS add
  `POST /api/providers/{provider_id}/adapter/{check|update|rollback}` and `/api/settings/provider-adapters`.
  The CLI adds `compozy provider adapter status|check|update|rollback`.
- **Native tools.** `compozy__provider_adapter_status` reads. `compozy__provider_adapter_manage` is mutating and open world.
  Both are in the toolset `compozy__provider_adapters`.
- **Extensibility, hooks and config.** `provider_adapters.auto_update` is global and live. Hooks and extension permissions do not change.
  Custom commands keep their bytes, environment, and `npx` behavior.
- **Isolation.** The install is shared by all profiles and workspaces of one home. It has no credential, project path, or account data.
  The adapter process keeps the environment, home, and working directory of its session.
- **Web and docs.** Settings → Providers shows the adapter and the switch. Both site locales, the CLI reference, and the official skill
  (`native-tools.md`, `configuration-providers.md`, `runtime-operations.md`) describe the behavior.
- **QA.** `RT-managed-acp-adapters` is new. `RT-acp-adapter-cold-start` now covers custom `npx` commands and the fallback.

## Hosted MCP split and exposure modes

The `hosted-mcp-split` spec owns this entry. S1 covers catalog mode for Codex and agy.

- **Native tools.** `compozy__tool_call` calls one permitted tool by canonical ID. Dispatch applies policy, approvals and hooks once to that tool.
  The provider decides when to ask. The display, receipt and transcript identify the target.
  Catalog mode lists up to 24 core tools and the router. An explicit router denial limits direct listing to 2,048 tools.
- **CLI, HTTP and UDS.** The hosted proxy uses `--catalog`. Tool errors can include `input_schema` on `schema_invalid`.
  The OpenAPI contract and generated clients include this field. Canonical IDs stay stable.
- **Extensibility, hooks and config.** Hooks receive the target ID. S1 preserves the Claude threshold and adds no configuration key.
  Later slices cover per-source exposure, hook attribution and retirement of `tools.hosted_mcp.tool_list_threshold`.
- **State and isolation.** The authenticated session supplies workspace, profile and worktree scope. The router accepts only a tool ID and arguments.
  No storage migration is necessary. Persisted `mcp_server` values retain their meaning.
- **Web and docs.** S1 keeps the Web interface unchanged. The official skill updates `native-tools.md` and `tools-and-skills.md`.
  Both site locales document the catalog. Later slices cover hosted rows, `compozy__session_mcp_list`, `compozy session mcp` and configuration.
- **QA.** S1 updates RT-agy-acp-provider. The integrated walk includes ET-compozy-native-tool-invocation, ET-048, ET-mcp-protocol-interop,
  ET-session-mcp-control-states, RT-mcp-hot-activation-next-message, RT-copilot-acp-provider and RT-hosted-mcp-large-catalog.

## Spec page of the Spec Cycle extension — 2026-12-22

- **User state (SD-013, L-040).** No SQLite, configuration or layout migration. The tool writes only `_overview.html` in the spec directory.
  Existing specs stay valid without `_overview.md`. The first render of such a spec needs an agent that writes the text.
- **Public surfaces.** The extension adds the tool `ext__spec_cycle__render_overview` and the skill `cy-spec-page`. Existing IDs do not change.
  HTTP, UDS, OpenAPI and the CLI do not change.
- **Tools, hooks and config.** The tool is mutating and follows the usual approval policy. It takes `spec_dir` and optional `summary_reviewed`.
  It adds no hook, no configuration key and no permission of the extension.
- **Isolation.** The tool requires a workspace session. It resolves the spec directory and each source file inside the trusted workspace root.
  It refuses an output path that is not a regular file. Authored text cannot add markup, scripts, styles or network loads to the page.
- **Panel.** The Spec Cycle panel shares the slice parser. It now accepts dependency ranges such as `S1–S5` and a second slice table with test columns.
- **Web, skill and docs.** The Web interface does not change. The Files app shows the page with its present HTML preview.
  The official skill updates `tools-and-skills.md` and `loops.md`. Both site locales document the page in the spec delivery guide.
- **QA.** New ET-spec-overview-page. ET-spec-authoring-slices-review and ET-spec-cycle-skill-bundle carry an impact note.

## Performance and resource sweep (PR #2408) — 2026-12-21

The `Managed ACP adapters (#2408)` entry owns the adapter store, its tools, its routes and its setting. This entry owns the other changes.

- **User state (SD-013, L-040).** Migration `00265` adds the partial index `idx_worktrees_owned_path` to the global database. It changes no row.
  An older binary refuses the migrated database with `ErrSchemaAhead`, as for each migration. Session and telemetry schemas do not change.
  A checkpoint shadow repository can get `compozy-seed.json`, `compozy-gc` and one pack with a `.keep` file. Worktrees of one repository share that pack by hard link.
  An older release ignores the two records and keeps the pack. `boot-session-watermarks.json` gets `rewind_clear`. Only the same build and schema read that file.
- **Downgrade of `config.toml`.** An older release refuses a file that contains `[provider_adapters]`, because it rejects unknown keys.
  The daemon does not write the default, so this affects only a user who set the key. The user removes the section before the downgrade.
- **HTTP and UDS.** Additive only. `GET /api/settings/update` and `POST /api/settings/update/check` can return `runtime_restart`, with the shape that `GET /api/status` uses.
  `GET /api/account/stream` and `GET /api/computers/stream` also accept a WebSocket upgrade and the `last_event_id` query.
  `GET /api/account/sign-in/events` also accepts the upgrade. It has no replay, so it reads no cursor.
  SSE, `Last-Event-ID` and `after_sequence` keep their behavior. Workspace detail accepts `include_sessions`.
- **Logs.** `skills.injection.suppressed` is now one record per turn with `session_id`, `provider`, `count` and `skills[{skill, source, reason}]`.
  The old record had one `skill` and one `source`. A consumer of those fields must read the list. There is no release with both shapes. The operator approved this change.
  Shutdown logs add the steps `close_stdio_mcp`, `close_browser` and `close_terminals`.
- **Native tools, CLI, hooks and extensions.** No ID, verb, payload, hook order or SDK interface changes outside the adapter entry.
  A registered workspace whose configuration does not load now has its own Host API rate bucket. The method still returns the configuration error.
- **State and isolation.** No authorization rule changes. Each shared result keeps its owner in the key: extension tool catalogs use profile and workspace,
  model discovery uses profile and command fingerprint, and read-only session databases use the exact owner and path. Each cache has a size or time limit.
  A tool that a policy denies stays out of the hosted list of that session.
- **Web and docs.** The local Web app opens the account and computers streams as WebSocket. The hosted app does not. The restart notice reads the update status each 10 s.
  The workspace resolver and desktop app pages describe the new query and field in both languages.
- **QA.** `RT-sign-in-first-run` and `RT-computers-rename` cover the two streams. `APP-web-update-indicator` covers the restart field.
  `ET-skill-source-observe-ledger` and `MS-workspace-resolution-chain` have new expected results and are `untested` again. No scenario was walked for this change.

## Swarm coordination reliability (PR #2429) — 2026-12-21

- **User state (SD-013, L-040).** No SQLite migration and no new configuration key. The Swarm schema version does not change.
  A prompt that v0.8.14 reserved keeps its key. If the host refuses the new text, Swarm repeats the old text. Remove this in v0.9.0.
  A rollback does not have this retry. The older release can refuse a wake that this release reserved. Send a new mention in that case.
  A wake that the daemon refused without a receipt goes out as a Swarm notice and starts a new hop chain, as a lost-wake notice does.
- **Public surfaces.** Prompt admission refusals over the extension Host API keep the `-32603` envelope and add the data codes
  `daemon_starting` and `daemon_draining`. HTTP, UDS and OpenAPI do not change.
- **Tools, CLI and extensions.** Changes to `ext__swarm__*` inputs are additive: `view` on read, `compact` on status, nullable `runtime` on add,
  optional `series` on a capture, and an accepted `request_id` on retire. Read by a participant accepts the ID of another swarm.
  Results add `excerpt`, `unread_mentions`, `warnings`, `last_turn_at`, `last_message_seq`, `provider_error`, `unread` and `wake`.
  `objective` is absent only with `compact: true`. A CLI `done` with a selected member session records that member as the author
  and adds `reported_by: "operator"` to the feed message and the status `assignment`.
  Tool IDs, approval rules and hook payloads do not change.
- **Isolation.** Read and status across swarms stay inside the workspace and profile of the caller. Posting still requires participation.
- **Web, skill and QA.** The panel renders the same messages and needs no catalog change. The Swarm skill, the member agent,
  `skills/compozy/references/swarm.md` and both site locales describe the new behavior. QA updates ET-swarm.

## Integrated terminal activity, recovery, and session drafts (PR #2394) — 2026-12-21

- **User state (SD-013, L-040).** No SQLite, workspace file, recording, or saved layout migration.
  Existing configurations inherit a blinking block cursor, 5,000 lines, and theme-dependent contrast.
  Writes from older clients preserve the stored appearance. The Web form omits unsupported fields on older daemons.
- **Public surfaces.** HTTP and UDS add `GET /api/workspaces/{workspace_id}/terminals/{id}/activity`.
  The catalog retains `running` and `exited`. A verified prompt allows a conditional HUP with `if_idle_revision` in the DELETE body.
  A conflicting revision or changed activity returns `409 terminal_activity_changed`. Never retry without the condition.
  Screen reads accept `include_modes=true` and may return `mode_preamble` for that snapshot.
  `GET /api/workspaces/{workspace_id}/terminals/journal/{command_id}/output` reads a sanitized live tail on demand.
  The OpenAPI baseline additions, TypeScript and Go clients, Zod schemas, and Portuguese reference translations ship together.
- **Tools, CLI, and extensions.** No native tool IDs, approval rules, extension permissions, or hook payloads change.
  `compozy__window_close` removes a view. Explicit `compozy__terminal_close` and CLI termination remain available.
  Prompt markers do not produce command rows or command hooks. The new reads grant no external app access.
  The CLI config editor and General settings support `terminal.appearance.cursor_style`, `cursor_blink`, `scrollback_lines`, and `minimum_contrast_ratio`.
  Appearance changes apply live. They do not change daemon byte limits or past recordings.
- **Isolation.** The selected computer, workspace, and single profile own activity, snapshots, input, and command output.
  A journal lookup matches the stored owner and command ID. The response is untrusted, uncached, and limited to 16 KiB.
  A private marker suppresses the tail. The preview never copies a private answer or automatically sends a message.
  Relative file links require a live directory inside the project or worktree. OSC 7, 8, and 52 and DCS remain filtered.
- **Internal code.** The existing xterm adapter owns the pinned search addon, font size, and renderer lifetime.
  The Web stream retains `flow: "drop"`. A bounded queue commits parsed output and recovers gaps with a screen snapshot.
  A retained tail replaces pending live frames only after the read succeeds.
  Edited error previews use `source="error_preview"` in the session draft. Only grid selections include screen line numbers.
  The desktop preload routes trusted page zoom outside the terminal. The native View menu still changes page scale.
  All internal consumers use the same handles and paths. No compatibility aliases or removal window are necessary.
- **Web, skill, and QA.** The window distinguishes idle prompts from work, requests, recording, and unknown activity.
  Search, safe paste, quoted drops, scoped links, recording, restart, and reviewed session quotes ship in English and Brazilian Portuguese.
  The [official reference](../../skills/compozy/references/terminal.md) and both site languages describe these boundaries.
  The [terminal journey](../qa/journeys/J-operate-integrated-terminal.md) and [journal journey](../qa/journeys/J-audit-terminal-work.md)
  cover recovery and cancellation. The affected QA scenarios await a fresh run.
## Browser profiles and All Projects — 2026-12-20

- **User state.** [ADR 0002](../adr/0002-browser-profile-scoped-cookies.md) records the reset and the wider Vault origin union.
  Global migration `00263` retains names, merges policies and journals the transition. Tabs and journal entries retain their owners.
- **Authorization.** All workspaces and User share persistent sign-ins within one CompozyOS profile on one computer.
  Profile commands use the user browser configuration. Tab commands still apply the owner's workspace rules and limits.
  Incognito storage stays private to each tab. Workspace removal preserves the shared catalog and grants.
- **Tools and extensions.** `compozy__browser_profiles` lists the shared catalog. `browser/profiles/list` accepts an omitted `workspace_id`.
  No new native tool or config key is required. The official Browser reference describes the new boundary.
  Workspace-scoped `browser.pre_navigate` hooks do not match `@user` tabs opened directly from All Projects.
  Monitors and attachments retain the tab owner.
- **Contracts.** HTTP and UDS add profile routes and `all_workspaces=true` reads.
  Deprecated workspace paths and CLI selectors apply to the profile until removal in v0.8.15.
  The desktop closes all partition guests before purge. Remote streams use the canonical `@user` path.
- **Web and docs.** All Projects opens unpinned Start and Journal. Item actions select the owner.
  Settings, both message catalogs, both site languages and the integrated Browser QA journey describe the profile boundary.

## Integrated Browser UX overhaul (`.compozy/tasks/browser-ux-overhaul/plan.md`; S1–S6) — 2026-12-19

- **Compatibility and storage (SD-013 Regime 1, lossless).** Workspace migrations `00007_schema.sql` and `00008_schema.sql` add seven nullable columns.
  `browser_tabs.background` marks tabs that open without focus. `browser_artifacts.dismissed_at` records a dismissed download.
  `browser_journal_entries` adds `tab_title`, `actor_label`, `outcome` and `error_code`.
  `browser_tabs.last_url_failed` marks a saved address from a failed load. A dormant listing then omits its query and fragment for other viewers.
  No row is rewritten. An old tab reads as a foreground human tab with no failed load. An old `kind=error` entry counts as `outcome=failed`.
- **Workspace isolation.** Unchanged. Each new read uses the existing workspace, profile and tab authorization.
  Incognito tabs still write no history, journal or artifacts. "Open streamed" for an HTTP auth challenge opens a new incognito headless tab.
- **CLI, native tools and APIs (Regime 2, additive).** `load_error.code` names 12 `net::ERR_*` codes plus `load_failed`.
  `ActResult.human_action_required` is true for a paused dialog or a new popup. `popup_tab_id` names a headless popup.
  `LogsResult.has_more` reports more log pages. Tab, journal and download DTOs add the `runtime_reason`, `actor_kind`, `outcome` and download `state` enums.
  Journal list and export accept `q`, `outcome` and `actor_kind`. New routes add journal facets, recent visits, the download list and download dismiss.
  `GET /browser-profiles/{id}/clear-preview` (`browserProfileClearPreview`) reports the affected tabs and blockers. It changes nothing.
  `POST /browser-profiles/{id}/clear` keeps its released shape. These new operations are not available to Apps.
  `load_error.retry_url` gives the full failed address to a local operator viewer only. Shared snapshots and journal entries omit it.
  Tab snapshots add `monitor_pinned` while an active browser monitor keeps the tab open. The stream endpoint accepts `paused`.
  A run-agent prompt retains its Loop run ID. The browser stores it in the existing tab owner column.
  A completed Loop closes its tabs with the new 404 reason `loop_ended`. Cancellation and restart cleanup keep `loop_cancelled`.
  The Web client shows the reason. OpenAPI and the generated SDK include the new enum value.
  `compozy__browser_journal` shows one close per persistent tab with the actor, reason, redacted URL and title.
  The existing Loop terminal hook triggers cleanup. No new tool, hook, config key or official skill change is required.
  The HTTP and UDS attach-ticket request accepts optional `takeover` for an `operate` ticket. Omission keeps the current viewer.
  A second window for the same operator receives HTTP 409 with `browser_tab_shown_elsewhere`. The stream checks the owner again on attach.
  An explicit handover closes the previous WebSocket with the same reason. Read tickets and other operators keep their own connections.
  The handover changes no stored data, native tools, hooks, configuration, extension methods or official skill instructions.
  A tab close during a runtime switch returns 409 `browser_profile_runtime_conflict`, not 404. Other scopes still get 404.
  An upload `files` list is optional, and an empty list cancels the chooser. Artifact thumbnails return an ETag and 304.
  `compozy__browser_journal` accepts the same filters. Error responses keep `phase`, `retryable` and `effect_may_have_committed`.
  `compozy__monitor_create` accepts `kind=browser` with `tab_id`, `until` and an optional `status_min` for `http_error` in the caller's workspace and profile.
- **Extensions, hooks and configuration.** The Host API journal methods accept `q`, `outcome` and `actor_kind`.
  Hook names, hook payloads and config keys are unchanged.
- **Web and desktop (Regime 3).** The streamed page renders at the viewer's device pixel ratio. A display move keeps the page sharp and input live.
  A window that loses the stream waits for **Show here**. Automatic retries never request a handover.
  The stream wire removes the `gone` message and adds the `navigation` and `annotation_ended` events.
  The `viewport` event adds optional `zoom`, so a frame paints and places the cursor with its own zoom.
  A page dialog or HTTP sign-in answer must send `dialog_id` and `document_gen`. The web client and daemon change together.
  The desktop keeps one persistent native guest per tab. Native downloads save to Downloads under a unique name with progress, done and failure toasts.
  Permission prompts use plain names. The window placement policy restores windows across display changes.
  The start view, Journal, tab strip, close path, dormant tabs, page prompts, load errors and "Release control" are redesigned.
  `COPY.md` adds the new Browser strings.
- **Official skill, docs and QA.** `skills/compozy/references/native-tools.md` adds a Browser Tools section.
  `packages/site/content/docs/browser/` updates operation, automation and settings, including downloads and "Show in folder".
  The 19 `docs/qa/scenarios/BR-browser-*.md` files cover the new behavior, including display moves and closing tabs.
  The glossary is unchanged.

## Integrated Browser (`integrated-browser`)

- **Local QA on 2026-12-19.** A global desktop restores each local tab from its route workspace and the current profile.
  Remote tabs and static routes require no local tab lookup. User settings retain the same operator permissions.
  Browser snapshots expose `zoom` and `color_scheme`. The CLI, native tool, extension and SDK accept a zoom factor for `set_appearance`.
  Persistent tabs use the existing workspace columns. New tabs use the current Browser defaults.
  The web client reads the tab state. A confirmation dialog releases the input queue for the answer. The same control epoch completes the interrupted press.
  An interrupted Browser action reports `ok: false` and the optional `dialog_pending: true` across the API, CLI, native tools and SDKs.
  A failed project lookup leaves its global windows intact. A partial desktop read still restores known project windows and preserves unknown rows.
  Both saved and attaching tabs require an active owner loop when they have a run ID.
  A local operator can read the attaching desktop tab's dimensions. Commands still require a ready driver.
  The window manager retains attaching tabs and live private tabs without adding private rows to storage.
  Browser pages place Close after More and show full page titles in the tab tooltip.
  The daemon identifies the main frame before navigation. Only a matching captured response can complete an aborted navigation.
  A streamed tab uses the existing PDF endpoint and Files viewer. The viewer reads the authorized bytes directly. The tab discards them when the preview closes.
  The annotation panel retains keyboard control after Enter applies a style preview. Pending annotations suspend automatic resizing.
  Electron loads its bundled inspector in the active partition. Page requests still use the navigation guard.
  The PDF notification activates its original window before the preview opens.
  Browser hooks keep their event names and payload fields. The daemon supplies the timestamp and lets queued observations finish.
  Headless popup requests use the navigation guard before transmission. A failed dialog release drains the affected control epoch.
  Permissions, configuration, storage and official skill routing remain unchanged.
  [Local QA report](../qa/reports/2026-12-19-integrated-browser.md).

- **Compatibility and storage.** The public browser interfaces are additive under SD-013.
  Workspace migration `00006_schema.sql` adds browser profiles, tabs, artifacts, journal entries,
  recent URLs and login requests. Global migrations preserve existing monitors and prompt queues.
  They add browser watches, annotation metadata, Vault policies and pending desktop partition purges.
  Session events retain browser annotations across prompt delivery, steering and replay.
- **Workspace isolation.** A CompozyOS profile and workspace own each persistent browser profile.
  Each browser profile uses one active runtime. Loop cancellation closes only the owning run's tabs.
  Incognito tabs have no durable browser history, artifacts or journal. An operator can explicitly send an annotation to a session.
  A Vault fill requires a policy for the profile, workspace, reference and receiving origin.
  The daemon masks sensitive output and denies agent evaluation on affected pages and their popups.
- **CLI, native tools and APIs.** `compozy browser`, the 16 `compozy__browser_*` tools, HTTP, UDS and app SDKs share workspace operations.
  `compozy__window_open` accepts `app: "browser"`. `compozy__monitor_create` accepts `kind: "browser"`.
  App permissions apply independently of HTTP origin. The desktop relay requires the local socket.
  Remote streams distinguish `browsers:read` from `browsers:operate`.
  Cloud issues browser scopes only for capable hosts within device and operator limits. Live sessions keep their issued scopes.
- **Extensions, hooks and configuration.** The Host API derives `browser.read` and `browser.write` from 14 declared methods.
  `browser.pre_navigate` guards each request once. Four observation hooks report navigation, console errors, control changes and login requests.
  `[browser]` adds live preferences and optional terminal integration.
  Daemon settings control Chromium, global limits, Vault restrictions, import consent and `[browser.remote]`.
  Operator consent binds one listed source and filter to a persistent destination for 60 seconds.
- **Web and desktop.** Browser windows support session splits, desktop guests, streamed pages, control transfer and visual annotations.
  The Session header opens Browser beside the conversation. It lists development servers for that session only.
  Browser tool results link to the original tab. **Needs you** shows pending login and CAPTCHA requests for the active session.
  The composer scopes pending annotations by computer, profile, workspace and session.
  Prompt and steer retries retain the original `browser_annotations`. Acceptance removes only the submitted annotations.
  Settings exposes Browser preferences and origin policies. Vault filters secrets by the `browser` namespace.
  The workspace Browser Journal retains evidence for persistent tabs.
- **Official skill, docs and QA.** `skills/compozy/SKILL.md` routes browser work to `references/browser.md`.
  The glossary defines five browser terms. `packages/site/content/docs/browser/` covers operation, automation and settings.
  [The Integrated Browser journey](../qa/journeys/J-integrated-browser.md) connects the `BR-browser-*` scenarios across S1–S13.
  The import scenario distinguishes consent checks from fixture transfer. Integration QA must verify runtime behavior separately.

## Side Chat v2: parallel side chats, full composer, lifecycle, and bridges (`.compozy/tasks/side-chat-v2/_spec.md`; S1–S7) — 2026-12-18

- **Domain and storage (SD-013 Regime 1, lossless).** Append-only Goose migration `00261_schema.sql`
  (with `atlas.sum` and sqlc output) adds nullable `promoted_at`, `promoted_from_parent_id`, and
  `promoted_generation` to `session_derivations`. No row is rewritten, `SessionCreationProfile`
  stays immutable, and legacy provenance children survive. `store.SessionFirstPrompt` gains
  `Message` and `Attachments`, and `store.SessionSidePromotion` records promotion for crash
  reconciliation; both are additive JSON fields in `meta.json`.
- **HTTP / UDS & OpenAPI (Regime 2, additive).** `POST .../sessions/{id}/sides` accepts optional
  `agent_name`, `runtime` (`provider`, `model`, `reasoning_effort`, `speed`, `acp_options`), and
  `attachments`; `message` becomes optional when attachments exist. The receipt fingerprint for a
  v1 request is unchanged. `GET .../sides` items add `agent_name`, `badge`, `has_failure`,
  `last_reply_revision`, `owned_subagent_count`, `delete_family_revision`, and optional
  `subagent_summary` from one shared projection. New routes: `POST .../sessions/{id}/promote` and
  side-only `DELETE .../sessions/{id}/sides/{side_id}`. The DELETE route requires `expected_family_revision`.
  It returns 400 for a missing or blank revision and 409 for a changed family.
  Partial failures return 500 with `DeleteSideFamilyPartialErrorPayload`. The generic session DELETE keeps 204. `POST .../continue`
  with `replace_source: true` now accepts a side chat. New codes: `session_not_side`,
  `session_side_family_changed`, `session_side_loop_unsupported`, `session_side_spawn_unsupported`,
  and `session_delete_partial` (phases `rolled_back`, `rollback_failed`, and `post_commit_cleanup`). Generated Go/TypeScript SDKs and `openapi/compozy.json` co-ship.
- **CLI.** `compozy session side open` adds `--agent`, `--provider`, `--model`,
  `--reasoning-effort`, `--speed`, repeatable `--acp-option`, and repeatable `--attachment`; new
  verbs `compozy session side promote` and `compozy session side delete`. The delete command reads
  the side chat list, including closed chats, and sends the selected chat's `delete_family_revision`.
  `compozy session prompt`
  accepts `/btw` like `/side`, with `--attachment`. Generated CLI pages under
  `packages/site/content/docs/cli/session/side/` co-ship through `make cli-docs`.
- **Native tools.** `compozy__session_side_open` (agent, runtime, attachments) and
  `compozy__session_side_list` (rich projection) change additively. New
  `compozy__session_side_promote` (mutating) and `compozy__session_side_delete` (destructive,
  approval-gated, requires `expected_family_revision` from the list row’s `delete_family_revision`) join the `compozy__sessions` toolset with catalog
  testdata and `toolmeta` entries.
- **Extensibility, hooks, Loops, and config.** `compozy__subagent_delegate` works inside a side
  chat; delegated subagents wake only the side chat. Shared Loop admission refuses a side caller with
  409 `session_side_loop_unsupported` on HTTP, UDS, and native tools; governed `session_spawn`
  refuses with `session_side_spawn_unsupported`. Session hooks keep optional `lineage_kind` and
  `parent_session_id`; a promoted session omits both. Promotion emits `session_side_changed` and
  `session_catalog_changed` (`kind: "upserted"`). Config keys are unchanged.
- **Workspace data isolation.** A side chat and its subagents stay out of session lists, boards,
  search, palette, attention counts, and child counts until promotion. Promote and delete authorize
  the caller against the side chat's workspace and profile (`workspace_access_denied` on native
  tools; 404 on a wrong HTTP/UDS profile) and bind trusted caller identity. Side attachments copy
  only from the source session's scope or a workspace-validated path.
- **Web.** The side drawer has a one-row header: the selected side chat's status and title are a
  `Command` switcher (filter above six entries), with inline rename, an icon-only `…` actions menu,
  `+`, an icon-only Closed side chats popover, and Hide. Drafts and active side chats reuse the shared
  session composer (`SessionComposerToolbar`) with agent, runtime, attachments, dictation, MCP,
  subagents, slash commands, and `@` mentions, without worktree or context controls. Additions:
  inline subagent drill-in with child-scoped approvals, the Delete dialog with the family loss
  preview and the amber family-changed note, Promote to session, "Ask in side chat" on main
  transcript selection, "Send to main", `/btw` with attachments, and side signals in **More session
  actions**. Internal `SessionSideQuestionField` and the dropdown-only side header are hard-cut
  (Regime 3).
- **Official skill and docs.** `skills/compozy/references/native-tools.md` (side-chat tools) and
  `skills/compozy/references/runtime-operations.md` (Side chats) describe the new inputs, promote,
  delete, `/btw`, subagents, and the Loop refusal. `packages/site/content/docs/sessions/side-chats.mdx`,
  `COPY.md` §6 "Side Chat Terms", and the glossary **Session** `side` entry are updated.
- **QA.** `docs/qa/scenarios/ET-web-side-chat.md` rewrites E2E-001–E2E-006 for the shipped
  behavior; the integrated walk runs once after S4–S6 land.

## Clarification multi-select and degraded provider forms (`multiselect-clarify`)

- **Domain, native tools and interfaces.** `ClarifyQuestion` carries `multiple` (accepted from the
  `compozy__clarify` tool input) and an internal truncation count; `ClarifyAnswer` carries
  `choice_indices` in the operator's marking order, and `ClarifyPending` exposes `Multiple` and
  `TruncatedChoices` on the live projection only. Answer validation now requires the shape that
  matches the question (`choice_index` for single-select, a non-empty `choice_indices` set for
  multi-select, plus optional text only when the question allows free text). The model-authored
  choice cap rises from 4 to 8; provider forms above 8 render the first 8 and report
  `truncated_choices`.
- **HTTP / UDS & OpenAPI contracts (additive only).** `ClarificationAnswerRequest` accepts
  `choice_indices`; `ClarificationPendingPayload` always carries `multiple`, `choices_only` and
  `truncated_choices`; `ClarifyAnswer` always carries `choice_indices`. The advertised field is an
  array, so the answer keeps it an array on every path: a pending, canceled or batched answer
  carries an empty set and never `null`, because a nil slice would encode as `null` and break a
  consumer that reads the field as the marked set. Generated Go/TypeScript SDKs and
  `openapi/compozy.json` co-ship via `make codegen`. The durable `ClarifyEvent` does not gain
  `multiple` or `truncated_choices`.
- **ACP elicitation.** `items.anyOf` arrays render as multi-select and return the marked provider
  consts in the provider's declared order; the `_custom` companion still carries free text. The
  declared property type owns the dispatch, so a string property stays on the free-text path. A
  field this client cannot render — including one whose rendered choices carry duplicate labels or
  whose multi-select offers no option — is dropped (logged as `elicitation.fields_dropped`) instead
  of declining the form; the form
  declines only when nothing is renderable, with the named cause in the ACP `decline._meta`
  (`reason`, `error`). Asker-generated declines carry the same named cause. A Codex `user_note`
  companion whose parent field cannot render is released as its own free-text question instead of
  vanishing with its parent; the release pass runs after the render pass, so a companion whose key
  sorts before its parent is released too, and the released companion's answer reaches the provider
  content. Generic arrays,
  numeric/boolean fields, and enum fields without `oneOf` remain unsupported.
- **Async recovery.** When an async elicitation resumes after a transport failure, the recovery
  text carries the marked choice set: the provider values the provider received, in the provider's
  declared order, plus the trimmed companion note. The operator's selection survives the recovery.
- **Extension SDK and CLI.** `clarify/ask` and the Go SDK accept `multiple` and return
  `choice_indices`. `compozy session clarify answer --choices 1,3,5` answers a multiple question
  with one-based presentation converted to zero-based indices, and `--choices` accepts a `--text`
  companion for a question that allows free text; `--choice` stays mutually exclusive with both.
  A questionnaire answer carries the same set in `--answers`, as
  `[{"choice_indices":[0,2]}]` with an optional `"text"` companion, so a choices-only multi-select
  question is answerable from the CLI. `--choices` is refused beside `--cancel` and beside
  `--answers`, like every other mixed answer form. `make cli-docs` regenerates the CLI reference.
- **Workspace isolation, config, and storage.** No config key, hook, or SQLite schema changes. The
  restart-durable attention payload gains optional `choices_only`/`multiple` flags so a rebuilt
  orphan request validates the same answer shape, and optional `answer_indices`/`answer_text` so
  the winning structured answer is persisted next to its display resolution; existing rows stay
  readable and resolved text keeps the joined labels plus any free-text companion, so a competing
  retry returns the winning set and its note. The winning companion carries its own 2048-byte
  limit — the structured winner's limit, not the 240-byte display limit — and is redacted through
  the public diagnostic redaction before it can reach persistence, so a credential typed into an
  answer never lands in the database in plain text. The durable budget is an *encoded* budget: a
  stored choice label is bounded by its JSON-encoded size, a question accepted without room for its
  answer is shortened so it keeps that room, and the answer's own overhead — the marked indices,
  the `answer_text` key and the companion's floor — is reserved before the companion is sized. An
  accepted question therefore stays answerable, and an operator's answer never fails its own
  commit.
- **Web, docs and QA.** The multi-select rides the questionnaire of #2302: a questionnaire question
  carries `multiple`, and the operator marks a set of choices in the dock or the Questions panel.
  The marked set is confirmed explicitly (`aria-pressed`, disabled submit without a mark or allowed
  text), digit keys toggle instead of submitting, the truncation warning is linked through
  `aria-describedby`, and the dock sends `{choice_indices}` (with optional text, or text alone when
  the question allows it) through the existing adapter. The note and the marked set are two halves
  of one answer: each update merges with the draft's own state in the questionnaire store, so a fast
  typist never loses a character and a mark never drops the note. The composer does not offer text
  for a choices-only multi-select question. The resolved receipt shows the marked labels and the
  note that arrived with them, so an answer sent through the CLI or the API is not shown truncated.
  The survey's choice cap returns to 4 with #2302; this change's own contract is the raised cap of
  8, which the reconciled tool schema keeps. `RT-session-clarification-roundtrip.md` owns the walk.
- **Merge state (delivery note, not a defect).** `origin/main` advanced during the delivery with
  `475b37a44` (#2302), which reworked the same clarification surfaces, and then with `20a10be96`
  (#2305), which touched the Swarm wake delivery. This branch was reconciled with both by
  merging `origin/main` and resolving the conflicting paths by hand, so both intents survive: the
  questionnaire of #2302 (ordered `questions` batches, `mode`, `description`, `recommended`,
  `choice_descriptions`, explicit cancellation) and the multi-select of #2238 (`multiple`,
  `choice_indices`, `truncated_choices`). The #2305 Swarm rework carries in untouched; its only
  overlap with this branch was this file, where the two entries coexist.
- **Scope changed by the reconciliation (operator observation, not a defect).** #2302 replaced the
  clarification dock, its hook and its stories with a questionnaire dock and Questions panel, and
  the survey's choice cap returned to 4. The multi-select therefore no longer has a surface of its
  own: it now rides the questionnaire. The three corrections that lived in the deleted dock were
  ported to the questionnaire — the per-instance truncation-notice id, the singular wording for
  exactly one omitted option, and the marked-set selection with its free-text companion. The
  companion-of-note correction stayed where it was: it is ACP-side, not dock-side, and the release
  pass in `internal/acp/elicitation_companion.go` still carries it. The multi-select choice cap
  stays at 8, above #2302's 4, because the raised cap is this change's own contract.
- **Corrections from the reconciliation review.** The review after the reconciliation surfaced
  three answer-surface defects, each now closed: the answer contract carries `choice_indices` as an
  array on every path (a pending or canceled answer no longer encodes `null`); the CLI accepts a
  marked set in a questionnaire answer, with its optional note, and refuses `--choices` beside
  `--cancel` or `--answers`; and the resolved receipt shows the note that arrived beside the marked
  set.
- **Correction from the durable-mirror review (N1).** The durable `answer_text` mirror dropped the
  operator's free-text companion silently in the last bytes of the durable budget: the truncation
  marker did not fit either, so the mirror carried an absent note that read like a note the
  operator never gave. The mirror now keeps the room for the answer's own representation before the
  companion's body is sized, so a shortened copy always carries the marker; a companion the budget
  could not hold at all is recorded explicitly in the new `answer_text_truncated` field, and the
  session's stored winner reports the same marker, so no text of the operator's disappears from the
  durable mirror without the reader being able to see it. Two root causes fed the band: the
  create-time fit could not shorten a **questionnaire's** labels (they live inside its items), and
  the payload's display-only details — the mode, the description, the choice descriptions and the
  question's own text — gave up their room only after the labels, never before the answer. The fit
  now shortens a questionnaire's labels like the single-question ones, and the display-only details
  give up their room before the operator's note does.
- **Correction from the durable-mirror review (N2).** The canonical answer — `payload.answer.text`
  and every questionnaire item's `payload.answer.answers[].text` — was stored with no bound, so it
  became the payload's irreducible floor. Past ~524 KB the fit had nothing left to shorten, and the
  loss record had no room either: the mirror came back with neither `answer_text` nor
  `answer_text_truncated`, and the note vanished from the mirror a second time, silently. The
  canonical answer now gives up its room like every other text — after the labels and the
  display-only details, and before the answer's own representation is sized — so a shortened copy
  always carries the truncation marker and the loss record always has room to be written. The
  structured winner is never touched: the choice and the marked indices keep their meaning. The
  sweep over the canonical answer's own size (not the payload's shape) shows 0 silent drops against
  the 57 the pre-fix code produced at the same boundary.

## Unified always-on agents & scheduled responsibilities — 2026-12-18

The `always-on-unified` specification (`US-001`–`US-012`, `ADR-001`–`ADR-003`) unifies always-on agent main sessions into the Session List and Kanban Board, adds durable proposal dispositions (`pick`/`dismiss`/`snooze`/`unsnooze`), introduces scheduled `agent_instance` responsibilities with IANA timezones, weekday schedules (`active_days`), verified `required_reads`, and isolated read-only `read_preview` runs.

- **User state & SQLite (SD-013 lossless):**
  - Append-only Goose migration `00257_schema.sql` (with `atlas.sum` and sqlc regeneration) extends `automation_jobs` (`target_kind='agent_instance'`, `schedule.timezone`, `delivery_mode`, `expires_at`, `respect_quiet_window`, `required_reads`), `agent_instance_events` (`author_grant_ceiling`, `expires_at`, `respect_quiet_window`, `required_reads`), `agent_instance_reports` (`picks_tracked` backfilled `0` for legacy untracked reports and `1` for tracked reports), `agent_instance_check_tool_calls` (`matched_read_ids`), and `agent_heartbeat_wake_events` (`incomplete_read`, `scheduled_briefing`, `outside_active_days`, audit columns).
  - Adds side tables `agent_instance_proposal_dispositions`, `agent_instance_check_previews`, and `agent_instance_job_read_status`.
  - Atomic `PublishRotation` transfers `session_label_state` (and cascaded assignments), `(pinned_at, pin_position)` (clearing predecessor), and `session_placements` from predecessor to successor, rolling back all three on `ErrRotationChanged`.
  - Each instance retains the latest 200 consumed job events. Pending jobs and the separate trigger history remain intact.
  - Scheduled checks preserve the ambient digest, completion time, and cursor. Only successful reads advance the last verified time.
- **HTTP / UDS, OpenAPI & SDKs (additive):**
  - Unlocks active always-on main session pinning/reordering (`409 session_superseded` stale-pin guard), refuses `Later` preflight on live instance mains (`409 session_later_instance_main`) before stopping sessions/monitors, unpins+archives main on instance archive, and adds `POST /api/agent-instances/{id}/unarchive` (`409 agent_instance_conflict` on active collision).
  - Adds proposal disposition routes `POST /api/agent-instances/{id}/reports/{report_id}/{dismiss,snooze,unsnooze}` (operator-only, 0-based `proposal`, bounded `snoozed_until <= +90d`, rejecting `skill_review:*` and `picks_tracked=0`), snooze-expiry wake sweeps emitting `agent_instance.updated` + catalog invalidation, and `SweepTerminalInstanceReports` retention protection for unresolved, snoozed, and `<7d` dismissed reports.
  - Projects caller-authorized (`agentinstance.Authority`) instance attention consistently across durable SQL and live overlays (`catalog_{page,board,facets,page_order}.go`), keeps quiet check-ins from advancing `last_activity_at`, and hydrates batched `SessionPayload.instance_summary` (while retaining `exclude_instance_main=true` query compatibility).
  - Extends `POST /api/agent-instances/{id}/check` with `mode: "run" | "dry_run" | "read_preview"` (session-bound zero-write preview in `agent_instance_check_previews`, `CheckInSessionBinding` write refusal, shared `MaxConcurrent` slots, daily-budget pause gates, startup orphan recovery, `state: "finished"` occurrence response with `read_evidence`/`unsatisfied_reads`/`preview_proposals`/`preview_summary`/`tool_calls`).
  - Archive exposes the agent summary only for the authorized current main. The catalog reports `running` and `incomplete_read`.
  - Exposes `AgentInstancePayload.triage_remediation` (`triage_unsupported` / `triage_config_unavailable`), `CheckInToolSummary.errors`, per-job `last_read_status` (`JobReadStatus`), and exact pre-pagination `target=agent_instance` + `agent_name` job listing filters. OpenAPI, TypeScript SDK, Go SDK, and CLI docs regenerated.
- **CLI & native tools:**
  - Adds `compozy agent instance unarchive`, `compozy agent instance {dismiss,snooze,unsnooze}` (1-based positional args), `--read-preview` / `--no-wait` on `compozy agent instance check`, `compozy session {pin,unpin}` (`@user` supported), and responsibility/timezone/`--require-read` flags on `compozy automation jobs`.
  - Adds native tools `compozy__session_pin`, `compozy__session_unpin`, `compozy__agent_instance_unarchive`, and operator-only `compozy__agent_instance_proposal_{pick,dismiss,snooze,unsnooze}`; extends `compozy__agent_instance_check`, `compozy__agent_instance_occurrence`, and `compozy__automation_jobs_{create,update,list}`.
- **Config, hooks & extensibility:**
  - Adds `[[automation.jobs.required_reads]]`, `schedule.timezone`, `delivery_mode`, `expires_at`, `respect_quiet_window`, and `HEARTBEAT.md` `preferences.active_days`, `preferences.timezone`, and `TimeWindow.days` (`outside_active_days` gate and day-skipping `NextAllowedCheckTime`).
  - Config reload compares all required read rules. A job that bypasses quiet hours retries at the minimum interval while the main is busy.
  - Adds Prometheus counters `compozy_instance_read_previews_total` and `compozy_instance_incomplete_reads_total`. Preserves existing hook semantics and `run` authorization; required-read argument matching runs against post-hook final arguments.
- **Workspace & profile isolation:**
  - All instance mutations, catalog attention projections, `instance_summary` hydration, scheduled job dispatch (`author_grant_ceiling` intersection, `batch_size=1`), and `read_preview` occurrence queries enforce profile, workspace (`@user` / project), and caller `agentinstance.Authority` boundaries. Unauthorized agent callers see zero instance signals.
- **Web, `@compozy/ui`, docs, official skill & QA:**
  - Ships `@compozy/ui` `TimePicker`, `ActiveDaysPicker`, and `SchedulePicker` (with stories & Vitest coverage per L-031).
  - Unifies always-on mains in Session List (mutually exclusive `Needs you` | `Pinned` top tabs, `User` first in `Group by: Project`, `Type: Always-on`, `Restore` on Archive shelf, missing-main `ensureMain` bar, deleting legacy `AlwaysOnRow`/`AlwaysOnListTop`/`AlwaysOnSignals`/`AlwaysOnCrewPopover`) and Kanban Board (`SessionBoardAlwaysOnCardView`).
  - Ships Always-on Companion Panel (`SessionWindowRightRegion` kind `"companion"`, separated Action Proposals vs Pending Skill Reviews, per-job `last_read_status`, truthful Daily Budget Meter, live `Preview read`), in-chat `ShoulderTap` Snooze/Dismiss (`Later today` hidden >= 17:00, legacy untracked inference preserved), `scheduled_briefing` card, and honest tool-call error / `incomplete_read` audit UI on canonical `@compozy/ui` `<Alert>`.
  - Reorders Heartbeat & Schedules editor (`ActiveDaysPicker`, `TimePicker`, `SchedulePicker`, `DateTimePicker`, Paired Daily Budget editor, `Preview read`, `triage_remediation` banner, `<HelpTip>`/`<Disclosure>` declutter), updates shared Automations form preserving `agent_instance` + timezone + responsibility fields across Trigger <-> Schedule switches, and adds everyday onboarding starters (`User` scope), 1:1 `AgentProfileHome`, and `AlwaysOnEmptyChat`.
  - Updates `docs/_memory/glossary.md`, `skills/compozy/references/{agent-definitions,native-tools,runtime-operations}.md`, `packages/site/content/docs/{agents/heartbeat,automations/schedules,cli/*}`, and QA scenarios `docs/qa/scenarios/{always-on-unified,MS-web-stays-on-placement,ET-web-session-list-pinned,MS-web-stays-on-reports,RT-always-on-daily-spend}.md`.

## Session recovery, providers and worktree execution — 2026-12-17

[Issue coverage and verification](../qa/reports/2026-12-17-bugfix-verification.md) records the 29 reports and the additional account refresh report.

- **Native tools.** Existing tool IDs and permissions stay the same. A hosted extension uses the trusted execution directory of its session.
  A Loop supplies the worktree of the current run. Invalid design paths produce a tool input error.
  A command gate starts its last child before it publishes the exit code. Group cleanup can then reach the child.
  Session observers receive the released prompt state, including when a resumed sink cannot open.
  An accepted Codex answer can continue after the old prompt ends. Only the resumed turn receives buffered output and errors.
  A terminal request waits for the exact successor after the adapter announces a new turn.
  The daemon checks the same authenticated bind, run ID and generation before dispatch.
  An interrupted transfer preserves session commands and configuration in arrival order, including after buffer saturation.
  A canceled successor rejects terminal calls. A retired batch cannot forward turn text on process exit.
  Only the current prompt receives a process-wide triage failure.
  Configuration and hosted approval metadata apply on receipt. Normal completion waits for accepted output and any failure.
  Decoding preserves the original turn or its exact successor. User echoes consume no replay capacity.
  A stalled replay releases the turn with a timeout after the existing two-minute attachment budget.
- **Extensions and configuration.** A binding change restarts only the affected subprocess.
  On Windows, Claude uses authenticated loopback HTTP for hosted tools unless the operator selects a transport.
  Direct Node entry points for supported adapters keep the bind requirement. No hook or configuration key changes.
- **Isolation and storage.** A worktree stays bound to its workspace and profile. Web discards protected rows when access ends.
  Remote streams use the published lease. Expiry closes the stream before a pending session read can delay revocation.
  The host checks the current lease again before it revokes stored sessions. The close codes and admission rules stay the same.
  Selection and continuation checks use existing lineage records. User files keep their format.
  Global migration 256 adds an optional reason code to dead runtime records. Existing records retain the diagnostic and timestamp.
  A new MCP failure supplies the code. Cached reads and suppressed probes can then show the same advice after restart.
  Cloud migration 14 adds one recovery record per rotating session. It stores two digests and the rotation epoch.
  Deleting the session deletes the record. Legacy writes cannot reuse a record from a different successor.
  Preserve a cold home backup before the 255 to 256 upgrade. Older daemons refuse the upgraded home.
  The SQLite experiment authorizes only the isolated upgrade copy. Normal opens retain their migration checks.
  A stable offset from the session ID spreads the first passive checkpoint across writes 65 through 128.
  Each later interval stays at 128 writes until idle maintenance.
  The process admits up to four optional session checkpoints at once. Workers wait without a database connection or family lease.
  Shutdown cancels the wait. Writers, idle truncation and final close need no slot.
  An idle session checks for truncation after one second. Smaller WALs spread passive backfill across the next second.
  A new write cancels that delay and keeps the count toward the periodic checkpoint. Admission limits and durability stay the same.
- **HTTP and clients.** The local session component image route accepts public HTTPS raster images with size and redirect limits.
  App tokens cannot request images, including requests that omit the Origin header.
  It does not forward credentials. MCP reads add an optional failure class. OpenAPI and both SDKs include these changes.
  Device refresh accepts an optional `rotation_id`. A matching request can recover its immediate successor after sleep.
  Existing clients retain the previous retry window. Deploy Cloud migration 14 and verify every replica before clients send the ID.
  Keep rollback traffic on versions with rotation recovery. A delayed retry on a legacy replica can revoke the session.
- **Web, Desktop and Docs.** The session views, palette, MCP panels, transcript and charts use current state.
  The desktop reuses its initial loading view until the layout arrives or the 200 ms grace period expires.
  Client commands start with the mounted controls. Setup and later project switches skip this wait.
  Desktop checks for unsaved edits before update restart. Site guides cover providers, configuration, Loops, images and sign-in.
  Settings and CLI distinguish a missing Antigravity command override from a missing CLI. Both use the existing login action field.
  The official `skills/compozy/` references cover extension bindings, transport, Antigravity overrides and upgrade recovery.

## Session messaging and Swarm wakes — 2026-12-17

- `compozy__session_prompt` preserves agent fallback inputs and groups replies by sender and consuming turn.
  `compozy__session_inputs_list` shows the queued fallback. Replacement, cancellation and dispatch failure have distinct reply text.
  Pending child inputs defer early-stop decisions and queued creator warnings until cancellation or dispatch.
  An instance pause preserves the decision. Queue selection and claim skip the same blocked warnings for one dispatch attempt.
  Other children can still notify the creator. The next selection checks each blocked warning again.
  Cancellation preserves the original occurrence. A new child turn supersedes it. Successful Swarm completion reports suppress false warnings.
  Optional session metadata preserves a deferred decision, its original restart binding and its alarm across restarts.
  A command that fails during setup cannot change the warning's binding or trigger command replay.
  The creator can resume independently. Admission, dismissal or new work retires the alarm.
- `compozy__monitor_create` accepts `next-idle`. The native tool catalog includes the selector.
  The private target scope stores each baseline in the existing JSON field. Current `idle` behavior remains available.
  An active `next-idle` monitor requires a compatible reader. Before a downgrade, require a successful `compozy__monitor_cancel` for each registration.
  A final status alone cannot confirm storage. The call preserves an existing final result.
  Stop the daemon and verify zero object-encoded scopes across all profiles before installing an older reader.
- Extension prompt delivery survives the caller's admission timeout. Swarm reconciles retries against the original key.
  The Go and TypeScript SDKs expose optional `receipt_missing` and `reservation_retryable` flags on `sessions/prompt/status`.
  The host checks for overlapping requests from the same extension instance, profile, and workspace scope. Only an identical request can reclaim an abandoned reservation before dispatch.
  The host binds the request and extension instance to the original sender in the receipt.
  A matching background retry retains the sender, reply target, and hop count. It cannot supply a sender ID.
  The optional `require_sender_reservation` flag on `sessions/prompt` prevents a background retry from creating an unattributed admission.
  Swarm uses this guard for interrupted session sends. A confirmed missing receipt releases the slot and triggers a lead notice.
  A lead that resumes a held notice supplies the sender policy even when Swarm wrote the notice.
  Recovery can deliver an unsent system pointer without coverage if no other session could have triggered it.
  An unknown status alone cannot confirm that the host has no pending request.
  `ext__swarm__status` adds optional `wakes.failed` and member `rate_limit`. Notices omit raw provider errors.
  `ext__swarm__list` and panel history rank open swarms first. Versioned list cursors detect changes to workspace, filters and mutable state ranks.
- Existing workspace and profile authorization, hook events, configuration, grants, HTTP and UDS shapes remain unchanged.
  The daemon reuses the existing queue and reply watch tables.
- Swarm migration 17 adds the nullable `rate_limit` column to `turn_spans` in each writable workspace and profile store.
  Existing spans retain their values and have no inferred limit. Schema 16 readers cannot open an upgraded store.
  Use a compatible Swarm binary to retain messages and pending wakes after the upgrade.
  The database backup examples omit Swarm stores. The recovery guide identifies each workspace and profile directory, SQLite sidecars and assets.
- Web renders the existing panel and reply payloads. Session tree folding remains unchanged.
- Desktop navigation starts the browser client lock while workspace data loads. Speculative preloads skip the lock. Registration still requires a confirmed client ID.
  This changes no daemon contract, workspace scope, or layout. See [desktop shell lifecycle](../qa/scenarios/ET-web-desktop-shell-lifecycle.md).
  See the site guides for orchestration, monitors and Swarm, and the official native tool and Swarm references.
  QA covers session message origin, replies, monitor wakes, spawn wakes and Swarm.

## Session checkpoint rewind — 2026-12-17

- **Native tools and transports.** Added `compozy__session_checkpoints` (read) and
  `compozy__session_rewind_preview` (read), and extended `compozy__session_rewind` with
  `restore_files`, `stop_if_running`, `expected_turn_id`, and `expected_restore_plan_digest`.
  HTTP and UDS add `GET /api/workspaces/{workspace_id}/sessions/{id}/checkpoints` (paged on
  `start_sequence` with server-side full-prompt search `q`),
  `POST /api/workspaces/{workspace_id}/sessions/{id}/rewind/preview` (versioned paged file diff
  with `files_cursor` and `restore_plan_digest`), and
  `POST /api/workspaces/{workspace_id}/checkpoints/recover` (operator checkout recovery).
  Extended `POST .../rewind` preserves legacy 5-field request hashes via `omitempty`, removes the
  archived-gap block (`BUG-20260929`), and supports repeatable multi-turn rewinds, expected-turn
  stop-and-rewind, crossing steer-entry reconstruction, and missing-worktree conversation cuts.
  CLI adds `compozy session checkpoints` (plus `recover`) and updates `compozy session rewind`.
  OpenAPI, Go SDK, TypeScript SDK, native catalog, and generated CLI docs are co-shipped via
  `make codegen`.
- **Extensibility, hooks, and config.** Added `[session.checkpoints]` configuration keys
  (`enabled`, `capture_timeout`, `max_untracked_file_bytes`, `max_checkpoints_per_session`,
  `retention`) exposed through config surfaces. Additive `conversation_rewound` audit fields
  record discarded counts, stop state, and restored files. No new veto hook or extension SDK
  host API.
- **User state and isolation.** Append-only session migrations `00014` (finalized rewind receipt
  columns backfilled from `events.id = 'rewind:' || key`) and `00015` (`session_checkpoints` side
  table) plus global migrations `00258`–`00260` (`checkout_rewind_recovery` keyed by session and idempotency key, `session_checkout_activity`)
  upgrade losslessly. Shadow Git snapshots live under `$COMPOZY_HOME/checkpoints/<hash>.git`
  outside user `.git`. `CheckoutReservationRegistry` and fail-closed checkout isolation block
  file restoration when another session, archived live process, or unverified history shares the
  checkout (allowing conversation-only rewind). Conflict disclosures filter by caller workspace
  and profile visibility and redact unreadable peers behind `has_hidden_conflicts`; remote file
  previews and restores enforce `files:read` and `files:write` scopes.
- **Web, docs, official skill, and QA.** Web adds **Rewind to here** on durable user messages
  (including attachment-only rows, coexisting with **Edit message**), `SessionRewindDialog`
  (immutable preview lock, paged >200 file list, Conversation vs Conversation + Files, Stop and
  rewind, shared-checkout/hidden-conflict/recovery states, clean composer with conditional
  **Copy discarded prompt** toast), `/rewind` checkpoint picker with server-side search and
  stale-cursor reset, composer `/rewind` interceptor, and command palette `session.rewind`.
  Updated `COPY.md`, `docs/_memory/glossary.md`, `skills/compozy/references/{configuration,native-tools,runtime-operations}.md`,
  `packages/site/content/docs/sessions/checkpoints.mdx` (and related CLI/API/config/SDK/tools
  docs), `docs/qa/journeys/J-rewind-conversation.md`, `docs/qa/scenarios/RT-conversation-rewind.md`,
  and `docs/qa/bugs/BUG-20260929-rewind-offered-after-rewind.md`.

## Session labels — 2026-12-15

The session-labels specification's impact table owns the design. Delivery adds the following
cross-surface details.

- HTTP and UDS share profile catalog and root assignment routes. The CLI, generated clients
  and OpenAPI expose guarded revisions, thread paging and Single or Multiple group buckets.
  On 2026-12-17, Q11 changed for Multiple groups. List sections, Kanban swimlanes and columns
  count each root once per assigned value. Missing roots count only in the last bucket.
  Thread totals and cursors still count each root once. Moves use the existing revision checks
  to remove the source and add an unassigned target. The change needs no migration.
- Label-aware lists sorted by last activity add optional `label_last_activity_at` to each
  ranked row or thread owner, including owners returned only as ancestors. SQLite and
  live sessions supply the exact timestamp used for the page cut. Web uses it to merge
  profiles and computers after a turn settles. The CLI, both native result views and
  generated clients carry the same field. Older hosts can omit it.
- `compozy__session_label_catalog` and `compozy__session_labels_get` read definitions and
  assignments. `compozy__session_label_manage` and `compozy__session_labels_update` mutate
  them. `compozy__session_list` supports both views. Remote calls require `sessions:operate`.
  No new configuration key, extension permission, hook, transcript event or MCP server.
- Global migration 255 adds catalog, assignment and suspended selection tables. Profile
  deletion previews include counts and revisions. Workspace and User authorization remain
  independent of profile definition discovery. Copies do not reuse source IDs.
- Settings, List and Board use `settings.labels`, existing catalog wakes and source-specific
  revisions. See the official skill's runtime and native references, the Sessions and Board
  guides and `docs/qa/scenarios/ET-session-labels.md` for the integrated walk.

## Session questionnaires — 2026-12-15

- **Native tools and transports.** `compozy__clarify` accepts one question or an ordered batch
  of up to 20 items. Blocking is the default. A nonblocking native call on a live run returns
  a pending ID and delivers the answer through the existing session input queue.
  `compozy__session_clarify_answer`, HTTP, UDS and the CLI support ordered answers and explicit
  cancellation. Existing single-answer shapes and index conventions remain valid.
- **Extensibility.** ACP forms preserve provider values and selection constraints. Extension
  `clarify/ask` and the Go and TypeScript SDKs support descriptions, batches and cancellation.
  Extension calls still wait. No new IDs, config keys, hooks or grants. The existing timeout
  policy and event statuses apply.
- **Persistence and isolation.** Global migration 254 retains pending rows and indexes and
  increases the payload limit only for clarifications. Sanitized answers preserve the winner
  on retries. Only blocking questions count toward waiting for input. Requests stay bound to
  their session, profile and workspace. Cross-session actions retain target access checks.
  Pending interactions still prevent transfer to another computer.
- **Web and guidance.** The carousel and Questions panel share a draft. Cancellation discards
  the entire request. The sessions, tools, extensions and CLI guides and the official
  `compozy` native tools reference describe mode selection and answer ordering.
  See `RT-session-clarification-roundtrip` for the interaction and transport scenarios.

## Goal tool projection follows the active prompt

- **Native tools and hosted MCP.** The Goal work prompt claim invalidates the callable projection after the durable claim and before provider submission. Settlement and cancellation invalidate it again. The provider rebind decision fingerprints the callable native views alongside the external advertised catalog, so a builtin such as `compozy__goal_report` entering the projection forces the cached provider to re-list without reloading on unchanged turns. `compozy__goal_report` is prompt-scoped; `compozy__goal_get` remains available while the Goal is visible until clear.
- **Compatibility and isolation.** No schema, route, DTO, config key, hook, extension SDK, or native tool ID changes. Report calls still validate workspace, Run, prompt, control, and binding identity.
- **Web, docs, official skill, and QA.** No Web change. The site and official skill describe the report tool lifecycle. `LP-goal-command-judge` records the live provider walk status.

## Continue on another computer (session-machine-handoff) — 2026-12-09

- **Native tools:** six new IDs in the `sessions` toolset. `compozy__session_computer_move_propose` (agent proposal, risk `write`, not forwardable) and `compozy__session_computer_move_status` (risk `read`, forwardable with `sessions:operate`, never adopts) are agent-usable. `compozy__session_computer_move_start`, `_confirm`, `_cancel` and `_release_checkout` are operator-only: the calling side refuses an agent caller or app token with `move_operator_only` before it calls or forwards. `_release_checkout` is forwardable with `sessions:operate` + `files:write`. `compozy__session_describe`, `_list` and `_status` add `computer_move` and `computer_move_request`; `_list` hides prepared targets; `compozy__session_fork` accepts a sealed source and returns `code_source`, `forked_from_moved` and `uncommitted_unavailable`. Gated write tools return `session_moved` or `session_move_in_progress`.
- **CLI / HTTP / UDS:** new `compozy session move-to-computer` with `status`, `list`, `confirm`, `dismiss` and `cancel`, and `compozy session release-checkout`. Public routes `/api/session-moves*` and `/api/sessions/{id}/release-checkout[/preview]` are additive (regime 2) with UDS parity and SDK co-ship. `/api/session-moves/peer/*` is documented `experimental`. `GET /api/status/identity` adds the `session_move/1` capability. Start, confirm, cancel and dismiss accept only the controller's local operator; status and the open list accept a remote device with `sessions:operate`, including a browser on a hosted route (read only).
- **Extensibility / hooks / config:** events `session.move.requested`, `session.move.progress`, `session.move.committed`, `session.moved`, `session.move.failed`, `session.move.writers_changed` and transcript marker `transcript_marker.session_moved`. No veto hook and no extension SDK change. New global `[session.move]` keys (`max_bundle_bytes`, `max_transcript_bytes`, `retention`, `phase_timeout` 1m–15m, `writer_stop_timeout`, `clone_root`, `ignored_regenerable`), exposed through `compozy__config_*`, user scope only, restart-required. Compozy Cloud publishes `signing_jwk` and `signing_kid` (the public computer link key) in the account computer list. A Cloud deployment without them refuses every move with `move_source_key_unavailable`.
- **Workspace data isolation:** the target session belongs to the target profile chosen by the operator or by default (the profile that owns the matched workspace on the target, else the target's active profile). The prepared receipt binds that profile, and the target never writes into another profile or into a workspace with a different `repository_key`. "Add project and move" registers the cloned workspace under the bound target profile. The source keeps its profile stamp and becomes an archived moved session in its own profile. Payloads travel only over the authenticated bridge; ignored files are never sent.
- **User state:** new tables `session_moves`, `session_move_routes`, `session_move_requests`, the `sessions.lineage_kind` CHECK gains `move` (row-preserving rebuild), and a controller checkpoint migration. All are append-only Goose migrations with upgrade coverage (SD-013). No delete targets.
- **Web, docs, official skill and QA:** the web adds the menu and palette action, the move dialog with progress, writers review, the moved banner, the divider, the agent card and the remove-worktree dialog. `packages/site` documents the flow in `sessions/index.mdx` "Continue on another computer", `computers/controller.mdx`, `computers/index.mdx`, `configuration/config-toml.mdx` `[session.move]`, and the generated CLI pages (Cobra `Long`/`Example`). `skills/compozy/references/{runtime-operations,native-tools,computers,configuration}.md` add the agent rule (propose, never start). `COPY.md` §6 "Session Move to Computer Terms" and the glossary "Moved session" entry name the strings. QA scenario `ET-session-move-to-computer` covers the laptop + devbox walk.

- **Preflight recovery (2026-12-13).** The experimental peer inspection includes reachable shallow boundaries and paths between candidate commits when present. CLI, HTTP/UDS and native moves share the same target-specific history check and refusal codes. The Web dialog reuses the source computer’s existing side chat, subagent and child session actions after explicit confirmation. While the dialog is open, it rechecks a queued-input refusal until the queue drains. Stopped spawned children retain their checkout binding. The source includes their remaining processes in the same-checkout writer review. The move gate checks the hierarchy within one workspace and profile and prevents descendants from restarting during transfer. Root aliases carry no extra grants. The Go SDK includes the optional ShallowRoots and ShallowParents fields on MoveEstimate. No changes to operator authority, config, hooks, extension SDK, persisted state or official skill commands. See the sessions guide and `ET-session-move-to-computer` steps 19–22.

## Transcript components

- **Extension contracts (experimental):** The manifest adds `resources.transcript.components`
  and `resources.tools.<tool>.result_component`. `transcript.component_provider` negotiates
  `component/render`. Live components use `view/open` with `surface: "transcript"`. The v1 block
  contract and its compatibility floor ship in the Go, TypeScript and React SDKs.
- **HTTP / UDS and OpenAPI (additive):** Extension component list and preview routes, the session
  component library, resolve, action availability and execution, and the session-scoped live
  routes (`…/components/{block_id}/live`). Live frames carry `available_action_ids`. Remote
  sessions use `/c/{computer_id}`. The served web app CSP allows `https:` images.
  The daemon redacts bound secrets in text and hides numbers under sensitive keys in live frames,
  saved snapshots, and component previews. It preserves schema keys, discriminators, and ordinary
  numeric values.
  It sends the full redacted block when an incremental patch would expose a secret or no longer
  match the published block.
- **CLI and native tools:** `compozy extension components` lists and previews components.
  `compozy extension init` and `compozy__extensions_init` offer the two component templates.
  `compozy__session_prompt` results accept the `component` sender origin. `compozy__observe_metrics`
  adds render and action counters.
- **Config:** `[session] component_catalog` controls the agent-facing component catalog section.
- **Workspace and user data:** SQLite migration `00013` adds the `component_blocks` side table.
  Blocks are scoped to one session. Reads, resolves and actions authorize the session's workspace,
  including the User scope.
- **Web, docs and official skill:** The transcript renders component blocks, agent `openui` fences,
  actions, send-to-session and live cards. The site reference, the extension manifest reference,
  the glossary and `skills/compozy/references/extensions.md` document the contracts.
  `ET-transcript-components` records the integrated verification journey.

## Loop execution substrate and Tasks removal (v0.9.0; `.compozy/tasks/loop-substrate/_spec.md`)

- **User state & SQLite upgrade (SD-013):**
  - Automatic atomic copy-then-swap SQLite upgrade under an exclusive lock: stages the migrated database in `$COMPOZY_HOME/upgrade/compozy.db`, writes an owner-only (`0600`) verified backup to `$COMPOZY_HOME/backups/compozy-<schema>-<ts>.db` with a `.ok` marker (plus optional matching `.telemetry.db` backup), excludes `backups/` from support bundles, and exposes `database_upgrade_pending`/`database_upgrade_in_progress` in `GET /api/status` and desktop bootstrap.
  - All 17 historical Task tables are retained read-only as an archive (zero silent data drop) and exported offline via `compozy tasks-archive export --out <path|-> [--workspace --profile --all-profiles --force]` across 10 JSONL record kinds with claim-token redaction.
  - Permanent load-boundary preservation with zero file rewrites for saved `config.toml` (`[task]`, `[autonomy]`, `[roles.coordinator]`), `AGENT.md` (`compozy__tasks`/`compozy__autonomy`/`compozy__task_*`), hooks (`task.*`/`coordinator.*`), extension manifests (`tasks/*`/`task.read`/`task.write`), `job.task` automations (loaded disabled as `retired_target`), window snapshots (`tasks`/`scheduler` -> `session`), and historical `coordinator` sessions (readable, non-resumable). Repository `.compozy/tasks/*` spec files are untouched.
- **CLI, HTTP/UDS, and OpenAPI/SDK contracts:**
  - Added `compozy loop executions`, `compozy loop execution show|result [--output <path>]`, bulk quarantine recovery `--reason [--limit --note]` on `compozy loop node {requeue,cancel,amend}`, and `compozy tasks-archive export`.
  - Added `/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions`, `/executions/{execution_id}`, `/executions/{execution_id}/result`, `POST .../nodes/{requeue,cancel,amend}`, `GET /api/loop-executions`, `GET /api/loop-executions/summary`, `GET /api/sessions/finished-summary`, and `GET /api/loop-nodes?attention=true`.
  - Retired `compozy task` (hidden stub exiting 1 with migration pointer), `compozy scheduler backlog`, `paused_task_count`/`starved_run_count` from scheduler status, and all Task/Coordinator/Scheduler-backlog HTTP/UDS routes (`410 Gone`, code `task_surface_removed`). OpenAPI, TypeScript SDK, Go SDK, and CLI reference docs regenerated.
- **Native tools:**
  - Removed all 27 `compozy__task_*` tools and toolsets `compozy__tasks` and `compozy__autonomy`; stored agent/session references drop at load with a warning.
  - Added 5 tools to `compozy__loops` (now 34 tools): `compozy__loop_executions`, `compozy__loop_execution_result`, `compozy__loop_nodes_requeue`, `compozy__loop_nodes_cancel`, and `compozy__loop_nodes_amend`.
- **Extensibility, hooks, and watch events:**
  - Added 9 sync-eligible `loop.execution.*` hooks (`enqueued`, `pre_claim`, `claimed`, `lease_extended`, `lease_expired`, `lease_recovered`, `released`, `completed`, `failed`) with matchers `agent_name`, `workspace_id`, `loop_run_id`, `loop_name`, `node_id`. Retired `task.*` and `coordinator.*` hooks and matchers (`task_id`, `run_id`, `workflow_id`, `coordinator_session_id`, `autonomy`); retired `task.run.pre_claim` hooks surface an operator Needs you safety notice skipped by Clear all until individually dismissed.
  - Watch-events subscriptions moved to `loop.{terminal,node.terminal,execution.completed,execution.failed}` (`event.execution_id`), `automation.run.{completed,failed}`, and `event.post_record`; retired Task/Coordinator watch events and `event.task_id`/`event.payload.task_*` fields fail lint (`watch_event_retired`/`watch_field_retired`) and quarantine upgraded nodes for amend/cancel.
  - Retired Extension Host API `tasks/*` (`host_api_retired`, manifests load with warning) and `task.read`/`task.write`; added `loops/executions/{list,get,result}` under `loop:read` (bound to the extension's trusted profile and workspace, excluded from `compozy mcp serve`).
- **Configuration:**
  - Added `[loops] max_active_executions_per_workspace` (default `16`, `0` disables, restart-required, `@user` exempt) with automatic per-layer fallback from saved `task.orchestration.max_active_runs_per_workspace`.
  - `[task]`, `[autonomy]`, and `[roles.coordinator]` are permanently recognized and ignored without rewriting `config.toml`; active `[roles]` roster retains `auto_title` only.
- **Workspace and profile data isolation:**
  - `loop_executions` carry immutable profile and workspace ownership checked against the owning Loop run; foreign profile/workspace reads return `loop_execution_not_found`.
  - Claims respect profile archive/lifecycle eligibility; `compozy tasks-archive export` is profile- and workspace-scoped; `internal/profile` delete plans inventory `archived_task_records` and workspace/profile deletion purges only that scope's archive rows.
- **Web, Docs, and Official Skill:**
  - Removed Tasks app, scheduler backlog UI, Tasks dock/palette entries, and Task Home zones; `/tasks` redirects to `/sessions`; added `LoopExecutionSheet` (with paged result viewer and Save to file), bulk quarantine recovery UI, `upgrade_quarantine` pause banner, and Home Outcomes/Finished today/Needs you Loop backing.
  - Updated `MIGRATION_GUIDE.md` and `packages/site/content/docs/migration/index.mdx` (identical body parity verified by `scripts/verify-migration-guide-parity.sh` / `make migration-guide-check`, which strips the required Fumadocs YAML frontmatter from `index.mdx` before diffing against `MIGRATION_GUIDE.md`) with the `v0.9.0` upgrade and rollback section (including the three-bucket `compozy.db.telemetry.db` rollback matrix: `>= 00191` untouched, `<= 00190` Bucket 1B pair restore, `<= 00190` Bucket 1A removal); retired `packages/site/content/docs/autonomy/` and `worktrees/task-isolation.mdx`; added `loops/executions.mdx` and moved `sessions/safe-spawn.mdx`; updated nav, redirects, landing/pricing copy, and site contract tests.
  - Rewrote `skills/compozy/SKILL.md` and references (`tasks-and-orchestration.md`, `loops.md`, `native-tools.md`, `runtime-operations.md`, `configuration.md`, `extension-authoring.md`, `extensions.md`, `agent-definitions.md`, `window-management.md`, `tools-and-skills.md`, `worktrees.md`, `computers.md`, `profiles.md`, `app-sdk.md`).
- **QA:**
  - Deleted 75 pure Task, Coordinator, Task-UI, and Scheduler-backlog scenarios (`TA-001..020`, `TA-022..043`, `TA-045`, `TA-049..051`, 23 named `TA-*`, `ET-web-tasks-mode-url`, `MS-web-task-editor-window-modal`, `LP-task-rollup-wakes-loop`, `LP-cancel-restart-recovers`, `RT-033`, `RT-home-approve-from-dashboard`).
  - Updated 34 mixed scenarios across Automations, Scheduler, Home, Bell, Loops, Roles, Profiles, Native Tools, Redaction, Subprocess Health, Boot Upgrade, Retired Canary, and Site SDK.
  - Added `docs/qa/scenarios/RT-upgrade-loop-substrate-retirement.md` covering real-home copy-then-swap upgrade, restore rollback, load-boundary preservation, `tasks-archive export`, Loop execution inspection, bulk quarantine recovery, and Tasks removal verification.

## Outside-collaborator bug batch (#2154, #2147, #2139, #2135, #2134, #2125, #2091, #2087, #2086, #1969; Refs #1813, #2012)

- **HTTP / UDS & OpenAPI contracts (additive only):**
  - `GET /api/status/identity` (`daemon.os`) and `GET /api/status` (`daemon.os`) expose the daemon OS (`runtime.GOOS`) so native Windows browser and desktop clients resolve `C:\...` transcript file links instead of rendering `[blocked]` (#2154).
  - Settings section `GET` responses (`revision`) and apply responses (`revision`) expose deterministic `sha256:...` revisions; all section update bodies (`PATCH`/`PUT`) accept optional `expected_revision` and return `409 Conflict` (`code: "settings_stale"`, `current_revision`) on concurrent-write mismatch (#2135). Omitting `expected_revision` remains accepted for one release with an HTTP `Warning` deprecation header (SD-013; scheduled for removal in `v0.10.0`).
  - OpenAPI and generated Go/TypeScript SDKs co-ship via `make codegen`.
- **Configuration, CLI, and native tools:**
  - `[agents.heartbeat].triage_provider` (additive, empty by default) lets operators route read-only proactive checks to a supported provider without changing the main session provider, while keeping `agy` and `muse` fail-closed for native read-only triage (#2086).
  - `compozy__config_*` exposes `agents.heartbeat.triage_provider`.
  - Hosted MCP proxy defers non-core `compozy__*` builtins for `agy` routes (`--defer-builtins`) without altering `tools.hosted_mcp.tool_list_threshold`, keeping `compozy__subagent_delegate`, `compozy__skill_view`, `compozy__tool_search`, and core tools inside Antigravity's tool-definition budget (#1969), and daemon MCP approval/enablement/catalog updates immediately wake background MCP discovery (#1813).
  - Automatic session provider default resolves cleanly using scoped vault/env/cwd readiness inputs instead of failing with `500` (#2125); global always-on instances resolve workspace context cleanly without `workspace.resolve.error` (#2087); Windows desktop bootstrap rejects stale unowned runtimes and prefers bundled runtime over stale npm-global binaries (#2134); Antigravity usage collector reports Gemini quota windows (#2139); Codex ACP elicitation suppresses spurious extra note cards and delivers answers cleanly (#2147); Linux AppImage installs hicolor icon and sets `BrowserWindow` icon (#2091).
- **Compatibility, user state, and isolation:** no SQLite schema changes or destructive migrations; all user state, profiles, workspaces, and existing config files upgrade losslessly (SD-013). No hooks or extension SDK breaking changes.
- **Web, docs, official skill, and QA:** Web Settings editors capture the base section revision at first edit and surface `settings_stale` conflicts with **Reload latest** and **Reapply changes** actions (including Layouts and Shortcuts); `packages/site/content/docs/configuration/config-toml.mdx`, `skills/compozy/references/{configuration,agent-definitions}.md`, and `docs/qa/scenarios/{APP-open-transcript-paths-in-editor,MS-web-settings-takeover-redesign,RT-agy-acp-provider}.md` are updated.

## Composer agent switch — 2026-12-05

- **Web:** the session window composer row starts with an agent picker over on-demand agents. Choosing another agent arms a switch; the next send calls the existing `POST …/continue` with that `agent_name` and the typed `message`, and the child replaces the source in the same window. The source is never mutated (continue/fork ADR-001). `/side` keeps first claim on the composer submit. Remote computers, always-on mains, archived and non-user sessions get no picker.
- **Native tools / CLI / HTTP / UDS / hooks / config / extension SDKs:** no change. The feature reuses the continue route, its DTO and its idempotency receipts; `compozy__session_continue` stays the agent surface.
- **Workspace isolation and data:** no change. The agent catalog read uses the window's workspace and profile scope; the child is created by the daemon's continue path.
- **Docs, QA and official skill:** `sessions/index.mdx` gains "Switch agents from the composer"; `COPY.md` §Session Continue & Fork Terms names the strings; `ET-web-session-continue` step 16 covers the journey. `skills/compozy/` is unchanged: agents already continue sessions through `compozy__session_continue`.
## Deep backend & frontend performance follow-up (GH-2142)

- **SQLite and storage:** per-`driver.Conn` bounded LRU prepared-statement cache for `globaldb` and `sessiondb`, tuned SQLite `cache_size`/`mmap_size`, and additive lossless migration `00236_schema.sql` adding six read indexes (`sessions`, `session_input_admission`, `tasks`). No table columns or data shapes change; rollback/upgrade remains lossless (SD-013).
- **Catalog, attention, redaction, and transcript paths:** board/inbox/attention reads avoid redundant count/branch/subquery work; catalog scans avoid duplicate lineage/runtime re-validation; secret redaction caches encodings and pre-filters binary/token patterns with corpus short-circuiting on unrelated secret rotations; canonical transcript append/decode reuses decoded payloads and avoids redundant JSON re-marshaling and tail event scans.
- **Hosted MCP, daemon watchers, workspace resolver, and process scan:** single-tool dispatch resolves native and owner-filtered MCP tools directly without full catalog rebuilds; read-only hosted projection reads avoid full cache-hit deep clones; idle supervision and heartbeat checks share per-tick contexts and stat-cached file digests; workspace identity and agent config reads reuse validated `filesnap` entries under read locks; process attribution memoizes ancestor chains and pre-filters environment markers.
- **Web and `@compozy/ui`:** Sessions board and list deduplicate provider/model/agent catalog observers at container scope; closed card tooltips/menus mount lazily on interaction; `useDocumentTheme`, `useRelativeTick`, and `useResolvedCodeTheme` share singleton observers/timers; static `AgentAvatar` SVG data URIs cache by appearance/state/theme/size; `FocusedSessionControlsHost` gates idle list queries on dialog open; catalog rename debounce tightens to 25 ms; transcript delta merge/structural sharing fast-paths tail updates; streaming `CodeBlock` retains highlighted prefix lines; closed shell overlays and emoji picker lazy-load with vendor chunk splitting; global `optimizeLegibility` is removed.
- **Public surfaces, isolation, docs, and official skill:** no CLI verbs/flags, HTTP/UDS routes/DTOs, hooks, extension SDKs, config keys, `compozy__*` IDs, or workspace isolation boundaries change. `docs/qa/scenarios/` behavior contracts remain unchanged; paired CI benchmarks (`workspace-profile` and `board-profile`) verify the changes against `423f3fd79`.

## Daemon CPU during workspace lookup and hosted MCP projection (GH-2142)

- CLI workspace resolution, edit, and remove request the registration. Workspace info requests the full detail for the selected profile.
- Registration reads validate the root and workspace identity without loading runtime config, agents, or skills.
- The exact-ID session read accepts `skip_mcp_summary=true`. CLI identity and routing reads keep the same session, profile, and triage visibility checks.
- Heartbeat recovery selects eligible configuration rejections before it reads the scoped model catalog. The database schema stays compatible.
- HTTP and UDS accept the optional `registration_only` query on workspace detail. The default response and the remote computer route retain their existing contracts.
- HTTP and UDS accept the optional `include_sessions` query on workspace detail. The default is true and keeps the response unchanged. With `false`, the daemon skips the session read. The web app sends `false`.
- Full detail applies the selected profile to SQLite and live sessions before metadata hydration. It reuses scoped ancestry and consults durable ancestry for missing parents.
- SQLite reuses prepared statements across scoped session relationship reads. A counted empty task page returns directly from the same read transaction.
- Empty board pages skip branch and family reads. Pages with overlapping roots load each member's links and branch once.
- Branchless families keep pending input on its owning session. A forge read with zero keys skips SQLite.
- Catalog rows decode and validate lineage permissions once. Legacy coordinators retain their stored tool and server limits.
- Transcript display applies claim removal and secret redaction to one decoded JSON document. Replay retains large numbers and public identifiers.
- Process notifications read stored session identity. Terminal scans share owner lookups within one scan.
- The Sessions board and list share current and pending runtime catalogs on the owning computer. Root cards skip the creator lookup.
- A committed manual rename sets the optional `name_changed` flag on the existing catalog upsert. The scoped stream retains its replay cursor.
- Web refreshes mounted local pages that contain the renamed session. The normal catalog read reconciles search membership, sort order, and counts.
- The paired Chromium exercise measures six external renames and counts catalog reads for 35 seconds with 100 completed cards mounted.
- Hosted native tools and external tools use one registry index per projection. Current availability, authorization, and redaction still determine the advertised tools.
- Session MCP status counts discovered and callable tools by server from the same registry read. It reuses the advertised catalog for runtime comparison.
- The change preserves user data, config, hooks, extension APIs, Web consumers, and the official skill. The generated SDKs expose the optional read parameters and catalog event field.
- Catalog-wide and per-server digests use the same tool identity and schema inputs. Bound sessions keep their existing revision across the upgrade.
- QA coverage includes MS-workspace-resolution-chain and the hosted MCP projection and redaction suites. The paired daemon exercise checks external tools on every live session.

## Windows desktop distribution — 2026-11-04

Production signing reuses the organization Azure identity. Repository access to the existing `AZURE_*` secrets and the public endpoint/publisher variables must be available before a signed release.

Owner: Windows desktop implementation, branch `feat/windows-desktop`.

- **Native tools / CLI / HTTP / UDS:** no verbs, flags, DTOs, routes or tool IDs change. The existing
  `app` commands use authenticated same-user named pipes on Windows; Unix control is unchanged.
  `app.sock` is private Windows pipe discovery metadata. App update planning selects the x64 NSIS
  asset. Standalone Windows runtime updates retain their existing manual replacement contract.
- **Extensibility / hooks / config:** no new configuration or extension contract. Native Windows
  providers inherit the launch environment; install Git and provider executables separately.
- **User state / isolation:** no migration or persisted shape change. NSIS is per-user, never deletes
  the runtime home on uninstall, and respects existing `COMPOZY_HOME` boundaries. Windows desktop
  directories establish owner/SYSTEM/Administrators DACLs before writing tokens and metadata.
  Recreated directories reapply protection; the control pipe permits only the owner and corrupt
  discovery metadata recovers without discarding a valid live endpoint.
  Bootstrap and update journals reuse the existing Windows-capable directory flush helper.
- **Release:** Windows installer and blockmap join exact inventory, checksums, channel publication,
  signed build and native smoke lanes when `WINDOWS_DESKTOP_RELEASE` is `true`. The gate is off
  by default. Generations without Windows omit `latest.yml`. Repair binds the remote Windows
  installer to the restored feed's SHA-512. No released asset is rewritten.
- **Web / Docs / official skill:** the existing daemon-served product UI is reused. Installation,
  release operations and `skills/compozy/references/desktop.md` explain the Windows workflow.
  The site and updater use the published installer asset to determine Windows desktop availability.
- **QA:** `APP-app-auto-update` and `APP-desktop-runtime-bundle-coherence` gain Windows variants.
  Native CI covers installer/update/uninstall and isolated runtime/control behavior. Local focused
  checks and cross-compilation do not substitute for the Windows CI run.

# Compozy Change Impact

## Global time zone and agent clock (GH-2126)

- **CLI / native tools:** `compozy config get|set|unset defaults.timezone` and `compozy__config_*`
  accept the new key at user scope only; a profile or workspace write is refused with `--scope user`.
  Both zone keys validate the written document's own value before layers merge, so a valid higher
  layer cannot hide an invalid user value. `config get automation.timezone` keeps reporting the
  effective schedule zone (`UTC` for a config without either key), translated in the admin projection.
- **HTTP / UDS:** additive only. `/agent/context` gains optional `clock`; `GET|PATCH
  /api/settings/general` gains optional `config.timezone` (omit keeps, `""` clears) and
  `runtime.host_timezone`; `/api/settings/automation` keeps `config.timezone` as the effective zone
  and gains `config.timezone_inherited` (true clears the override on update) and
  `runtime.inherited_timezone`. An older client that sends back an unchanged zone keeps it inherited;
  a different zone becomes the override. OpenAPI and generated clients co-ship.
- **Configuration and compatibility:** `defaults.timezone` is restart-required like `defaults.*`: the
  agent clock and schedules both pick it up when the daemon restarts. A profile or workspace overlay
  value is ignored with a warning.
  Schedules resolve `automation.timezone`, then `defaults.timezone`, then `UTC`; agents resolve
  `defaults.timezone`, then `automation.timezone`, then the host zone, then `UTC`. New user configs
  write `defaults.timezone`; existing files are never rewritten, so no schedule shifts on upgrade.
  Hooks and extension contracts are unchanged.
- **Isolation:** the zone is user-scope config read from the daemon's active config; no workspace or
  profile data crosses scopes.
- **Web, docs, official skill:** Settings › General gains Time zone; Settings › Automation shows the
  inherited zone and clears overrides with the shared `TimezonePicker`. The config reference,
  automation schedules page, and `skills/compozy/references/{configuration,tools-and-skills}.md`
  describe the keys and the clock block. QA owner: `TA-web-automations-shell-entry`.

## Loop monitor waits (`wait.params.monitor`)

Owner: native Loop wait implementation, branch `spec/monitor-wait`.

- **Native tools / CLI / HTTP / UDS:** no new tool, verb, route, or DTO. `kind: wait` accepts a fourth
  discriminator, `params.monitor`, with kinds `terminal`, `timer`, `pull_request`, and `session`. The
  resumed output is a uniform JSON envelope (`kind`, `status`, `reason`, `observed_at`,
  `elapsed_ms`) plus the kind object; `pull_request` reuses the `session pr --refresh` payload.
- **Extensibility / hooks / config:** no hook or config change. The extension `watch-source` and the
  session `compozy__monitor_create` path keep their current contracts; `wait.for`, `wait.until`, and
  `wait.event` are unchanged.
- **User state / isolation:** migration `00239_schema.sql` adds nullable `monitor_spec_json` and the
  `monitor` kind to `loop_node_waits`, preserving every existing row. The daemon observes only the
  run's workspace/profile through existing terminal, session, and pull request readers. Terminal
  screens stay untrusted. Limits are per run (8), workspace (64), and daemon (256).
- **Web / Docs / official skill:** the loop reference documents the discriminator, kinds, deadline
  requirement, envelope, and fail-closed causes. The external `create-pr` catalog loop is
  operator-owned outside this repository; the documented replacement pattern drops the agent waiter
  and reads `pull_request.checks.state`.
- **QA:** `docs/qa/scenarios/LP-durable-wait-restart.md` gains the restart re-arm and expiry steps.
  Unit/store suites cover the linter, coordinator intent, runner resume/cancel/caps/boot, watchers,
  parked listing, and expiry routing. No live scenario lab was walked in this session.

## Sessions by computer

- **CLI, HTTP, and UDS.** `compozy config get|set shell.sessions.computers` manages the global default.
  `GET|PATCH /api/settings/shell` adds optional `config.sessions.computers` on both transports.
  The OpenAPI document and the Go and TypeScript SDKs include the enum.
- **Native tools.** `compozy__config_get`, `compozy__config_set`, and `compozy__config_list` expose the key.
  Existing remote session, folder, and project tools accept `computer`. Window choices stay in the Web.
- **Configuration and compatibility.** `shell.sessions.computers` uses the live lifecycle.
  Its default is `separate`. The daemon writes this key only when explicitly set.
  An older daemon that predates the key rejects an explicit entry. The Web writes window state only.
  The window state normalizer reads older data without a migration. An unset layout follows the config.
  An unset computer scope starts at **All computers**. Hooks and extension contracts keep their current shapes.
- **Isolation.** The controller keeps remote rows, folder layouts, and facets in memory.
  It stores the window's computer ID and layout as view state. Sign-out and account switch clear the remote
  cache and reset the scope. The remote daemon checks the device's scopes and owns remote writes.
  Folders stay on one computer. Remote reads use the remote computer's profiles.
- **Web, docs, and official skill.** **Separate** is the default computer layout.
  The List and Kanban docs describe the layout, scope, folder ownership, and counts.
  The global key and window behavior appear in the config reference and the official skill.
  QA owners are `ET-web-sessions-by-computer-list`, `ET-web-sessions-by-computer-kanban`, and
  `RT-sessions-by-computer-states`.
- **Remote version gate.** The controller checks protocol range overlap in `internal/computers/supervisor.go`.
  Remote Computers first advertised protocol 1 in `d4179ebe9`. That revision already implements the
  catalog and facets filters, profile selectors, and the five `facets.board` counts used by the views.
  The existing range of 1 through 1 covers these reads. `RT-computers-operator` covers the remote path.

## Hosted route TLS readiness (GH-2061)

- **CLI / HTTP / UDS / native tools:** the existing host and controller status fields report public TLS failures. The host uses `retrying` and its existing diagnosis text, and the controller uses `needs_attention` with `hosted_route_tls_failed` when the TLS failure is the most specific connection error. The JSON and OpenAPI shapes are unchanged.
- **Compatibility and isolation:** assigned hostnames, tunnel records, and entitlement checks are preserved. The probe sends no credentials and checks the returned computer ID and tunnel root. No config, extension, hook, or workspace boundary changes.
- **Web / docs / official skill:** existing status views render the diagnosis. The remote host, controller, deploy runbook, and official Computers skill document it. `TestDaemonHostedRoute` and QA scenarios `RT-computers-operator` and `RT-computers-webhook-ingress` cover status and the gated ingress URL.
- **Billing renewal:** `TestDaemonBilling` and `RT-computers-billing` check that the retained hostname returns to `ready` after renewal.
- **DNS during provisioning:** the host retries a negative DNS answer through Cloudflare's public resolver. This applies only to the HTTPS readiness probe. `TestHostedProbeDescriptor` checks the fallback and hostname verification. `RT-computers-webhook-ingress` checks binding after readiness.

## Antigravity (`agy`) provider usage collector — 2026-11-27

Owner: branch `feat/agy-usage-collector`.

- **Runtime / native tools / CLI / HTTP / UDS:** new `agy` collector reads the Antigravity CLI's
  macOS Keychain login (`gemini`/`antigravity`, go-keyring encoding) through the existing
  `security` reader and background metadata gate, then Google's `retrieveUserQuotaSummary`.
  Buckets become percent-only Session/Weekly windows per model group. No DTO, OpenAPI, SDK, native
  tool ID, or migration change: `agy` rows move from `unsupported` to real statuses, and the CLI
  consent hint is printed per Keychain provider.
- **Config / security / isolation:** `provider_usage.providers.agy.keychain_access` (default
  `false`) joins the claude key; any other provider still rejects the key, now with
  `is only valid for agy or claude`. Native config tools still refuse every `keychain_access`
  path. Revocation clears per provider. The collector never refreshes or writes the CLI's token,
  sends a transparent `antigravity compozy-provider-usage` User-Agent, and refuses agy aliases
  (one machine-wide login) and non-macOS hosts as `unsupported`. A missing CLI also reports
  `unsupported`, with installation guidance. Profiles keep their own routes.
- **Web / docs / official skill:** Settings shows one Keychain consent row per Keychain provider;
  the usage row's **Allow** saves the row's provider. `agents/provider-usage`, `config-toml`,
  `skills/compozy/references/{runtime-operations,configuration,native-tools}.md`, and
  `APP-provider-usage-tray` cover the agy branch. No hook or extension surface.

## Live CLI shell-completion values (2026-11-26)

- **CLI/HTTP/UDS.** Additive value completion on the existing `compozy completion <shell>` output for
  session IDs, workspace refs, agent names, providers, models, profiles, task and task-run IDs, loops,
  automations, worktrees, session and workspace folder IDs, extensions, computers, vault refs and
  toolsets, plus the `--workspace`, `--profile`, `--agent`, `--provider`, `--model`, `--folder`,
  `--session`, `--task`, `--job-id`, `--worktree`, `--extension`, `--computer`, `--vault-ref`,
  `--toolset` and `--output` flag values. No verb, flag, route or DTO changed; generated CLI docs are
  unchanged. `provider models set` completes models only when a provider is already typed.
- **Native tools.** None.
- **Extensibility, hooks and config.** None; no config key, hook payload or extension contract changed.
- **State and isolation.** No schema or migration change. Completion performs read-only list calls
  scoped by the explicit `--workspace`/`COMPOZY_WORKSPACE` value or one cwd match under the active
  profile; vault completion exposes refs only. Completion never starts or mutates the daemon.
- **Web, official skill, docs and QA.** No Web change. `docs/adr/0001-dynamic-cli-completions.md`
  records the latency, no-cache and silent-failure contract; the glossary gains "value completion"
  and "completion candidate". QA: ET-cli-shell-completion.

## Extension inputs for subprocesses, setup and dependencies (GH-1845)

- **Native tools.** New `compozy__extensions_setup` (stable): read input state or write missing,
  invalid or `daemon_env` inputs in the caller's trusted instance. `compozy__extensions_info` and
  `compozy__extensions_list` compact results gain an optional per-input `state`.
  `compozy__extensions_install`/`update` refusals list subprocess inputs.
- **CLI/HTTP/UDS.** New `compozy extension setup` and `GET/PUT /api/extensions/{name}/inputs`
  (stable). Install prompts for missing inputs on a human TTY; without a TTY it keeps the `--input`
  guidance and exit code 2. Additive `state`, `input_ids` and `invalid` fields; new code
  `extension_input_overwrite_denied`. Generated OpenAPI and both SDK clients.
- **Extensibility, hooks and config.** `[[inputs]]` env bindings may target author-declared
  `requires_env` (stable) with a `min_compozy_version` floor of 0.7.9; TS/Go SDK `inputs` (stable).
  No hook or config key.
- **State and isolation.** No schema change; subprocess values are instance env bindings in Vault.
  Setup is bound to one extension/profile/workspace instance; agents cannot overwrite set inputs;
  app tokens are denied.
- **Web, official skill, docs and QA.** Installed Setup dialog and missing-inputs notice; Add renders
  subprocess inputs. `extensions.md`, `extension-authoring.md`, `native-tools.md`, site install,
  develop and CLI docs. ET-ext-secrets-binding, ET-web-marketplace-installed-management,
  ET-web-extension-union-install, and new ET-extension-setup-inputs.
- **Dependencies (experimental).** Manifest `[[requires.extensions]]` (`name`, `source`, `ref`,
  `min_version`) behind a 0.7.9 floor. Install and preview gain `with_dependencies` and per-dependency
  `dependencies` consent; preview lists `dependencies` read from the downloaded package (catalog feed
  unchanged); install results carry `dependencies_installed`. Remove and disable gain `force`
  (HTTP/UDS, `compozy__extensions_remove`/`_disable`, CLI `--force`); status gains
  `unmet_dependencies`. New codes `extension_dependencies_required`,
  `extension_dependency_graph_invalid`, `extension_dependency_in_use`. CLI `install
  --with-dependencies` and `--allow-unverified-dependency`; Web Add lists "Also installs" with
  per-dependency trust dialogs. Dependencies install into the dependent's scope and profile.
  A workspace install cannot satisfy a global parent's dependency with a workspace-only copy.
  Acquiring local dependencies requires local install provenance and a relative ref whose real path
  stays within the dependent's source directory. QA: new ET-extension-dependencies and the dependency part of
  ET-web-extension-union-install.

## Authored terminal status on Loop gates (GH-1944) — 2026-11-21

- **DSL.** Gate `on_result` values keep the string action and `{route: node_id}` forms unchanged
  and gain `{action: halt, terminal_status: <state>}`. The synthetic contract gate gains
  `contract.on_result` with the same grammar; `{route: node_id}` is rejected there because the
  definition-of-done gate has no forward targets. `terminal_status` must be a closed terminal state
  and, when `contract.terminal_states` is declared, a member of that set. Omitting the new keys
  keeps today's behavior (`halt` → `failed`, rejected DoD → `next_generation`).
- **CLI/HTTP/UDS.** `GET /api/loops/runs` and `GET /api/loops/runs/{run_id}` add the optional
  `terminal` object on the run payload (`status`, `cause`, `reason_code`, `gate_id`, `node_id`,
  `message`, `at`), projected from the settled status event. `loop status` renders the cause,
  reason, and deciding node; `loop runs` appends the reason to a settled status. The materialized
  `LoopContract` exposes `on_result`. OpenAPI and both SDKs are regenerated. No route or verb
  changed.
- **Extensibility, hooks and config.** No hook, config key, or extension contract changed. Hook
  payloads keep their cause and status vocabulary; only authored gates can now choose `blocked` at
  the gate boundary without a `loop.gate.pre` denial.
- **State and isolation.** No schema or migration change. The terminal projection reads the run's
  own last `status_changed` event under the caller's workspace/profile scope; the settlement path
  still reuses the existing `CoordinatorTerminal` boundary write and `OnBlocked` effect.
- **Web, official skill, docs and QA.** Gate field hints in Web mention the object form;
  `skills/compozy/references/loops.md` documents the grammar, the terminal vocabulary, and the
  read projection. Automation runs keep only `loop_run_id`; they do not project Loop run status,
  so they carry no new field.

## Session facet counts for always-on mains (GH-1897)

- **HTTP/UDS and compatibility.** On `GET /api/sessions/facets`, the existing
  opt-in `exclude_instance_main=true` excludes current mains from every session count.
  The route, parameters, defaults, and response fields are unchanged. Instance attention
  is a separate count. When the flag is set, aggregate User narrowing includes Global
  instances in that count as well. Requests that omit the flag or pass `false` retain
  their existing counts. The generated API reference describes the corrected filter.
- **State and isolation.** No persisted data changes. Project and Global mains are resolved
  within the authorized workspace and profile scope of the session catalog read. Counting
  instance attention still requires list authority for each instance. Flagged session
  pages resolve main IDs without loading instance attention.
- **Web and QA.** Group totals and Kanban columns use the corrected counts through the
  existing Web request. `MS-web-stays-on-placement` covers scoped and aggregate reads.
- **CLI, native tools, hooks, configuration, extensions and official skill.** No contracts
  changed on these surfaces.

## Budgeted hosted MCP tool listing (GH-1869) — 2026-11-19

- **Native tools.** `compozy__tool_search` accepts multi-word queries and ranks results by where
  the words match; every query that matched before still matches. With a positive threshold on the
  Claude ACP bridge, the callable deferred tools returned by `compozy__tool_search`,
  `compozy__tool_list` and `compozy__tool_info` are registered under their real names. Public
  result shapes are unchanged. No new tool id.
- **CLI/HTTP/UDS.** No public verb, route or DTO change. The hidden `compozy tool mcp` bridge
  receives the threshold from the daemon through a private flag, and the private bridge call
  response carries up to 100 discovered tool ids (additive, omitted when empty).
- **Extensibility, hooks and config.** New experimental key `tools.hosted_mcp.tool_list_threshold`
  (default `0`, the full listing as before). Hooks see the same tool calls and results. Providers
  other than the Claude ACP bridge keep the full listing.
- **State and isolation.** No persisted state. Activation lives in one bridge process and is
  limited to tools in that bind's own callable projection; policy, approvals and revocation are
  still enforced per call. The served receipt still carries the digest of the full projected
  catalog. A replacement bind starts from the initial budget.
- **Web, official skill, docs and QA.** Web unchanged. The site config reference,
  `configuration.md`, `native-tools.md` and `tools-and-skills.md` describe the directory, schema
  loading, the refresh-delay message and rediscovery after a relaunch. ET-048,
  ET-compozy-native-tool-invocation, ET-mcp-protocol-interop and
  RT-mcp-hot-activation-next-message carry the budgeted variant.

## Pinned sessions carry their subtree and keep a manual order (GH-1859)

- **Native tools.** `compozy__session_list` `pinned` now includes or leaves out every session a pin
  carries (hierarchy children, their continuations, subagents; not forks or continuations of the
  pin itself), and `sort: "pinned"` follows the manual Pinned order and pages by pin with whole
  subtrees. `compozy__session_reorder` gains `pinned: true` to order Pinned. No new tool.
- **CLI/HTTP/UDS.** The catalog and facets reads apply the lineage-aware filter; `sort=pinned`
  cursors anchor a pin (a previous-version pinned cursor is refused once with
  `ErrListCursorInvalid`). `PUT /api/workspaces/{workspace_id}/session-order/sessions` accepts
  `pinned: true` (excludes `folder_id`); `compozy session reorder <id>... --pinned`. Additive DTO
  field, generated through OpenAPI and both SDKs.
- **Extensibility, hooks and config.** None.
- **State and isolation.** New nullable `sessions.pin_position` (migration 00209), backfilled from
  `pinned_at` order so existing pins keep their order; a new pin takes the top. A reorder needs the
  layout scope's workspace and owner profile, trades only the listed pins' slots, and leaves
  every parent, folder placement, and manual position untouched.
- **Web, official skill, docs and QA.** The Pinned section nests each pin's subtree, counts pins,
  and reorders pins by drag or Move up/Move down where the list reads one pair. The native tool
  reference, sessions guide, generated CLI docs, release note, and ET-web-session-list-pinned
  describe the new rule.

## Built-in extension permanent removal and restore — 2026-11-18

- **Native tools.** `compozy__extensions_restore` (mutating, `{"name"}`, write authority; result is the
  `extension restore -o json` payload) and `compozy__extensions_removed_list` (read-only, `{}`; result is
  the `extension removed -o json` payload) are registered with policy and result views. No tool removes
  a built-in permanently: `compozy__extensions_remove` gains no `permanent` input, and permanent removal
  requires operator scope, so agent sessions are denied.
- **Extensibility, hooks and config.** Public surfaces are additive: `extension remove --permanent`,
  `extension restore` and `extension removed`; `DELETE /api/extensions/{name}?permanent=true`,
  `POST /api/extensions/{name}/restore` and `GET /api/extensions/removed-builtins` over HTTP and UDS; the
  remove response gains `permanent` and `tombstoned_at`. Built-in manifests, hooks, extension SDK contracts
  and extension APIs are unchanged. Generated OpenAPI and TypeScript types co-ship through codegen. No
  config key is added, removed or changed: the tombstone is registry state.
- **State and isolation.** New table `extension_builtin_tombstones` (migration `00209`, additive, keyed by
  name, no foreign key to `extensions`). It is global to the daemon home, as bundled rows are global, not
  per profile or workspace. Permanent removal commits the row delete and the tombstone in one transaction.
  Restore clears the tombstone under the package mutation lock and writes it back when enrollment fails,
  unless a partially enrolled row cannot be removed: then the row stays, no tombstone is written, and the
  error is `extension_restore_failed`, so a row and a tombstone never coexist for one name. The rollback runs
  detached from the caller's cancellation with a 15-second budget, so a canceled restore still writes the
  tombstone back.
  Boot and restore never touch a non-bundled row under the same name. An explicit install keeps the
  tombstone in place (Q2 a). Input and secret values follow plain `remove` (Q1 a). Tool-policy trust follows
  row presence, so a tombstoned built-in grants none. Extension MCP overrides (`extension_mcp_overrides`) are
  kept by permanent removal and restore (Q1 b): neither path deletes them, which matches keeping user data by
  default and plain `remove`.
- **Errors and compensation.** New code `extension_removal_compensation_failed` (HTTP 500, category
  `extension`, additive in `diagnosticcontract`). It answers a removal whose compensation failed after the
  row delete: `ErrExtensionRemovalCompensationFailed` is the generic sentinel from `RemoveManagedExtension`,
  and `ErrExtensionBuiltinRemovalCompensationFailed` wraps it for every permanent-removal compensation failure.
  A failed compensation first returns the built-in to its removed state (no row, no install directory, tombstone
  recorded), so the built-in sentinel's diagnostic suggests `compozy extension restore <name>`; the
  generic one suggests `compozy doctor`. Decision (review round 01, F1, option a): the removal and its
  tombstone stay committed after a failed compensation, and the code reports it, rather than rolling back
  silently. Safety Invariant 1 in the spec records this. Install conflicts (`install`, local install,
  marketplace install, and restore) now also carry the code `extension_exists` and the operation payload
  with its diagnostic, and stay 409. This is intentional and additive.
- **Web.** The extension remove dialog offers "Remove permanently" for bundled rows only, with the default
  non-permanent. A "Removed built-ins" section lists tombstones with a restore action, and a successful
  restore refreshes the installed list. Visual design belongs to the designer lane; E2E-004 covers the
  browser journey.
- **Official skill.** `skills/compozy/references/extensions.md` adds a Built-in Permanent Removal section,
  routes built-in recovery to restore instead of reinstall, and notes that `--permanent` is not a dev-overlay
  option. `native-tools.md` lists the two new tools and states that no tool removes a built-in permanently.
- **Docs.** `packages/site/content/docs/cli/extension/{remove,restore,removed}.mdx` match the Cobra help, and
  `make cli-docs-check` is clean. `extensions/install.mdx` documents operator-only permanent removal and the
  restore and removed-list tool rows. The glossary entry "Built-in extension" awaits the operator's decision.
- **QA.** `docs/qa/scenarios/ET-builtin-extension-permanent-removal.md` is the operator journey.
  `ET-bundled-extension-trust.md` restart reconciliation mentions tombstones.
- **Compatibility.** SD-013 regime 1 (one additive table) and regime 2 (additive surfaces; non-permanent
  `remove` unchanged). No shim, deletion or ADR; the decisions live in the spec.

## Turn off a configured MCP server (GH-1850, requirement 10)

- **Native tools, CLI, HTTP and UDS.** MCP list and status reads expose off definitions. The
  session MCP list returns `off` and a reason. `mcp disable` and `mcp enable` share the scoped,
  owner-qualified settings route and generated client contract. Both explicit checks skip off servers.
- **Config, persistence and extensibility.** `disabled` is additive in TOML and JSON. Existing
  files default to on. Extension allocations add a default-on persisted switch without rewriting
  manifests or changing hook contracts. Published agent and skill servers use a local preference
  keyed by declaring file or extension instance. Definition digests and credential owners exclude the switch.
- **Workspace and profile isolation.** Resolve the effective source before testing its switch.
  An off workspace definition keeps its precedence, and the change targets the declaring scope.
- **Web, docs and official skill.** Settings shows the switch and neutral Off status. The session
  composer shows the reason. MCP docs and the official skill cover supported selectors, activation,
  and checks. The Settings, session, CLI and next-message QA scenarios include the off/on walk.

## Session list expansion depth menu (GH-1846) — 2026-11-18

- **Native tools and CLI/HTTP/UDS.** No route, DTO, CLI or `compozy__*` tool changes.
- **Extensibility, hooks and config.** No hook, extension or config key changes.
- **State and isolation.** The per-window `foldAll` in the browser-local sessions sidebar store gains
  a `groups` value; stored windows with `collapsed`, `expanded` or no value load unchanged, and an
  unknown value loads as no choice. Windows stay independent.
- **Web, docs and official skill.** The List toolbar's fold button becomes a menu: Expand groups
  (folders and project groups open, child session lists folded, no subagent list opened), Expand all
  and Collapse all, with the current choice checked and named by the trigger. A search still shows
  matching child sessions, and a thread opened by hand stays open. The Kanban head keeps its single
  button. `COPY.md` and `ET-web-sessions-board-card-actions-group-sort` record the walk; the official
  skill does not describe sidebar folds and needs no change.

## Pinned sessions above the session list

Owner: [#1827](https://github.com/compozy/compozy/issues/1827).

- **Native tools.** `compozy__session_list` accepts `pinned: "exclude" | "only" | "include"`
  (default `include`) and the `pinned` sort, which requires `pinned: "only"`; session rows report
  `pinned_at`. No new tool: agents pin through the CLI or HTTP surfaces.
- **CLI/HTTP/UDS.** `POST` and `DELETE /api/workspaces/{workspace_id}/sessions/{session_id}/pin`
  with the Later route's workspace and owner-profile authority; the catalog and facets reads gain
  the `pinned` query parameter and `sort=pinned`. `compozy session pin|unpin <id>` and
  `compozy session list --pinned`. Subagents are refused with `subagent_pin_follows_parent` and
  always-on mains with `session_pin_instance_main`. Additive only; the default filter keeps every
  existing caller and cursor unchanged.
- **Extensibility, hooks and config.** None.
- **State and isolation.** New nullable `sessions.pinned_at` column and partial index (migration
  00206); existing rows read as unpinned. The pin belongs to the session's workspace and profile;
  the filter runs inside the scoped catalog query and over active sessions. Pin and unpin never
  touch `updated_at`, folder placement, or manual order, and a manual reorder keeps hidden pinned
  members at their index.
- **Web, official skill, docs and QA.** The Active session list shows a Pinned section above
  project groups and folders, with Pin to top / Unpin on rows and menus; Archived and Later show a
  pin mark; the Kanban board is unchanged. The native tool reference, the sessions guide, and the
  generated CLI docs describe pins; QA adds ET-web-session-list-pinned and notes the folder slot
  rule in ET-web-session-folders-manual-order.

## Run-agent creation under an always-on Loop origin

Owner: [#1851](https://github.com/compozy/compozy/issues/1851).

- **Native tools and CLI/HTTP/UDS.** A Loop started through `compozy__loop_run` from an
  always-on main or its descendant can create its run-owned worker with the effective creation
  profile. Existing session reads expose the worker identity and parent/root lineage. The tool
  schema, routes, DTOs and CLI output retain their current shapes.
- **Extensibility, hooks and config.** Profile resolution before reservation is read-only. Session
  creation still runs its existing hooks and verifies the pinned identity against the final
  profile. Extension contracts and configuration retain their current shapes.
- **State and isolation.** The same instance ceiling narrows tools and runtime authority, and
  the binding uses the effective profile in the originating workspace and profile. Creation
  identity mismatches remain errors. No persisted format or schema changes.
- **Web, official skill, docs and QA.** Existing Web projections and the official Loop reference
  already describe run-owned system sessions and origin lineage. `LP-run-agent-session-lifecycle`
  adds the always-on main and descendant cases. CI owns the managed runtime regression.


## Composer reply answers a pending clarification (GH-1821)

- **Native tools and CLI/HTTP/UDS.** Routes, DTOs and tool schemas keep their shapes. One answer
  rule tightens: a provider select question (ACP `elicitation/create` `oneOf` field) without a
  `<key>_custom` text companion now refuses a text answer with `ErrClarifyInvalid` (HTTP 400; the
  native answer tool's existing invalid-answer error), leaving the question answerable. Before,
  the text was accepted, then declined to the provider and lost. `compozy__clarify` questions still accept text.
- **Extensibility, hooks and config.** No hook, SDK, extension or config key changes;
  `tools.clarify.timeout` keeps its meaning for unanswered questions.
- **Workspace and profile isolation.** The composer answer uses the dock's answer endpoint and
  scope.
- **Web, docs and official skill.** While a clarification is pending, a steer or queue send from
  the main composer answers it as free text. A question that settled first passes the text to the
  next pending question, or to the original send when none waits; a send with files or a refused
  choice-only answer keeps its draft with the reason; a lost acknowledgment is reconciled against
  the live pending list and never re-sent as a prompt. Stopping sessions and interrupt keep their
  behavior. The composer placeholder states the routing. The official skill's clarification note
  documents the choice-only rule. `RT-session-clarification-roundtrip` records the walk.
## Gateway manual 6-digit pairing and device removal — 2026-11-18

Owner: branch `run/gateway-manual-6-digit-pairing-device-removal-backend-a87a1177`.

- **Native tools.** `compozy__gateway` gains the `device_remove` action with required `device_id`
  and a `remove` result envelope; the descriptor keeps its existing risk, permission and redaction
  posture. Existing actions and schemas are unchanged.
- **CLI/HTTP/UDS.** `POST /api/gateway/pairings` adds `manual_code` to the 201 body, and
  `POST /api/gateway/pairings/redeem` accepts `manual_code` while `artifact` becomes optional.
  `DELETE /api/gateway/devices/{id}/record` (`removeGatewayDevice`) is new on HTTP and UDS and
  returns the removed snapshot with `revoked` and `canceled`. The frozen revoke route and payload
  keep their shape. `compozy device remove` and `compozy pair redeem <artifact-or-code>` are added;
  `compozy pair mint` prints the manual code beside the private artifact file.
- **Extensibility, hooks and config.** No config key, hook, extension contract or manifest change.
  Pairing TTL and pending limits are reused as-is.
- **State and isolation.** Manual codes live in a hashed code-to-artifact-digest index inside the
  process-local pairing store, swept and evicted with their entry, and are never persisted. Device
  records still live per profile in global SQLite; removal honors the actor-scoped revoke epoch and
  deletes only after the durable `gateway.device.removed` append succeeds. Revoked rows stay listed
  until explicitly removed.
- **Web, official skill, docs and QA.** The web lane consumes the additive payload fields and the new
  route separately. The native tool reference lists `device_remove`, the gateway quickstart, manage,
  and remote-access pages document the typed code and removal, generated CLI docs include
  `compozy device remove`, and RT-gateway-paired-device records the new backend receipts without
  claiming a product walk.


## MCP OAuth offline access, repair and early renewal

Owners: [#1829](https://github.com/compozy/compozy/issues/1829), [#1830](https://github.com/compozy/compozy/issues/1830), and [#1831](https://github.com/compozy/compozy/issues/1831).

- **Native tools and CLI/HTTP/UDS.** Tool discovery and calls can renew a token shortly before
  expiry. `compozy__mcp_auth_status` and the equivalent CLI and API status surfaces show the
  actual expiry and an actionable diagnostic for an unusable local registration. Credential
  material stays redacted. The existing tools, routes and fields carry these outcomes.
- **Extensibility, hooks and config.** Manual and extension-owned remotes share the OAuth flow.
  Sign-in uses issuer-advertised offline access and honors issuer consent parameters. Extension
  APIs, hooks and configuration shapes stay the same.
- **State and isolation.** Access, refresh and registration state remain bound to the normalized
  target, its definition, client and issuer. Existing SQLite rows and the CIMD compatibility
  loader support renewal in place. Transient failures retain the bound access token and refresh
  grant. Known local registration failures leave stored credentials available for repair.
- **Web, official skill, docs and QA.** Settings uses its existing status and reauthorization
  controls. The MCP configuration guide and official skill describe when renewal or sign-in is
  needed. The ET-api-mcp-oauth-endpoints and ET-web-mcp-status-matrix scenarios cover the same
  outcomes through the existing status fields and controls.

## MCP OAuth refresh for CIMD clients

Owner: [#1828](https://github.com/compozy/compozy/issues/1828).

- **Native tools and CLI/HTTP/UDS.** MCP status reports a usable CIMD registration with a stored
  refresh token as refreshable. Discovery and calls use the existing refresh path with the
  persisted public client ID and keep the granted scopes when a renewal response omits `scope`.
  The status fields, command flags and API routes keep their shapes.
- **Extensibility, hooks and config.** Manual and extension-owned servers share the repair.
  Registration strategy, configuration keys, hooks and SDK contracts stay the same.
- **State and isolation.** The OAuth token registration loader resolves public-client auth for
  new and existing CIMD rows in memory. DCR records keep their stored auth method and reuse rules.
  SQLite rows keep their shape. The target, definition, resource, issuer and scope checks still
  apply. CIMD renewal checks the configured callback URI, and a concurrent client replacement
  cannot send a refresh token with the replacement client ID.
- **Web, official skill, docs and QA.** Settings omits manual reauthorization for expiry alone
  when the token can renew and retains it when the runtime reports a failed refresh.
  The MCP skill reference and the ET-api-mcp-oauth-endpoints and
  ET-web-mcp-status-matrix scenarios cover automatic renewal of new and existing CIMD clients.

## MCP OAuth root protected-resource discovery

Owner: [#1823](https://github.com/compozy/compozy/issues/1823).

- **CLI, HTTP, UDS and Web.** Sign-in and hosted refresh accept either root resource spelling
  during well-known metadata fallback. The authorization and token requests still use the
  configured MCP resource. Commands, routes, and response shapes are unchanged.
- **Native tools and official skill.** MCP status and authentication status retain their tool IDs,
  schemas, and repair instructions.
- **Extensibility, hooks and config.** Discovery uses the existing authorized HTTP client.
  Extension contracts, hook behavior, and config keys are unchanged.
- **State and isolation.** Scope selection, registration and token storage are unchanged.
- **Docs and QA.** ET-047 covers the path-specific 404, root fallback, scoped sign-in, and
  rejection of mismatched resources. The auth adapter suite exercises a local HTTP OAuth server.


## Keyboard-first desktop navigation

Owner: [#1826](https://github.com/compozy/compozy/issues/1826).

- **Native tools.** `compozy__window_open` accepts an optional `insert_edge`
  (`left`/`right`/`top`/`bottom`) beside `insert_tiled`; the daemon rejects it without
  `insert_tiled`, with `stack_target_window_id` or legacy `floating`, or with another value. Tool ids
  and the remaining schema are unchanged. The palette catalog adds `window.split.right`,
  `window.split.down` and `settings.shortcuts`; existing command ids are kept.
- **CLI/HTTP/UDS.** Additive `insert_edge` on the `window.open` payload (OpenAPI enum
  `WindowManagerInsertEdge`) and `compozy window open --edge`, which requires `--tiled` and conflicts
  with `--restore` and `--stack-target`. Nothing is removed or renamed.
- **Extensibility, hooks and config.** `[window_manager.shortcuts]` grammar and every command id are
  unchanged. Defaults change (Option+H/J/K/L focus, Option+; splits, Control+Option+↑/↓ sessions,
  `window.tile.top|bottom` unbound). A stored override that collides with a new default keeps its
  chord on every read (`TolerantEffectiveKeymap`, `EffectiveStoredKeymap`); recording a new colliding
  chord still returns `shortcut_conflict`. Extension defaults keep their bind-if-free rule against
  the new map. Electron global hotkeys accept the canonical `control` modifier.
- **User state.** No schema or migration. Values a user applied from the retired Terminal preset stay
  in `config.toml` and remain valid.
- **Workspace isolation.** Workspace keymaps resolve from the shipped defaults plus the merged global
  and workspace overrides, so a global override never leaks a displaced default into a project.
- **Web.** One chord-eligibility policy for the shell listener and the terminal; Settings ›
  Shortcuts (`/settings/shortcuts`) owns the keymap table and global hotkeys; the Terminal preset
  card is removed; `/settings/layouts?command=` redirects (remove in v0.9.0); the session rail walk
  visits headers and rows in screen order.
- **Official skill, docs and QA.** Updated `skills/compozy` window-management and native-tools
  references, the site shortcut and window-management pages, the release note, and the
  keyboard/settings QA scenarios (Terminal preset scenario retired).
## Pull request monitor check rounds

Owner: [#1807](https://github.com/compozy/compozy/issues/1807).

- **Native tools.** A `compozy__monitor_create` pull request monitor wakes once per observed
  completion round, including later rounds on the same head. Newly failed checks still wake.
  Tool input, output and wake formats retain their existing shapes.
- **Extensibility, hooks and config.** The detector uses the existing forge observations.
  Polling cadence, query budget, extension contracts, hooks and config keys retain their behavior.
- **State and isolation.** The existing cursor stores the completed check total alongside the
  delivered state. Older cursors retain their delivered state and learn the total on their next
  complete read. Workspace and profile scope continue to fence the same forge and wake paths.
- **Web, official skill, docs and QA.** The existing transcript divider renders each new wake.
  The monitor guide, native tool reference and RT-session-monitor-wake scenario describe the
  revised completion rule and the limits of observing reruns between polls.

## Claude Code plugin manifest acquisition

Owner: [#1837](https://github.com/compozy/compozy/issues/1837).

- **Native tools and CLI.** Marketplace search consumes the corrected installability result on
  source refresh. Extension install and update use the existing archive path and the existing
  manifest validation diagnostic when a selected plugin manifest is invalid.
- **HTTP, UDS, Web and docs.** Entry detail and install preview report an invalid plugin manifest
  as 422. Web disables installation for blocked listings and shows the 422 cause in the existing
  detail error view. Source refresh reclassifies previously cached rows. The API reference and
  `ET-agent-plugin-marketplace-install` cover the change.
- **Extensibility, config and isolation.** The archive accepts the official schema in the Claude
  Code layout and the existing adapter normalizes it in memory. Package digest, authored bytes,
  consent, workspace and profile boundaries, hook and SDK contracts, config, and storage formats
  retain their behavior. The official skill reuses the existing Marketplace and install tools.

## Agent Plugin MCP credentials and sign-in

Owner: [#1800](https://github.com/compozy/compozy/issues/1800).

- **Native tools.** Extension MCP discovery can use the owner's OAuth credential or its configured
  header inputs. Existing MCP status and consent tools retain their IDs and schemas.
- **CLI/HTTP/UDS.** The existing extension secrets route and command list optional credential input
  names in `declared_env` and accept them through the existing write operations. Responses retain
  their shape and expose presence without values or Vault refs. OAuth uses existing owner selectors.
- **Extensibility and state.** The client adapter still derives optional inputs from existing header
  syntax. The runtime reads exact scoped bindings and omits unbound headers with empty defaults.
  Config, manifest grammar, hooks and storage schemas are unchanged.
- **Isolation.** Vault bindings and MCP projection share the existing profile and extension
  instance identity. The outbound OAuth metadata probe runs without plugin header credentials.
- **Web.** Settings pairs a supported OAuth challenge with **Sign in** and reflects discovery in
  technical details. A plugin rejection without an OAuth action shows **Access denied**.
- **Official skill, docs and QA.** Updated the extension and MCP guidance and the
  ET-agent-plugin-remote-header and ET-web-marketplace-mcp-authorize-installed scenarios.

## MCP connection popovers, panels and dialogs redesign — 2026-11-16

Owner: branch `feat/mcp-redesign` (plan `.compozy/tasks/mcp-ux-redesign/_slices.md`).

- **Native tools.** `compozy__session_mcp_list` rows gain `scope`, `workspace_id`, `profile` and
  `transport`; the definition preview (`command`, `args`, `url`, `source`, `approval`) is returned
  only for rows waiting for approval, redacted (URL userinfo/query values, secret args) and omitted for
  app tokens. All additions are optional fields; existing consumers
  are unaffected. No new native tool: the on-demand check is a CLI/HTTP/UDS surface.
- **CLI/HTTP/UDS.** Additive: `POST /api/workspaces/{ws}/sessions/{id}/mcp/servers/{name}/check`,
  `POST /api/settings/mcp-servers/{name}/check`, `compozy session mcp check <id> <name>` and
  `compozy mcp check <name>`. Settings list items gain `definition_source`. Both check routes are
  denied to app tokens. No route, verb or DTO is removed.
- **Extensibility and hooks.** No hook or extension-definition change; SDK clients regenerate with
  the new optional fields and check operations.
- **Config.** No key change.
- **User state.** No schema or migration change. A failed or cancelled check keeps the last working
  tool list; a check bypasses the tools/list caches and publishes `session.mcp_changed`.
- **Workspace isolation.** Checks resolve the server through the same scope/workspace/profile/owner
  selectors as the Settings and session reads; nothing crosses workspaces.
- **Web.** Composer MCP popover drops its section header, folds the coding agent's own servers
  (closed by default), and opens sign-in, allow, not-working (Check again) and copy as nested row
  panels instead of dialogs (`MCPAuthorizeDialog`, `MCPCopyToCompozyDialog` deleted). New
  `PopoverPanel` primitive in `packages/ui`. Settings MCP editor, remove and extension set-up
  dialogs are rewritten in plain words; runtime groups fold under All; the agent MCP select becomes a
  searchable picker. Paste sign-in needs an explicit "Get a sign-in link" press.
- **Official skill and docs.** `skills/compozy` MCP references and `packages/site/content/docs/mcp`
  describe the check verbs and the new row fields; CLI reference regenerated.
- **QA.** Scenario notes updated: ET-web-agent-mcp-attachments, ET-web-mcp-authorize,
  ET-web-mcp-authorize-manual, ET-mcp-signin-from-session-control, ET-runtime-mcp-inventory-copy,
  ET-mcp-project-server-approval, MS-web-mcp-editor-simple-advanced, ET-web-mcp-remote-editor,
  ET-web-marketplace-mcp-authorize-installed, ET-046, ET-session-mcp-control-states,
  ET-web-mcp-status-matrix.
- **Known gaps.** The agent picker cannot remove saved servers (the agents API only adds); the
  extension "N missing" count needs extension-input data. Allow still addresses the server by name
  only (no owner on the approval request).

## Subagent cancel retires the child session — 2026-11-14

Owner: PR #1688, branch `fix/cancel-stops-child`.

- **Native tools.** `compozy__subagent_cancel` also stops the child session and its live descendants,
  including when the row is already terminal: a `completed` child that stayed idle is retired and
  becomes non-resumable. The outcome shape is unchanged (`cancel_requested` for a live row, its
  terminal status otherwise). A stop failure is returned as an error with the row already `canceled`;
  retrying is safe because an already stopped or missing child counts as success.
- **CLI/HTTP/UDS.** No verb, route, or DTO change; cancel responses keep their shape.
- **Extensibility and hooks.** No hook, SDK, or extension-definition change.
- **Config.** No key change.
- **User state.** No schema or migration change. A terminal row's child session ends stopped instead
  of idle and can no longer be resumed.
- **Review repair.** Cancellation and parent-stop traversal reach live descendants below terminal
  delegated intermediaries while preserving their terminal results. Cleanup errors identify the phase
  and child. Existing service cancellation coverage owns these cases; main CI runs them in release mode.
- **Web.** No change.
- **Official skill.** `skills/compozy/references/native-tools.md` documents the extended cancel
  contract and the safe retry.
- **QA.** `docs/qa/scenarios/RT-subagent-delegate.md` gains a cancel-after-completion step.

## User-scope MCP policy resolution — 2026-11-15

Owner: release `rel/main-health`, CI regression introduced by #1725.

- User session creation, automation execution, and native tool discovery resolve the live user/profile
  configuration through the narrow agent resolver without looking up `@user` as a registered project.
  Project roots and skills are excluded from this resolution; explicit permission ceilings remain intact.
- Existing CLI/HTTP/UDS and native tool contracts are preserved. No new hooks, extension APIs, config
  keys, database shapes, or official skill changes. Web uses the same session and automation endpoints.
- QA: `RT-session-cwd-resume`; release rules prohibit local verification, so runtime/E2E proof belongs
  to current-main CI. The focused resolver regression is in `TestWorkspaceContractAgentConfigResolution`.

Provenance follow-up (`d22e9bdf2`): a `--parent` session records its origin without narrowing native
tool inheritance. The MCP authority resolver now treats provenance sessions like root sessions when
expanding an inherited native tool policy. Governed spawn and explicit tool lists keep their existing
ceilings. This restores `compozy__session_changes` parity with HTTP/UDS/CLI; no public shape,
configuration, hook, extension, schema, workspace-isolation, Web or official-skill change is needed.
The existing `TestDaemonSearchSessionFilesWorktreeBoundIT005` integration owns the observable
contract; `RT-session-parent-provenance` records the QA walk. CI proof remains pending.

## Release main-health: Tasks toolbar measurement

Owner: release `rel/main-health`, E2E-023 performance diagnosis.

- Web: the Tasks toolbar consumes the initial and subsequent ResizeObserver measurements instead
  of forcing synchronous layout in its React layout effect. The same width thresholds keep one
  active-status representation and a usable search field in tiled panes.
- Native tools, CLI/HTTP/UDS, hooks, extension APIs, configuration, persisted workspace data and
  isolation, schema, and official skill `skills/compozy/` are unchanged.
- Test invariant: pane-width changes preserve the status and search controls. Owner: Tasks listing
  toolbar; canonical suite: `tasks-list-surface.test.tsx`. Existing assertions now receive browser
  ResizeObserver entries at the I/O boundary. E2E-023 retains its 50 ms budget and owns performance
  acceptance in CI; the profile attributed about 34 ms of forced layout to the removed read.
- QA: `ET-web-route-chrome-topbar`, Tasks pane resize walk. No local verification in release mode.

## Per-model reasoning effort ceiling — 2026-11-14

Owner: `fix/model-effort-levels`. Web-only bug fix (internal regime, SD-013).

- **Web.** The reasoning slider renders only the levels a model advertises. One shared rule,
  `restrictReasoningEfforts` (`web/src/systems/model-catalog/lib/to-runtime-selector-options.ts`),
  intersects every provider/live list with the catalog row's `reasoning_efforts`, preserving the
  advertised order and deduping. It caps the live ACP overlay in `sessionModelCapabilities`, the
  configuration matrix in `modelEfforts`, and the latent `buildReasoningOptions`. An empty
  advertised list still lets ACP introduce levels; a matrix with no effort coordinate stays
  Fast-only. `resolveReasoningState`, the slider and `setReasoning` keep rendering/validating
  `efforts` unchanged.
- No native tool, CLI, HTTP/UDS route or DTO, hook, extension SDK, config key, SQLite schema or
  migration change; the daemon already stores per-model effort profiles. Workspace data isolation
  is unchanged. Official skill `skills/compozy/`: no change.
- Docs: 2026-11-14 QA note in `docs/qa/scenarios/ET-web-runtime-selector-minimal-slider.md`.

## Subagent row delete and context menu — 2026-11-14

Owner: subagent menu feature, web half (backend half landed in the same branch). QA: 2026-11-14 notes in
`docs/qa/scenarios/ET-web-subagent-card.md` and `RT-subagent-delegate.md`.

- Web (`web/src/systems/session`): subagent rows in the sessions rail gain the row context menu
  (right-click and Shift+F10) with Copy ▸ (`Copy subagent ID`, `Copy title`), `Stop subagent` for a live
  delegated row, and `Delete subagent` for a delegated row behind a confirmation; provider-native rows
  offer Copy only. `SubagentDeleteDialog` composes the existing Dialog primitives and blocks dismissal
  while the request runs. `useSessionSubagentActions` owns the delete/stop mutations and their rereads.
  This is additive: left click still opens the child session and the rail's existing menus are unchanged.
- Drawer follow-up: a successful row deletion closes the selected subagent drawer only when its
  current subagent ID and workspace match the removed row. A different selection stays open.
  Existing sidebar confirmation coverage owns this interaction; no public contract changes.
- Review repair: after the child is removed, roster deletion, wake rewriting, and parent settlement
  use a detached bounded cleanup context; a disconnected HTTP/UDS caller cannot strand a running row.
  The canonical subagent delete service suite covers this boundary. No wire or persistence change.
- The web consumes the backend's already-listed additive surfaces: `DELETE
  /api/workspaces/{workspace_id}/subagents/{subagent_id}?profile=…` (204; 409 `subagent_not_deletable`),
  the `compozy session subagents delete` CLI verb, and the `subagent_removed` session-stream event
  (`{session_id, subagent_id}`). An agent caller may delete only a delegation of its own session; an
  operator deletes any delegated row in the workspace. The delete rewrites a queued completion message
  without the removed row, cancels an empty batch, and settles the parent on the new roster. No schema,
  migration, config, hook, extension SDK or native tool change in this half; no workspace-data-isolation
  change beyond the existing profile-scoped route. Official skill `skills/compozy/`:
  `runtime-operations.md` and `native-tools.md` document the delete verb, route and `subagent_removed`;
  no `compozy__*` tool was added.

## Session delete confirmation survives the window reconciliation — 2026-11-14

Owner: `fix/session-delete-dialog-flicker`. Web-only bug fix (internal regime, SD-013).

- **Web.** The rail's single and batch delete actions are handed to the OS shell's persistent
  lifecycle host (`DesktopSessionDialogs`) through an xstate request store
  (`web/src/systems/os/hooks/use-session-delete-request.ts`), following the
  `sessionParentPickerStore` pattern. The shell outlives every session window, and the daemon
  reconciles a deleted session's window before the DELETE answers, so the confirmation no longer
  leaves with the window. The window keeps its rename, Later and process-choice dialogs and no longer
  hosts a delete confirmation. `SessionDeleteDialog` and `SessionDeleteDialogSet` cancel Escape/outside
  dismissals through Base UI `details.cancel()` while deleting and keep the wrapper's window-scoped
  pointer-dismissal default when idle.
- No native tool, CLI, HTTP/UDS route or DTO, hook, extension SDK, config key, SQLite schema or
  migration change. Workspace data isolation is unchanged: the same owner-scoped session transitions
  and profile scope apply. Official skill `skills/compozy/`: no change.
- QA: 2026-11-14 notes in `docs/qa/scenarios/RT-session-list-row-actions.md` and
  `docs/qa/scenarios/ET-web-sessions-catalog-modal.md`; regression suites named there.

## Grouped menus with List and Kanban parity — 2026-11-13

Owner: PR `feat/grouped-menus` (proto drafts `web/src/drafts/session-menus` and `web/src/drafts/app-menus`,
approved by the operator). QA: grouped-menu notes in `docs/qa/scenarios/RT-session-list-row-actions.md`,
`ET-web-sessions-board-card-actions-group-sort.md`, `ET-web-session-pr-chip.md`,
`RT-workspace-overview-command-tab.md`, `APP-open-in-targets.md`, `TA-web-automations-listing.md` and the
other scenarios touched by the PR.

- Web and `@compozy/ui` only, internal regime (SD-013). New primitive `MenuTreeItems` with `tidyMenuTree`
  and `MenuTreeNode`; the context-menu and dropdown-menu primitives render item and submenu icons in
  `subtle` ink and space a group label that follows an item. DESIGN.md §8 and the `eng-design` skill
  record the icon rule.
- Session row, Kanban card and selection menus, the pull request menu (chip, Linked work row, session
  submenu), project menus, file Open in and automation menus are each one tree rendered by right-click and
  the overflow button. Verbs moved into submenus; none were removed. Kanban cards gain folder moves and
  linked work; selections gain Move under and Copy branch names. A set of choices (folders, profiles)
  announces its members as radio menu items with the current one checked.
- A project menu's New session targets that project even outside All projects, at its root rather than
  the focused project's worktree. A rolled-up linked-work item offers Open session for its child. An
  automation's Copy link copies the published public address and shows only while that link is live.
- The session list toolbar's Collapse all / Expand all becomes its own icon button beside View options.
- No native tool, CLI, HTTP/UDS route or DTO, hook, extension SDK, config key, SQLite schema or migration
  change; menus call the existing endpoints. Workspace data isolation: unchanged; User-scope folder reads
  go through the existing `@user` selector. Official skill `skills/compozy/`: no change (menus are not an
  agent surface). Docs: `packages/site/content/docs/files/open-in.mdx` and `sessions/board.mdx`.

## Window tabs and splits: one tab bar per desktop, snapshot v6 — 2026-11-13

Owner: `.compozy/tasks/window-tabs-split/`, single PR from `feat/window-tabs-split`. QA: the
"Product retirement — floating windows, minimize, zoom (2026-11-13)" section of `docs/qa/README.md`; every
affected file under `docs/qa/scenarios/` and `docs/qa/journeys/` carries a `qa-impact: 2026-11-13` note.
New scenarios: `ET-window-layout-upgrade-v06`, `ET-window-layout-upgrade-failure-retry`,
`ET-window-unsplit-four-ways`, `ET-window-retired-surfaces-deprecations`,
`MS-window-manager-retired-config-keys`, `MS-window-shortcut-retired-binding`,
`ET-layout-editor-import-legacy-document`. Removed: `ET-window-zoom-in-place`,
`ET-layout-editor-board-summary`, `ET-layout-editor-group-overlap-refused`.

- **User state** (user-state regime; ADR-001 records the sign-off). Stored snapshots v3/v4/v5 convert to
  v6 on load (`DecodeSnapshot` → `ConvertSnapshotV5`, frozen types in `snapshot_v5_types.go`); the
  converter and the v4/v5 document decoder (`layout_decode.go`) are permanent. One client-state batch
  writes `snapshot:<profileID>` (v6), `legacy:<profileID>` (original bytes, new `clientstate.OpCopy`)
  and `migration:<profileID>` (status). A failed conversion keeps the bytes and writes a default
  snapshot with `state: "failed"`; a newer value (version 7+) is never modified: its partition answers
  `ErrUnavailable` (HTTP 503), and boot reconciliation logs `window_manager.partition_reconciliation_skipped`
  and serves the other partitions instead of stopping the daemon. Only boot skips it: session-delete
  window reconciliation and workspace unregistration call `reconcilePartitions` strictly, which
  processes every readable partition and then returns the unavailable ones joined (any other error
  still returns at once). While a partition the daemon cannot read or cannot write exists (version
  7+, or a re-upgrade refused by the key quota) the session delete still succeeds but its window
  cleanup is retried in the background (tombstone kept), and unregistration answers HTTP 500 with
  the intent staged until a repeat succeeds (a 503 needs a contract change; follow-up). Both causes
  are traced: a quota-refused v5 value is re-migrated on every `Load` and its single `Apply` fails
  again (`SnapshotQuotaError`, `ErrUnavailable`), and `ReconcileDeletedSession` /
  `ReconcileUnregisteredWorkspace` call `Snapshot` first. Unregistration purges the removed
  workspace's own partitions before the cross-partition reconciliation (`window_manager_boot.go`),
  so only an unusable partition of another workspace or profile blocks it; that purge is the one
  place a v5 value is deleted without conversion, at the user's request. A
  re-upgrade after a downgrade
  converts the layout v0.6 wrote whatever the earlier status (no status-based refusal; the only
  refusal is the key quota below): when its bytes
  differ from `legacy:<profileID>`, the same atomic batch copies the earlier backup to
  `superseded:<profileID>:<sha256 hex>` with a sibling disposition record
  `superseded:<profileID>:<sha256 hex>:disposition` (`{"state":"migrated"}` when the status the copy
  belonged to was `migrated` without an error, otherwise `{"state":"failed"}`; a copy already marked
  failed stays failed) and writes the new bytes to `legacy:`; `migration:` holds the latest status,
  and retry, ack and `retry --replace` act on the latest `legacy:`. The status reports the number of
  kept copies in `superseded_backups` (recomputed on read); `error` is present only on `failed`.
  Retention from v0.8.0 deletes a superseded copy and its record when the record says `migrated`
  (the same rule as a migrated `legacy:`); copies of `failed` or unrecorded conversions are kept
  until the workspace or profile is purged. A re-upgrade whose extra keys would exceed the
  client-state key quota per workspace (`MaxKeysPerWorkspace`, 512 by default) writes nothing (one atomic batch): the partition answers `ErrUnavailable`
  (HTTP 503 `window_manager_unavailable`, diagnostic `snapshot_key_quota`) and boot skips it like a
  version 7 partition. Stored `window_layout` profiles are
  rewritten to document v6 at boot (`reconcileStoredWindowLayouts`). Lossy: undo/redo history, floating
  rects, group frames, minimized and zoomed flags, return anchors, stack grouping (members become
  adjacent tabs), pins on windows that land in a split tab. The user is told by `snapshot.migration`
  (`state`, `summary`, `error`), the web upgrade notice (Dismiss acks for every client, Retry on
  failure) and `layout migration status|ack|retry`. `config.toml`: retired keys load with any value, are
  ignored and never written back by Settings; existing lines stay.
- **Native tools** (public regime). No tool ID added, renamed or removed. `compozy__window_move`:
  `placement` gains `tab`, new `target_tab_id`; `compozy__window_close`: `scope` gains `left`, `all`;
  `compozy__layout_balance`: new `tab_id`, `group_id` is its deprecated alias; layout document inputs
  accept `version` 4, 5, 6. Deprecated no-ops: `compozy__window_float`, `compozy__window_zoom`,
  `compozy__window_resize`, `compozy__layout_frame_resize`; `compozy__window_group` places adjacent
  tabs. Command IDs `window.tab.reorder` and `window.tab.activate` replace `window.stack.reorder` and
  `window.stack.set_active` (kept as aliases). Results and previews gain the additive `deprecations[]`
  (`code`, `surface`, `replacement`, `removal_release` `v0.8.0`, `message`); `changes` gains `tab_ids`,
  `tab_split`, `tab_unsplit`. Topology results have no v5 projection (accepted break, ADR-004).
- **CLI/HTTP/UDS** (public regime). New: `window reorder <window-id> --index`, `layout migration
  status|ack|retry [--replace]`, `window move --tab` and `--placement tab` (now the default), `window
  close --scope left|all`, `layout balance --tab`. Deprecated with a stderr warning, exit 0: `window
  float|zoom|resize|group`, `layout frame-resize`, and the flags `--floating`, `--rect`, `--restore`,
  `--minimize`, `--placement floating`, `--arrangement stack`, `--frame`, `--keep-frames`, and `--group`
  on `layout arrange|balance`. `window.move` with an empty or missing `placement` (HTTP/UDS,
  `compozy__window_move`) maps to `tab` and reports the deprecation `window.move.placement=empty`. New routes `GET` and `POST
  /api/workspaces/{workspace_id}/window-manager/migration` (`WindowManagerMigrationRequest` →
  `MigrationStatus`; `replace` is optional, used only by `retry`); ack and retry publish a `snapshot`
  stream frame. The Web failure notice sends `replace: true` only after the operator confirms
  "Replace current layout", offered when the snapshot revision differs from `failure_revision` (the
  daemon's own rule) or a plain retry answers 409; `ack` never sends it. A failed status carries `failure_revision` (`omitempty`; the fallback snapshot is revision 0, so
  a fresh failure omits it; cleared by a successful retry) and `error`,
  whose `code` is the converter's topology diagnostic code or else `migration.conversion_failed`;
  `error` is absent on every other state. New additive `superseded_backups` (integer, `minimum: 0`,
  omitted at 0) on `MigrationStatus`, in OpenAPI, `sdk/go`, `sdk/client` and the `layout migration`
  JSON output.
  `window open` and its preview refuse an unregistered app id with `window_manager_invalid_command`
  (HTTP 422, "unregistered window app") on HTTP, UDS, CLI and native tools, after the retired
  `jobs`/`triggers` ids are translated to `automations`.
  `desktop delete` needs no `--destination` when every tab of the desktop is a New tab placeholder;
  the placeholders are dropped, not moved. Client view: `active_tab`
  replaces `stack_active` (still sent, `{}`); `window_in_split` is new, `window_stacked` mirrors it,
  `window_floating` is `false`. `PATCH /api/settings/window-manager` ignores `raise_on_focus`,
  `drag_away_policy`, `group_move_modifier`, `snap`, `bindings` (deprecated in OpenAPI); `GET` returns
  fixed `false`, `"window"`, `"none"`, zero `snap` with `repeat_ratios: []`, and `"none"` bindings.
  Regenerated: OpenAPI, `sdk/go`, `sdk/client`, `sdk/typescript`, CLI docs, native-tool catalog.
- **Extensibility and hooks** (public regime). New events `window_manager.tab.split`,
  `window_manager.tab.unsplit`, `window_manager.tab.activated`, with payload types in the extension SDK
  contract. `window_manager.stack.activated` fires together with `tab.activated`;
  `window_manager.stack.grouped` and `window_manager.stack.ungrouped` stay valid, never fire, and warn
  at load and in `compozy hooks list`. Extension `window_layouts` keep the v1 envelope; v4/v5 documents
  convert at load. The example in `packages/site/content/docs/extensions/develop.mdx` is a v6 document.
- **Config** (public regime). Retired `[window_manager]` keys, each warning once: `raise_on_focus`,
  `drag_away_policy`, `group_move_modifier`, `snap.edge_band`, `snap.corner_reach`, `snap.exit_slack`,
  `snap.repeat_ratios`, `bindings.top_center`, `bindings.bottom_center`; `new_window_policy =
  "floating"` loads as `"tab"`; workspace and layout-document `overrides` take the same translation.
  Retired shortcut IDs (bindings load, do nothing; defaults removed): `window.minimize`, `window.zoom`,
  `window.toggle_floating`, `window.merge_all`, `window.tab.detach`,
  `window.tile.top-left|top-right|bottom-left|bottom-right`. `window.tile.left|right|top|bottom` now
  move the window to that edge of its tab. New unbound IDs: `window.unsplit`, `window.tab.move_left`,
  `window.tab.move_right`.
- **Command palette** (public regime). Retired palette command IDs keep resolving until v0.8.0 as
  deprecated no-ops (`applied: false` with a `deprecations` entry; `compozy cmd-palette invoke`
  reaches the daemon for them and also prints a `warning:` line) and are no longer listed: `window.minimize`, `window.zoom`,
  `window.toggle_floating`, `window.merge_all`, `window.tab.detach`, `window.resize`,
  `layout.frame_resize`, `window.stack.group`.
- **Workspace data isolation.** `snapshot:`, `legacy:`, `migration:` and the new
  `superseded:<profileID>:<sha256 hex>` keys and their `:disposition` records are keyed per
  workspace and profile, and
  `purgeWindowManagerPartition` deletes all of them (workspace or profile removal). The active tab is per
  client (`active_tab`), with `active_tab_id` as the shared default. The boot rewrite keeps each layout
  profile's scope, owner and source.
- **Web** (internal regime). `web/src/systems/os` renders v6: `os-tab-bar`, `os-tab`, `os-split-view`,
  `os-window-pane`, drag and drop (`os-tab-drag-store`, `os-drop-zone`), seam resize, unsplit,
  `os-upgrade-notice`, desktops overview cards with tab rows and in-place close, top-bar
  `desktop-indicators` in place of `desktop-pager`. Window frames, decks, snap overlays, traffic lights,
  the zoom menu and `react-rnd` are removed. The Settings layout editor edits desktops, tabs and splits
  and drops the controls for retired keys. New `@compozy/ui` primitive `DeleteButton`
  (`packages/ui/src/components/custom/delete-button.tsx`, story and test).
- **Official skill.** `skills/compozy/references/window-management.md` is rewritten for tabs and splits
  (model, CLI, tools, HTTP and stream, upgrade, recovery, config, hooks, retired surfaces);
  `native-tools.md`, `configuration.md` and `desktop.md` follow the new model.
- **Docs.** `packages/site/content/docs/workspaces/window-management.mdx` (rewritten, with the v0.6
  upgrade and a "Retired in v0.7.0" table), `configuration/config-toml.mdx`, `configuration/shortcuts.mdx`,
  `sessions/index.mdx`, `sessions/mentions.mdx`, `resources/index.mdx`, `hooks/event-catalog.mdx`
  (new Window Manager Events family), `extensions/develop.mdx`, generated `cli/window/` (new `reorder.mdx`) and
  `cli/layout/` (new `migration/`) pages; `COPY.md` §OS Shell Terms and `docs/_memory/glossary.md`
  (Tab and Split replace Tiled group); release note `.release-notes/window-tabs-and-splits.md`
  (`breaking`, with the migration block).
- **Delete targets (v0.8.0, one shim generation).** `command_compatibility.go`,
  `deprecated_surfaces.go`, `retired_shortcuts.go`, `config_compatibility.go` in
  `internal/windowmanager`; retired fields in `internal/api/contract/windowmanager_command_payloads.go`;
  the two alias command IDs; `group_ids`, `stack_grouped`, `stack_ungrouped`, `stack_active`,
  `window_floating`, `window_stacked`; deprecated Settings fields in
  `internal/api/core/settings_window_manager_payload.go`; the five deprecated tools with
  `internal/daemon/native_tool_window_manager_deprecation.go`; deprecated verbs and flags with
  `internal/cli/window_manager_deprecation.go`; `internal/config/retired_window_manager.go`; the
  `stack.*` events in `internal/hooks/events_window_manager.go`;
  `web/src/systems/settings/lib/window-manager-retired-shortcuts.ts`; `retiredConfigKeys` in
  `web/src/systems/os/lib/window-manager-config-schema.ts`. `expireMigrationBackups`
  (`internal/daemon/window_manager_migration_retention.go`) deletes `legacy:` of `migrated` workspaces
  at the first v0.8.0 boot. Permanent: `snapshot_v3.go`, `snapshot_v4.go`, `snapshot_v5*.go`,
  `layout_decode.go`.

## Always-on context: operator rules, peer roster, provider MCP isolation — 2026-11-12

Owner: small-work PR `feat/always-on-binding-context`. QA: `docs/qa/scenarios/RT-always-on-standing-context.md`
and the 2026-11-12 impact note in `docs/qa/scenarios/RT-agent-memory-startup.md`.

- **Native tools.** No new tool ID. `compozy__agent_memory_replace` and `compozy__agent_memory_remove`
  refuse a change that would create, alter or delete an operator rule (`agent_memory_rule_protected`);
  `compozy__agent_memory_add` still writes dated notes only. The same guard applies to HTTP/UDS/CLI memory
  calls made with an agent session identity (403 `agent_memory_rule_protected`). `compozy__agent_instance_list` with
  `peers: true` returns an additive `accepts` array per peer. Descriptions state the note/rule split.
- **CLI/HTTP/UDS.** `compozy agent memory add --kind note|rule`. `AgentMemoryAddRequest.kind`
  (`note` default, `rule`), `AgentInstancePeer.accepts` and `AgentPayload.accepts` are additive
  (public regime, SD-013 ladder a). OpenAPI, the Go SDK and `@compozy/client` are regenerated.
- **Extensibility and hooks.** AGENT.md gains the optional `accepts` key, valid for repository,
  profile and extension agents; when absent the first fenced block under `## Input` is used. Frontmatter
  decoding is strict, so a release before this one rejects a definition that uses the key: the
  repository definitions keep the `## Input` block and do not use `accepts` yet. No hook change.
- **Config.** No new key. Behavior change: an `always_on` agent with `lean_environment` unset now
  launches Claude with `strictMcpConfig` and `ENABLE_CLAUDEAI_MCP_SERVERS=false` (auto-memory stays
  on). `lean_environment: false` restores the operator's Claude MCP servers and connectors;
  `true` is unchanged. Other providers and on-demand agents are unchanged.
- **Prompt assembly.** New per-turn `standing` augmenter for always-on agents on every turn origin:
  `<compozy-standing-context>` with operator rules and a 12-peer roster, bounded to 12,000
  characters, stubbed to one line when unchanged and sent in full after a completed provider
  compaction. The startup `<compozy-agent-memory>` snapshot now carries notes only.
- **Workspace data isolation.** The roster reuses `AgentInstanceAPI.PeersPage` with the session as
  actor: instance authority plus the read-only `workspaceaccess` catalog check per row, profile
  scoped. A session without an instance gets no roster. The read is cached per session until the
  agent catalog revision changes or 30 seconds pass. Memory identity is unchanged.
- **User state.** No schema or migration. `MEMORY.md` keeps its shape: a rule is a line starting
  `- [rule] `, every existing line stays a note, and nothing is rewritten on load. Rules are never
  archived by overflow.
- **Web.** The agent Memory editor shows rules apart from notes, can switch a line between note and
  rule, and filters by rules.
- **Official skill.** `skills/compozy/references/agent-memory.md`, `agent-definitions.md` and
  `runtime-operations.md` describe rules, input forms, the standing context and the isolation default.
- **Docs.** `packages/site/content/docs/agents/{definitions,providers}.mdx` and the generated
  `cli/agent/memory/add.mdx`.

## Runtime selector hover names and chip rail paging — 2026-11-11

Owner: small-work PR `run/polish-runtime-selector-rail-and-model-name-tooltips-c4b3757d`. QA:
`docs/qa/scenarios/ET-web-runtime-selector-minimal-slider.md` (2026-11-11 impact note).

- Web only (`web/src/systems/runtime/`), internal regime (SD-013): model rows reveal the full model
  name and the OpenCode upstream provider label through the shared `@compozy/ui` tooltip; the
  trigger is pointer-only, so the listbox keeps its combobox/activedescendant focus model. Provider
  chips move from a 24px to a 28px target inside the unchanged 32px line; the native rail scrollbar
  is replaced by edge fades and pointer-only paging chevrons. `@compozy/ui` primitives are consumed
  unchanged — no new primitive.
- No native tool, CLI, HTTP/UDS route or DTO, hook, extension SDK, config key, SQLite schema, or
  migration changes. Provider enable/disable semantics and list filtering are untouched.
- Workspace data isolation: unaffected (presentation only). Official skill `skills/compozy/`: no
  change. Docs: no public documentation change; the QA scenario carries the impact flag.

## OpenTelemetry trace and metric export (#1361) — 2026-11-10

Owner: spec `.compozy/tasks/otel-telemetry-export/` (GitHub #1361), integration branch
`feat/otel-telemetry-export`. Slice tasks cite this entry.
Additive on every public surface and user state (SD-013 public regime, additive; no delete
targets, no shim).

- **Native tools.** No new tool. `compozy__config_set` refuses every `observability.otel.*` key
  with `config_trust_root_forbidden` (`observability` is a trust root; operator-only through
  `compozy config set`/`config edit`). `compozy__config_get` reads the keys; header values read
  as `[REDACTED]` (agent-facing output masks every `env:`/`vault:` ref) and `OTEL_*` values never
  appear. `compozy__observe_metrics` unchanged.
- **CLI/HTTP/UDS.** `compozy config set` accepts the scalar `observability.otel.*` keys (`headers`
  is file-edited). `compozy status` gains the Runtime `OTel:` line; `GET /api/status` (HTTP/UDS)
  and `status --json` gain optional `otel` (state, protocol, endpoint host, sample ratio,
  forwarding flag, per-signal health with fixed error classes, dropped spans). OpenAPI, TS and Go
  clients regenerated. Every route accepts W3C `traceparent`; invalid values and `tracestate` are
  ignored.
- **Extensibility and hooks.** Hook dispatch is traced (`hook.dispatch`); no new hook events.
  Extensions, SDK helpers, manifests, and MCP sidecars are unaffected and get no telemetry API.
- **Config.** Additive `[observability.otel]` (`enabled=false`, `protocol`, `endpoint`, `traces`,
  `metrics`, `sample_ratio`, `metric_interval`, `service_name`, `slow_db_write_ms`,
  `forward_to_providers`) and `[observability.otel.headers]` (`env:` / `vault:observability/`
  refs only). All `restart-required` (existing `observability.*` lifecycle row) and global-only:
  workspace files fail to load, workspace-scope writes are rejected, profile overlays deny
  `observability`. Standard `OTEL_*` variables fill unset values only, from the process environment
  only (never a workspace `.env`), in both daemon boot and config inspection (`config get`, settings
  reload diff); they are validated only while export can run (parent `observability.enabled`,
  `otel.enabled`, and at least one signal).
- **Repository infra.** New `infra/observability/` Compose stack (OTel Collector, Tempo, Loki,
  Prometheus, Grafana with a provisioned daemon dashboard), classified `meta` by `scripts/gate.sh` and
  `scripts/ci-changes.sh`; not shipped in releases.
- **Workspace data isolation.** Exports carry owner IDs (session, turn, run, workspace, profile,
  loop, automation) and registered names only, through a sanitizing exporter that omits or
  replaces anything outside the registries (`other`, `custom`, `compozy.unknown`, `invalid`).
  Never prompt/response text, tool arguments or results, file contents, paths, environment or
  header values, secrets, or error text. Export is daemon-wide to one operator-chosen collector;
  no per-workspace routing. Provider forwarding (`forward_to_providers`, off by default) is outside
  this guarantee: provider processes get the OTLP environment, including resolved header values,
  and decide what they export.
- **Runtime behavior.** Off by default; with export off no providers or connections exist. Export
  failures never fail a command; they surface as `degraded` status.
- **Web and desktop.** No UI. The web API client and desktop health fetcher send an unsampled
  `traceparent` to the daemon origin only.
- **Docs and official skill.** `configuration/config-toml.mdx` (`[observability.otel]`,
  `[observability.otel.headers]`, env precedence), new `operations/telemetry-export.mdx` ("Export
  traces and metrics": Compose golden path, status, header secrets, exported catalog,
  troubleshooting by error class); `skills/compozy/references/configuration.md` "OpenTelemetry
  Export", including provider forwarding and measured overhead.

## Native Tool Result Views — issue #1432 — 2026-11-10

Owner: `.compozy/tasks/native-tool-result-views/`, S10 closure and M1 integration. ADR-002 records the
operator-approved hard cut for public default results (SD-013 regime 2). ADR-004
approves removal of hosted native output schemas in the same breaking release.

- **Native tools / CLI / HTTP / UDS:** 99 native tools adopt compact/full; 189 retain a
  single result. Tool descriptors expose both contracts and digests. Invocation takes
  `result_view` inside input; HTTP/UDS session DTOs and `compozy session` stay unchanged.
- **Hooks / extensibility:** tool references add `has_result_views` and, when pinned,
  `pinned_result_view`; `tool.post_call` adds `result_view`. Pre-call input patches can
  select a view but cannot override Loop pins. Extension/MCP-backed tools keep their
  own inputs. Per ADR-004 (S12), managed-session MCP advertises no native output schemas;
  external MCP and extension output contracts remain unchanged;
  input selectors, structured results, text, continuations and typed errors are unchanged.
  Contracts remain discoverable through tool info and HTTP/UDS descriptors;
  `compozy mcp serve` keeps its separate Host API projection.
- **M1 bounded reads:** search keeps continuation metadata in compact/full, worktree
  filtering and workspace registration/profile ownership apply before projection. History
  tools stay single-result pages. Current-main pre-selector input digests translate to full;
  pre-bounds pins retain the `action_contract_stale` behavior approved in
  `docs/release/native-read-defaults.md`. No new superseded-digest exception is introduced.
- **Config / automation:** no new key or default override. Job/Trigger/LoopTarget
  definitions start sessions, Tasks or Loops; mappings consume event inputs, not native
  result fields. No automation storage migration is needed.
- **User state / workspace isolation:** no SQLite or config shape changes. Existing
  scope authorization and artifact ownership apply to both views. Pre-view Loop pins
  translate to full for one release; #1462 removes translation next release. Definitions
  reading moved fields require a literal full selector before Start.
- **Official skill / bundled consumers:** native-tools, tools-and-skills and loops
  references explain selection and migration. Consumer audit evidence is in the S10 QA
  report and PR inventory. Requested content tools remain whole.
- **Web / Docs:** generic transcript rendering and required parser fields remain;
  no new UI. Site tools, hooks, Loop grammar/DSL and migration pages co-ship. QA:
  ET-native-result-views, ET-cli-tool-invoke-structural-handles, RT-session-spawn-wake.

## Provider interactive tools through ACP elicitation — 2026-11-10

Owner: small-work PR `feat/interactive-tools-support`. Regimes (SD-013): the touched
packages (`internal/acp`, `internal/session`, `internal/daemon`) are internal code and change
together; no user state, config key, CLI verb/flag, route, or DTO shape moves. The new
`clientCapabilities.elicitation.form` is an ACP client capability sent to providers, not a
Compozy public surface.

- **Native tools.** Unaffected. `compozy__clarify` keeps its descriptor, toolset, digest, and
  answer surface; provider elicitation reuses its broker.
- **CLI/HTTP/UDS.** Unaffected. Questions reach the operator through the existing
  `/clarifications` and `/pending-interactions` routes and `compozy session clarify` verbs.
- **Extensibility and hooks.** Unaffected. No hook, manifest, extension SDK, skill, or MCP
  sidecar change. Elicitation does not dispatch a permission hook, before or after.
- **Config.** Unaffected. `permissions.mode` still governs `session/request_permission` only;
  `tools.clarify.timeout` still owns the broker wait, while the ACP wait is the session's
  operator wait (5 minutes by default).
- **Persisted user state.** Unaffected shape. Provider questions become ordinary
  `clarify` pending interactions that already exist; no migration.
- **Workspace isolation.** Preserved. The asker scopes each question with the session's
  workspace, profile, session id, and agent name, so the existing ownership checks apply.
- **Official skill.** `skills/compozy/` needs no edit: it documents the clarification channel
  the provider path now reuses.
- **Web / Docs.** No Web change; the existing clarification dock renders provider questions.
  New research note `docs/research/interactive-tools.md`.
- **QA.** `docs/qa/scenarios/RT-session-clarification-roundtrip.md` records the provider
  elicitation path; the live cross-provider walk stays outstanding, automated coverage is
  cited there.

## compozy.com redesign on the v1.2 brand — landing, download, marketplace, changelog, blog, docs shell and SDK Reference — 2026-11-10


Owner: spec `.compozy/tasks/site-redesign/` (integration branch `feat/brand-identity-v1-2`, slices
S1–S10). Site-only change in `packages/site`: no Go, wire, config or SQLite change. Regimes
(SD-013): the site's components, styles, tokens and `DESIGN.md` are internal code (replaced
together, deleted without aliases); public site routes keep their paths, and `/docs/sdk/**` is
additive.

- **Native tools.** Unaffected. No `compozy__*` tool, descriptor, catalog or digest changes.
- **CLI/HTTP/UDS.** Unaffected. No verb, flag, route or DTO changes. The CLI and API reference
  pages are still generated from the Cobra sources and `openapi/compozy.json`; only their page
  template changed.
- **Extensibility and hooks.** Unaffected. No hook, manifest, extension SDK, skill or MCP
  surface changes. The public marketplace reads the checked-in plugin snapshot
  (`packages/site/lib/marketplace-plugins.snapshot.json`, refreshed by hand with
  `bun run generate:marketplace-plugins` from the preset marketplaces in
  `catalog/v3/marketplaces.json`) plus the v3 extension feed; builds stay offline.
- **Config.** Unaffected. No `config.toml` key changes.
- **Persisted user state.** Unaffected. The SDK language choice is a compozy.com visitor
  preference kept in the browser; nothing is written for the daemon or the desktop app.
- **Workspace isolation.** Not applicable. Static site pages; no data path, scope or
  authorization change.
- **Official skill.** `skills/compozy/` is not affected: the docs URLs it links keep their paths.
- **Web / Docs.**
  - New pages from the approved drafts in `web/src/drafts/`: landing on live star, release and
    provider counts; `/download` on the latest release; `/marketplace` browse and detail;
    `/changelog` timeline and release pages (feeds unchanged); `/blog` front page and posts with
    new covers; shared floating header, one-line footer, 404 and OG images (the home image's
    footer rail now reads "KEEP EVERY AGENT RUNNING").
  - New docs shell replaces the Fumadocs notebook chrome: section tabs, per-section sidebar,
    masthead and page actions, "On this page", pager, ⌘K search palette and mobile drawer.
    Fumadocs still loads the source, MDX, search index, OpenAPI and `llms` output.
  - New `/docs/sdk` section generated by `generate:sdk` from `openapi/compozy.json`,
    `openapi/sdk-samples.json` and the client sources, with a TypeScript/Go switch; it is in
    the sidebar, search, `llms.txt` and per-page Markdown.
  - Old-design components, images, CSS rules and unused site tokens were deleted;
    `DESIGN.md` and `packages/ui/src/lib/font-size-classes.generated.ts` regenerated.
  - Affected QA scenarios: new `ET-site-landing`, `ET-site-download`, `ET-site-changelog`,
    `ET-site-blog`, `ET-site-docs-shell`, `ET-site-docs-reference-pages`,
    `ET-site-docs-sdk-reference`, `ET-site-404-og-feeds-llms`; updated
    `ET-site-marketplace-catalog`, `ET-site-docs-api-reference-ui`,
    `ET-site-docs-sidebar-opendesign`, `ET-site-docs-masthead-opendesign`,
    `ET-site-docs-typography-opendesign`, `ET-site-docs-search-context`, `REL-os-landing-proof`.

## Brand identity v1.2 — tokens, fonts, logo, icons and `packages/brand` — 2026-11-08

Owner: spec `.compozy/tasks/brand-site/` (integration branch `feat/brand-identity-v1-2`, slices
S1–S8). Presentation-only change: no Go, wire, config or SQLite change. Regimes (SD-013): tokens,
`DESIGN.md`, `@compozy/ui`, `web/` and `packages/brand` are internal code (consumers renamed
together, no aliases); user state and public surfaces are unchanged.

- **Native tools.** Unaffected. No `compozy__*` tool, descriptor, catalog or digest changes; the
  change lives in CSS tokens, fonts and static assets.
- **CLI/HTTP/UDS.** Unaffected. No verb, flag, route or DTO changes.
- **Extensibility and hooks.** Unaffected. Extension views that read `--color-brand` keep the
  variable name and now get volt instead of orange; no hook, manifest, skill or MCP surface
  changes.
- **Config.** No `config.toml` key changes. An explicit Appearance font choice (for example
  `JetBrains Mono Variable`, System) keeps winning; only the built-in default becomes Figtree. A
  hand-written `ui_font = "Inter"` keeps working only where Inter is installed locally (business
  rule 7, accepted).
- **Persisted user state.** Unchanged and lossless: Appearance font choice, workspace/profile
  colours and the identity palette are not touched.
- **Workspace isolation.** Not applicable. Build-time styling and static assets only; no data
  path, scope or authorization change.
- **Official skill.** `skills/compozy/` is not affected: it names no colour, font or logo.
- **Web / Docs.**
  - Re-skin through `@compozy/ui` tokens only (business rule 9): brand is volt `#2F5BFF`
    (light `#2448E6`), text on brand uses `brand-strong`, needs-you is amber `--color-attn`
    (no longer an alias of brand), blacks are neutral, sans default is Figtree, display is
    Instrument Sans, mono is Geist Mono.
  - `DESIGN.md` regenerated by `scripts/sync-design-md.mjs` (`make codegen`).
  - New Logo lettering/symbol in `@compozy/ui`; new favicons, PWA icons and manifests in `web/public`
    and `packages/site/public`; desktop icon and tray templates in `desktop/build`; site OG
    templates, fonts and tokens; launch-video brand constants; README lockup.
  - New workspace `packages/brand` (TanStack Start brand manual, port 4620) with its own turbo
    build task and `scripts/ci-changes.sh` lane. Hi-res and export assets stay outside git in
    `~/Dev/compozy/_rebranding`.
  - `COPY.md` positioning moves to "The autonomous control plane for your agents"; the
    `packages/site` landing copy still carries the retired headline until the site redesign.
  - Retired built-in identity is guarded by the retired-identity scan (`_tests.md` UT-012).
  - Affected QA scenarios: `APP-brand-channel-visibility`, `APP-theme-native-no-flash`,
    `ET-compozy-public-brand-navigation`, `ET-web-light-theme-readability`,
    `ET-web-theme-system-follows-os`, `ET-web-theme-toggle-persists`.

## Check-in tools and auto-accepted actions — 2026-11-08

Owner: spec `.compozy/tasks/always-on-check-in-tools/` (GitHub #1357), integration branch
`feat/always-on-check-in-tools` (S1 tools/audit/authority, S2 actions/picks, S3 Web, F1 review
fixes, S4 docs/QA). Additive on every public surface and user state (SD-013). Internal hard cut:
`TriageReadOnly`, the triage MCP stripping and the read-only triage prompt sentence are deleted.
Supersedes the read-only triage clause of always-on ADR-004.

- **Native tools.** Check-in sessions reach the agent's native tools and MCP servers through the
  hosted gateway, bounded by the instance's current main session: reads always; writes only from
  the approved `check_ins.allow_writes`, only if the main session would not ask, and for native
  tools only from the closed writable set `{compozy__notify}`. `compozy__clarify` and every
  interaction tool are always denied; with no main session every call is denied
  `check_in_no_main_session`. `compozy__agent_instance_check_ins` gains `occurrence_id`,
  `tools_status`, `tool_calls`; `compozy__agent_instance_reports` gains `picks`, `tool_calls`
  counts, `occurrence_id`, proposal `action` and `auto_accept_status`
  (`picked|limit|queue_full|unapproved|no_main|none`); `compozy__agent_instance_get` gains
  `authority_status`; `compozy__tool_info`/`tool_list` gain `access`. No native pick or
  authority-approve tool.
- **CLI/HTTP/UDS.** New `compozy agent instance pick` (1-based), `POST
  /api/agent-instances/{id}/reports/{report_id}/pick` (0-based), UDS `agent.instance.report.pick`
  (operator-only, `proposal_pick_operator_only`). New `compozy agent heartbeat authority
  show|approve|revoke`, `POST|DELETE /api/agents/:name/heartbeat/authority/approve`, UDS
  `agent.heartbeat.authority.approve|revoke` (operator-only). `PUT …/heartbeat` accepts
  `approve_authority_sha256`; `heartbeat write` shows the block and asks
  (`--approve-authority --yes`). `instance check-ins --occurrence`, `instance reports` (pick state,
  auto-accept status, tool summary) and `heartbeat validate` gain fields and diagnostics.
- **Extensibility and hooks.** New observe-only hook `agent.instance.proposal.picked`.
  `tool.pre_call`/`tool.post_call` fire for check-in calls; policy re-evaluates after `pre_call`.
  Extension-shipped agents may declare `check_ins`/`actions` (authority starts unapproved); their
  MCP `read_only_tools` is ignored (`mcp_read_only_override_untrusted`). Provide surfaces and SDK
  helpers unchanged; generated TS/Go clients regenerated.
- **Config.** `[agents.always_on]` `check_in_tools` (`enabled|disabled`), `check_in_max_tool_calls`
  (25, 1–100), `check_in_max_write_calls` (5, 0–50), `auto_accept_per_day` (20, 0–200),
  `check_in_audit_retention` (`720h`). MCP server declarations gain `read_only_tools`.
- **Workspace data isolation.** The check-in ceiling is the instance's main-session ceiling
  (workspace reach, MCP source grants, permission policy). Audit and pick rows are per instance;
  picks go only to the main session fixed at insert. Authority approvals are per
  (profile, definition directory).
- **User state.** `HEARTBEAT.md` `check_ins` and `actions` (additive; absent = reads only, no
  writes, no auto-accept; older daemons reject them on downgrade). Authority digest covers
  `allow_writes`, caps, every action (`id`, `title`, `instructions`, `auto_accept`) and the MCP
  `read_only_tools` overrides; unapproved = ignored whole. Migration `00198`: tables
  `agent_instance_check_tool_calls`, `agent_instance_proposal_picks`,
  `heartbeat_authority_approvals`; `agent_instance_reports` rebuilt losslessly for kind
  `activity`. Report payloads store `picks_tracked` and per-proposal `auto_accept_skip`, recorded
  at publication. Picks reuse `session_input_queue`. No file rewritten on upgrade.
- **Runtime behavior.** Every check-in that reaches the model may call read tools; empty or
  unchanged digests still make no model call. `destructiveHint: true` MCP tools become writes in
  every session (release note). A check-in that wrote always reports (`activity`). Auto picks are
  synthetic turns; pause/archive cancels queued auto picks.
- **Web.** Server pick, auto-accepted chip and waiting reasons, tool-call line and list, activity
  report, check-ins history tools badge, editor "What it can change" and "Actions", authority
  notice, Approve and save-confirm. No new page.
- **Docs and official skill.** `agents/heartbeat.mdx` (tools, authority, Linear snippet, actions,
  picks), `configuration/config-toml.mdx`, generated CLI reference;
  `skills/compozy/references/{agent-definitions,configuration,native-tools}.md`; glossary
  "check-in", "check-in authority", "check-in action", "auto-accept", "pick"; `COPY.md` check-in
  tools and picks terms.
- **QA.** `MS-always-on-check-in-sources.md` §8 (tools and actions), `MS-web-stays-on-reports.md`
  (picks, tool calls, activity). Both pending the integrated walk.

## Marketplace plugin catalog — category browse, one-step Add, plugin compatibility

Owner: spec `.compozy/tasks/marketplace-plugin-catalog/` (slices S1–S9), integration branch
`feat/marketplace-plugin-catalog`. Slices link here; S8 wrote this entry.

- **Native tools.** New read-only `compozy__marketplace_categories` (marketplace toolset, same app
  access as search). Additive optional args: `compozy__marketplace_search {category}`,
  `compozy__extensions_install {enable}`; install output gains optional `enable_error`. Setup state
  stays on `compozy__extensions_info` and `compozy__mcp_auth_status`.
- **CLI/HTTP/UDS.** Additive: `compozy marketplace categories`, `marketplace search --category`
  (unknown id exits 2, `marketplace_category_unknown`), `extension install --enable`;
  `GET /api/marketplace?category=`, new `GET /api/marketplace/sections`, `POST /api/extensions`
  `enable` (enable failure → `201` with `enable_error`, install kept). Listing DTOs gain `category`,
  `category_label`, `featured`; list gains `categories` counts. OpenAPI, TS and Go clients
  regenerated. No public delete targets (SD-013: additive, no shim).
- **Extensibility/hooks/config.** `marketplace.json` accepts `url` and `git-subdir` sources and the
  Codex index `.agents/plugins/marketplace.json`; `x-compozy {category, featured, supersedes}` is
  honored only for curated sources. Client plugins load root `mcp.json`/`.mcp.json`, vendor
  placeholder aliases, tolerant server fields (`client_field_ignored`), `${NAME}` derived inputs
  (`client_placeholder_invalid`) and `auth` → OAuth. Unreadable source shapes keep the existing
  `unsupported_source` code (the spec's `marketplace_plugin_source_unsupported` was not introduced);
  missing required values keep `extension_inputs_required`. No hooks added; plugin hooks/commands
  stay ignored. No new config keys; the `compozy-plugins` preset (default on) is preset data and an
  existing disabled state is preserved.
- **User state.** No SQLite migration: category/featured/supersedes live in the refreshable catalog
  payload; old rows resolve their category on read.
- **Workspace data isolation.** Sections and category reads use the existing list scope, workspace
  and profile resolution; install-with-enable uses the existing scoped install and per-extension
  operation lock. Derived secrets go to the scoped vault, never to catalog payloads or logs.
- **Web.** Browse home by category (Featured + sections with View all), new
  `/marketplace/categories/<id>` route and window location, one-step Add with Set up / Ready /
  Turn on / Couldn't turn on + Retry, detail "From {source}" and `?setup=1`. Source-grouped sections
  deleted (internal hard cut).
- **Docs and official skill.** `packages/site/content/docs/marketplace/{index,sources}.mdx`;
  `skills/compozy/references/extensions.md` (Marketplace categories and Add, client compatibility);
  `COPY.md` Marketplace Terms; glossary "Marketplace category".
- **QA.** `docs/qa/scenarios/ET-web-marketplace-landing-browse.md`,
  `ET-web-marketplace-search-fanout.md`, `ET-cli-marketplace-search.md`,
  `ET-agent-plugin-marketplace-install.md`, `ET-agent-plugin-source-install.md`; integrated walk
  E2E-004 in S8.

## Project file explorer, file viewer, and session Changes — 2026-11-07

Owner: spec `.compozy/tasks/file-explorer/` (integration branch `feat/file-explorer`). Additive across
every public surface (SD-013); no delete targets in the public or user-state regimes. Slice evidence:
`docs/qa/reports/2026-11-07-file-explorer-s1.md`…`-s9.md`; integrated walk
`docs/qa/reports/2026-11-07-file-explorer-integration.md`.

- **HTTP / UDS / SDK:** twelve new `GET` operations, all `AppAccessAllowed` with profile read scope:
  files `listFileEntries`, `readFileContent`, `listSessionFileEntries`, `readSessionFileContent`;
  search `findFiles`, `findSessionFiles`, `searchFileContents`, `searchSessionFileContents`; changes
  `getSessionChanges`, `getSessionChangePatches`, `getSessionChangeContents`,
  `listSessionChangeBases`. Workspace forms take optional `worktree_id`; session forms resolve the
  bound worktree, else the project root, never the resumed CWD. OpenAPI and the TS/Go SDKs
  regenerated; the existing `searchSessionFiles` (composer) is unchanged. Every response `root`
  carries the public registry `workspace_id` (`ws_…`), never the project's internal identity
  (fixed during the integrated walk, BUG-20261107-files-root-internal-workspace-id).
- **Native tools / CLI:** new `compozy__session_changes` (toolset `compozy__sessions`, `RiskRead`;
  `session_id`, `workspace`, `scope`, `base`, `patch_paths` ≤ 20, `reveal`) and
  `compozy session changes <session-id>` (`--scope`, `--base`, repeatable `--patch`, `--reveal`;
  domain failures exit 1 with their code). No file list/read/search tools or file CLI verbs (Q6, Q12).
- **Extensibility / hooks / config:** no hook, manifest, extension protocol, or `config.toml` key
  change. `[desktop] editor_command` keeps its meaning and is the "Configured editor" Open in target.
  The desktop product bridge gains `files.listOpenTargets` and `files.openWith` (fixed built-in
  catalog: VS Code, Cursor, Zed, Sublime Text, IntelliJ IDEA, WebStorm, GoLand, Xcode, plus
  Finder/File manager reveal via `showItemInFolder`; login-shell PATH detection; `shell:false`;
  main-frame only). The native confirmation now also covers in-root credential files.
- **User state / workspace isolation:** no SQLite or migration. Reads are confined to registered
  project and worktree roots (realpath plus open-time containment); responses carry no absolute
  paths and `.git` is never served. Every git call runs through one read-only policy (fsmonitor,
  hooks, filter drivers, textconv, external diff neutralized; subtree-confined for repository
  subdirectories). Sensitive basenames and in-root symlinks to them need explicit `reveal=true`;
  app tokens get `403 reveal_forbidden` (Q13). User-scope sessions have no root
  (`409 root_unavailable`); out-of-scope profiles see `404`. Client-only keys:
  `compozy:session:review-panel:v1`, `compozy:files:v1:<workspace_id>`, `compozy:files:search:v1`,
  and `compozy.open-target` (remembered Open in target, default `configured`).
- **Web:** session Review panel (Changes · Files) beside the Inspector; `files` OS app (dock after
  Agents, palette "Open project files", project context menu "Open files"); transcript paths open
  the viewer on a plain click on every client, the hover "Open in editor" button is retired, and
  desktop Cmd/Ctrl-click opens the remembered target. Turn "Changed files" rows link to Changes; the
  PR chip gains "Review changes". The explorer gains Go to file (Cmd/Ctrl+P), a Search pane
  (Cmd/Ctrl+Shift+F, `git grep` with a walk fallback), and Find in file (Cmd/Ctrl+F), all scoped to
  the explorer with no window-manager chord changes. New `@compozy/ui` primitives `FileTree`,
  `CodeViewer`, `DiffViewer` (Pierre, exact pins). New Go deps: `github.com/junegunn/fzf`
  (`src/algo`, `src/util` only), `github.com/charlievieth/fastwalk`, `github.com/bluekeyes/go-gitdiff`.
- **Window manager / palette (internal):** the `files` app ID joins the daemon app inventory
  (`internal/cmdpalette/corecmds`, palette `app.open.files`); `internal/windowmanager` removes a
  project's Files window when the project is unregistered.
- **Official skill / Docs / QA:** `skills/compozy/references/native-tools.md` (Session changes),
  `runtime-operations.md` (`session changes` CLI), `desktop.md` (viewer-first links, Open in targets,
  remembered modifier-click target), `worktrees.md` (reviewing a worktree's changes), and
  `app-sdk.md` (file/changes routes, `reveal_forbidden`). Site: new `files/` category ("Files and
  changes": `index`, `tutorial`, `review-panel`, `file-viewer`, `search`, `files-app`, `open-in`),
  `use-cases/review-a-change.mdx`, `sessions/index.mdx`, and
  `configuration/config-toml.mdx`; generated CLI page `cli/session/changes.mdx`. QA: updated
  `APP-open-transcript-paths-in-editor`; new `ET-session-review-files`, `ET-session-review-changes`,
  `ET-files-app`, `APP-open-in-targets`, `ET-files-search`.

## File viewer previews and raw file bytes — 2026-11-13

Owner: issue #1605 (branch `feat/files-preview`). Additive (SD-013); no delete targets.

- **HTTP / UDS / SDK:** three stable `GET` operations, `AppAccessAllowed` with profile read scope:
  `readFileBytes` (`/api/workspaces/{workspace_id}/files/raw/{path}`), `readWorktreeFileBytes`
  (`.../worktrees/{worktree_id}/files/raw/{path}`, worktree in the path so relative assets resolve),
  and `readSessionFileBytes` (`.../sessions/{session_id}/files/raw/{path}`). `Range`/`If-Range`/
  `If-None-Match` via `http.ServeContent`; extension-only `Content-Type` allowlist (html/js/xml are
  `application/octet-stream` + `attachment`), `nosniff`, `sandbox` CSP, CORP `same-origin`,
  `private, no-cache`, weak ETag. Sensitive files always `403 sensitive_file` (no reveal). HTTP only:
  `Sec-Fetch-Site: cross-site|same-site` without an app token is `403`. OpenAPI and TS/Go SDKs
  regenerated. The production web CSP is unchanged.
- **Native tools / CLI / extensibility / hooks / config:** none.
- **User state / workspace isolation:** no SQLite or migration. Streams reuse the reader's
  confinement (`projectfiles.FileReader.Open` shares `Read`'s realpath, `os.Root`, regular-file, and
  open-time identity checks); worktree and session roots resolve exactly as the content routes do.
- **Web / Docs / skill:** Files viewer Source/Preview/Split (frontend half of #1605);
  `packages/site/content/docs/files/{file-viewer,files-app}.mdx`; `skills/compozy/references/app-sdk.md`.

## Oversized invoked skills deferred to `compozy__skill_view`

Owner: `fix/oversized-skill-deferred-delivery`. QA:
`docs/qa/scenarios/ET-session-slash-commands-inline.md` (2026-11-06 impact and verdict).

- An invoked skill body above `MaxSkillBytes` (24,000), or one that no longer fits the remaining
  `MaxInvokedSkillBytes` (64,000) turn budget, is no longer a dispatch failure (`invoked skill
  context too large`, reported as an indeterminate prompt dispatch). Its `<skill>` entry keeps the
  source-qualified identity and carries `<deferred-instructions command_id bytes>` directing the
  agent to `compozy__skill_view` with the same `command_id`. Skills that fit stay inlined in order.
- Native tools, CLI verbs/output, HTTP/UDS routes and DTOs, hooks, extension SDKs, config keys and
  SQLite are unchanged; only the agent-facing turn text changes. `command.ErrSkillContextTooLarge`
  was internal and is deleted (internal regime). Workspace data isolation: the deferred read goes
  through the existing session-bound, source-fenced `command_id` path.
- Official skill `skills/compozy/`: `references/tools-and-skills.md` documents deferred delivery.
  Web/Docs: no change; the site never documented the limit.

## Disable providers you don't use — issue #1326

Owner: `feat/disable-providers` (spec `.compozy/tasks/provider-enable-toggle/`). QA: new
`docs/qa/scenarios/RT-provider-enable-toggle.md` plus the provider settings, runtime selector and
usage scenarios updated by the spec's QA task.

- Config (SD-013 additive, no migration): optional `providers.<id>.enabled` (default `true`),
  global and profile layers only; workspace and workspace-profile overlays are rejected at load and
  write. Disabling the effective `defaults.provider` is rejected
  (`provider_default_disable_rejected`). Lifecycle `providers.*.enabled` is Live.
- New diagnostic codes `provider_disabled` and `provider_default_disable_rejected`
  (CategoryProvider). Starts, resumes, runtime changes, spawns and loop/goal runs on a disabled
  provider fail with `provider_disabled` (409); running sessions continue.
- Fallbacks and roles: agent fallback chains and role fallbacks skip disabled routes
  (`fallback.route_skipped`, `reason=provider_disabled`); a role with a disabled primary uses its
  first enabled fallback, and a role with no enabled route reports `provider_disabled` (resolution
  error and role status diagnostic).
- Native tools: `compozy__config_set`/`compozy__config_get` accept the bool path; selection tools
  (`compozy__provider_models_list`, `compozy__subagent_capabilities`) omit disabled providers;
  session create/spawn and loop/goal starts return `provider_disabled`. No tool ID changes.
- HTTP/UDS (additive): `enabled` on provider inventory (reported for the selected profile) and
  settings payloads; new
  `PATCH /api/settings/providers/{name}/enabled`; workspace provider options and model catalog
  routes omit disabled providers. CLI `provider list` gains an `ENABLED` column / `enabled` field;
  `config set` output gains additive `warnings`.
- Hooks, extension SDKs and manifests: unchanged; extension model catalog sources are filtered at
  read time. Gateway providers are a separate concept and untouched. Workspace data isolation:
  unaffected (the key is not workspace-scoped).
- Web: Settings → Providers switch, Disabled group and filter; pickers and usage surfaces drop
  disabled providers. Docs: config reference and provider docs; official skill `skills/compozy/`
  `references/configuration-providers.md` documents the key.

## Usage backoff, one collection per account, sign-in after restart — issue #1302

Owner: `fix/usage-backoff-signin-boot`. QA: `docs/qa/scenarios/ET-provider-usage-surfaces.md`,
`docs/qa/scenarios/MS-web-provider-auth-gate.md`; run report
`docs/qa/reports/2026-11-05-usage-backoff-signin-boot.md`.

- Provider usage DTOs, routes, native tools (`compozy__provider_usage_*`), config keys and the
  stream are unchanged; only values change. A `429` cools the account down for at least 5 minutes
  and backs off 5→10→20→40→60 minutes per credential identity until a success. Profiles that target
  the same account share one collection. State is in memory only; no SQLite change.
- After boot the daemon probes each installed `native_cli` provider's `auth_status_command` once
  (two at a time) and records verdicts through `AuthVerdicts.Record`; `GET /api/providers`,
  `compozy provider list` and Settings read them. No route, DTO, or verdict fingerprint change.
- Public CLI (SD-013 additive): `compozy provider auth status` probes `native_cli` providers through
  the local daemon socket when it answers and adds `probe_source` (`daemon`|`local`); new `--local`
  flag restores the in-process probe; `--remote` and `--no-probe` are unchanged; `--local --remote`
  is rejected. Generated CLI docs regenerated.
- Web: Settings → Providers Ready dot uses the success tone (label stays muted); no new primitive.
- Hooks, extension SDKs, workspace data isolation: unaffected. Official skill `skills/compozy/`:
  `references/agent-definitions.md` (auth status routing, startup check) and
  `references/runtime-operations.md` (usage sharing and backoff) updated.

## Script source approval before the first check-in — issue #1258

Owner: `fix/issue-1258-approve-before-first-check` (PR #1262). QA:
`docs/qa/scenarios/MS-always-on-check-in-sources.md` §7.5–7.8.

- HTTP/UDS DTOs gain additive fields only (SD-013 additive, no shim): instance
  `sources[].awaiting_approval`, `sources[].script_sha256` and `sources[].script_path` (the
  approval's identity) on every agent-instance read, and
  `scripts[].path` on `GET /api/agents/{name}/heartbeat/sources`. OpenAPI, the TS client and the Go
  client were regenerated. The approve/revoke routes, their CAS-by-hash body,
  `source_script_changed`, operator-only and extension-owned gating, `status` values, CLI verbs,
  native tool IDs, hooks, config keys and SQLite are unchanged.
- The daemon reads approval from the script's bytes with the poller's own key (profile, resolved
  definition dir, name) and the poller's daemon-level `scripts_enabled`, via the shared
  `source.ApprovedScript`. A never-polled or paused
  placement therefore reports the wait. Scripts that can't run (disabled, extension-owned,
  missing, not executable) report nothing to approve.
- Data boundaries: the bell reads the existing per-profile always-on instance list (same query
  key, `agent_instance.updated` live merges, 30 s staleness), and the hash travels with the
  operator's own read scope. Approval from Heartbeat or the bell invalidates the instance lists
  and that agent's source catalogs. No secrets are exposed: the hash and the local script path
  are operator-scoped.
- Web: Heartbeat gets a Sources section with an approval notice per waiting script, and rows only
  report status. The menubar bell gets a "Scripts to approve" group whose count joins the bell
  count. Desktop Open script uses the existing `files.openInEditor` bridge.
- Docs: `packages/site/content/docs/agents/heartbeat.mdx` names both app surfaces. Official skill
  `skills/compozy/`: no change (the CLI/native approval flow is unchanged).

## SQLite contention isolation — issue #1227

Owner: `fix/issue-1227-sqlite-contention`; implementation and acceptance receipts:
`docs/qa/reports/2026-11-03-sqlite-contention.md`.

- Native tools, CLI verbs, HTTP/UDS DTOs, Observe filters/cursors, hooks, extension SDKs and config
  keys retain their shapes. Interactive acknowledgements and mutation authorization fences retain
  their commit boundaries. The existing status array gains a telemetry migration-stream entry.
- Global/profile/transcript reads use independent read pools. Background producers batch writes,
  health coalesces dirty observations and flushes on clean shutdown, and transcript reduction runs
  before the publication write lock. Existing profile/workspace read boundaries remain enforced.
  Core/telemetry PASSIVE checkpoints use owned maintenance connections outside writer admission
  and are joined before final close; indexed telemetry cleanup is bounded to 64 rows per item.
  Session periodic checkpoints also run on an owned, guarded maintenance connection outside the
  event writer queue; successful close joins maintenance before releasing the database family.
  An expired close returns its deadline error while owned cleanup retains active connections; a
  later close can join that cleanup. Newly integrated check-in source writes share admission too.
  If a failed callback destroys its transaction/savepoints, healthy queued peers retry separately
  after rollback; ambiguous commit failures are never replayed by this recovery path.
- Append-only migrations relocate event summaries into `compozy.db.telemetry.db`, preserving every
  value and cursor with resumable verified copy/acknowledgement. Core outbox events preserve atomic
  lifecycle durability. Deleted scopes are hidden immediately and cleaned in bounded batches.
- Backup/file-location docs and `skills/compozy/references/runtime-operations.md` name the complete
  database family and missing-file refusal. Web needs no new control or copy.
- QA owners: `MS-daemon-host-load-governance` and `RT-session-catalog-server-scope`. CI owns the
  paired 30-session/1 GiB experiment and isolated real-daemon walk. The upgrade and daemon walk
  passed; remaining traced-retention failures and their repairs are explicit in the report.
  Writer admission, file identity and supported secondary-client exclusion are inventoried there.

## Check-in sources for always-on agents — 2026-11-04

Owner: spec `.compozy/tasks/heartbeat-sources/`. Always-on agents can ask an external system what is new on each check-in without a model turn.

- **Native tools.** New read-only `compozy__agent_heartbeat_sources`. No tool approves or revokes scripts (operator-only). `compozy__agent_instance_get` and `compozy__agent_instance_check` results gain `sources`. No tool writes source scripts.
- **CLI/HTTP/UDS.** `compozy agent heartbeat sources`, `sources approve|revoke` (operator-only; agent credentials get `source_approval_operator_only`); `GET /api/agents/:name/heartbeat/sources` / UDS `agent.heartbeat.sources`; instance reads and dry-run checks gain `sources`; proposal provenance gains `kind:"source"`.
- **Extensibility and hooks.** New provide surface `heartbeat.source` (`heartbeat/source_poll`, describe `heartbeat_source_kinds`), SDK helpers, scaffold `heartbeat-source-go`. `forge-github` provides `heartbeat.source` kind `issues`. Extension-shipped `sources/` scripts never run. Hooks unchanged.
- **Config.** `[agents.heartbeat.sources]`, daemon-wide (overlays are ignored with a warning) and restart-required. Keys: `scripts_enabled`, `timeout`, `max_concurrent_polls`, `max_per_agent`, `max_items`, `max_output_bytes`, `max_state_bytes`, `failure_threshold`, `env_allow`.
- **Workspace data isolation.** Source state is per instance, and so per profile and workspace. Scripts run with cwd = the instance's workspace root or the User `work_dir`, and get no `session_env`. Extension kinds resolve the agent instance's own workspace extension instance. Catalog reads follow the agent's scope.
- **User state.** `HEARTBEAT.md` `context.sources` (additive; older daemons reject it on downgrade). New tables `agent_instance_source_states` and `heartbeat_source_script_approvals` and a widened wake-reason CHECK (`source_poll_in_flight`), in append-only migrations `00187` (tables, reason CHECK) and `00188` (approvals cascade with profile deletion). No file is rewritten on upgrade.
- **Runtime behavior.** Only for instances with sources: off-tick polling, a source-aware gate, cadence without quiet backoff (a `more` batch wakes at `agents.heartbeat.min_interval`), and proposal folding. Instances without sources are unchanged.
- **Web.** Check-ins page source rows, Add source dialog, report provenance. No new page.
- **Docs and official skill.** heartbeat.mdx, config-toml.mdx, extensions manifest/develop, tutorial "Watch new GitHub issues"; `skills/compozy/references/{agent-definitions,configuration,extension-authoring,native-tools}.md`; glossary "check-in source".
- **QA.** New `docs/qa/scenarios/MS-always-on-check-in-sources.md`; extend `MS-web-stays-on-reports.md` (source provenance).

## Preserve agent runtime selection across kind changes — 2026-11-03

The Web create draft keeps an explicit runtime when switching between workspace On-demand and
global Always-on if the destination catalog contains its provider. A destination without that
provider clears all runtime overrides. Native tools, CLI/HTTP/UDS contracts, hooks, configuration,
SDKs, and stored data are unchanged. No migration or official skill change is needed. The owning
QA scenario is `MS-web-agent-create-simple-advanced`; existing always-on browser journeys verify
creation after choosing a model before changing kind.

## Always-on vocabulary alignment (v0.5.1) — 2026-11-03

Owner: issue #1199, spec `.compozy/tasks/vocabulary-alignment/`. This is a public-surface rename of `stays_on` to `always_on`. The shims are removed in the release after v0.5.2 (#1239).

- **Native tools / CLI / HTTP / UDS**
  - Tool IDs, routes, verbs and hook names are unchanged.
  - `kind` changes:
    - Request enums accept `on_demand`, `always_on`, or the deprecated `stays_on`. `DuplicateAgentOverrides.kind` gains the enum.
    - Responses emit `on_demand` or `always_on` on unchanged `string` fields.
    - The deprecation is logged by the daemon (`source=request`) or written to CLI stderr. No result field is added.
  - Error code `agent_not_stays_on` becomes `agent_not_always_on`.
  - Reason `definition_not_stays_on` becomes `definition_not_always_on`.
  - `--kind stays_on` is accepted with a stderr warning.
  - The OpenAPI document, the TypeScript and Go SDKs, and the native tool catalog are regenerated.
  - Tool descriptions and the startup section say always-on. The section is renamed `always_on_doctrine`.
- **Extensibility / hooks / config**
  - Extension AGENT.md files may keep `kind: stays_on` through v0.5.1.
  - `[agents.stays_on]` is read as `[agents.always_on]`, with a warning.
  - `compozy config` and `compozy__config_*` accept the old paths and write the new ones.
  - No hook or manifest field is renamed. The `agent.instance.*` hook payload `reason` now carries `definition_not_always_on`, and the release note says so.
- **User state / workspace isolation**
  - One Goose migration:
    - rebuilds the `agent_heartbeat_wake_events` reason CHECK, copying every row with the value mapped;
    - updates `agent_instances.pause_reason`;
    - updates `resource_records.spec_json` `$.kind` for agent rows.
  - No row is dropped.
  - Daemon-owned AGENT.md files (`$COMPOZY_HOME/agents` and `$COMPOZY_HOME/profiles/<p>/agents`) are rewritten at boot. Only the top-level `kind` value changes.
    - The rewrite is nofollow and compare-before-publish, and it preserves the file mode.
    - Each rewrite and each skip is logged.
  - Repository, workspace-profile, and extension AGENT.md files are never rewritten.
  - `config unset` through either spelling clears both tables in the selected file.
  - Isolation is unchanged.
- **Official skill / Web / Docs**
  - Updated:
    - `skills/compozy/` (`SKILL.md`, `agent-definitions.md`, `runtime-operations.md`, `native-tools.md`, `configuration.md`, `tools-and-skills.md`, `agent-memory.md`)
    - site docs (agents, sessions/permissions, sessions/subagents, configuration/config-toml, cli/agent, automation/events, examples, migration)
    - glossary and `COPY.md` Surface Names rows
    - the live QA scenarios listed in `_tests.md`, plus every `docs/qa/scenarios` file the vocabulary gate matched
    - the v0.5.1 release note `.release-notes/always-on-vocabulary-v0.5.1.md` with Migration notes, and the root and site migration guides
  - The web copy and identifiers are hard-cut.
  - Permission labels now read Accept edits, Auto-review and Full access.
  - Agent setup now reads Setup, Instructions, Heartbeat, Memory and Tools.

## Open transcript file paths in the editor — 2026-11-03

Owner: spec `.compozy/tasks/open-paths-in-editor/` (issue #1167). Additive across every public
surface (SD-013); no delete targets.

- **Native tools / CLI / HTTP / UDS:** no new tool IDs, verbs, or routes. `GET/PATCH
  /api/settings/general` gains `config.desktop.editor_command`. Both single-session reads
  (`GET /api/sessions/{id}`, `GET /api/workspaces/{ws}/sessions/{id}`) gain read-only `working_dir`.
  OpenAPI and the TS/Go SDKs regenerate. `compozy config get/set desktop.editor_command` works
  through the existing verbs, and `compozy__config_get` reads the key. `compozy__config_set` denies
  it (`ConfigPathForbidden`), which closes the zero-shell path for planting an editor command.
- **Extensibility / hooks / config:** new machine-only `[desktop] editor_command` (default `""`,
  lifecycle `Live`), rejected in workspace and profile overlays. No hook, manifest, or extension SDK
  change. The desktop shell now reads this one key over the loopback daemon API; it still never
  parses `config.toml`. `@compozy/ui` `StreamMarkdown` gains two generic opt-in props
  (`inlineCodeDecorator`, `localLinkComponent`), and default output is unchanged.
- **User state / workspace isolation:** no schema or migration. The open action exists only in the
  desktop app (loopback daemon, product main frame); browser, LAN, phone, and Gateway clients get no
  affordance, and the daemon exposes no open endpoint. Files outside the session's worktree or
  workspace root, files under a fixed credential set (`~/.ssh`, `~/.gnupg`, `~/.aws`, …), and every
  file in sessions whose root is home or above (User scope) require a native confirmation. UNC and
  device paths are rejected. The OS default handler is never used.
- **Official skill / Web / Docs:** `skills/compozy/references/configuration.md` (editor command),
  `skills/compozy/references/desktop.md` (open-in-editor note), site
  `configuration/config-toml.mdx` (`[desktop]` table; corrects "The shell does not read
  `config.toml`"), regenerated `lifecycle-matrix.mdx`. Web: transcript inline code and links on
  desktop, plus a Settings › General "Editor command" row. QA: new
  `APP-open-transcript-paths-in-editor`.

## Main CI contract co-ship repairs — 2026-11-03

Regenerate the Go client from the current API registry to restore its canonical operation file
boundaries. Add the already-shipped `compozy__session_mark_seen` mutation to the explicit
approve-edits catalog inventory, matching `compozy__agent_instance_mark_seen`; its refusal and
profile checks remain unchanged. Extract workspace-busy payload enrichment without changing HTTP
or UDS responses. No runtime behavior, hooks, config, migrations, Web, or official skill changes;
existing `RT-session-mark-seen` and error-payload suites own verification.

## Session profile move approval classification — 2026-11-03

The native `compozy__session_move_to_profile` descriptor now declares destructive risk and its
destructive flag, matching the archive and worktree release it performs. `approve-edits` and
`auto` therefore require approval through the existing policy. CLI, HTTP/UDS, Web, schemas, hooks,
config, and persisted data are unchanged. Profile write authorization remains enforced. The native
catalog is regenerated; the official skill needs no change because destructive approval is already
documented. QA coverage is recorded in `ET-session-move-to-profile`.

## Stream transports and queued window commands — 2026-11-03

Owner: issue #1180, branch `fix/stream-pool-websocket`. Chromium allows six HTTP/1.1 sockets per
origin, and three document-wide SSE streams held half of them for the page lifetime. Window-manager
commands then waited inside the browser and replayed in a burst.

- **Native tools / CLI / HTTP / UDS:** additive only. `GET /api/terminals/catalog-stream` and
  `GET /api/workspaces/{workspace_id}/terminals/stream` now accept a WebSocket upgrade (one SSE frame
  per text message) and an optional `last_event_id` query cursor; `Last-Event-ID` keeps precedence.
  `GET /api/provider-usage/stream` already accepted the upgrade; its spec now declares `101`. The SSE
  responses, event names, payloads and cursors are unchanged, so existing SSE clients need no shim.
  OpenAPI, the TypeScript client, and the Go SDK (`LastEventIDQuery`) are regenerated. No native
  tool ID or CLI verb changes.
- **Extensibility / hooks / config:** no manifest, hook, SDK-extension, or `config.toml` change.
- **User state / workspace isolation:** no schema, migration, or persisted layout change. The
  upgraded streams reuse the same handlers, so profile and workspace scoping are unchanged; the
  upgrade shares `prepareEventStream` origin checks and shutdown with the other WebSocket streams.
- **Official skill / Web / Docs:** Web opens provider-usage and terminal catalog sources over
  WebSocket. Window-manager commands carry a deadline from the click (8 s); a command still queued
  past it resolves unapplied and its in-flight request aborts. Docs: `sessions/index` (WebSocket
  stream list), `agents/provider-usage`, `skills/compozy/references/runtime-operations.md`. QA scenarios
  `ET-terminal-stream-resilience` and `ET-web-desktop-shell-lifecycle` are flagged for re-walk.

## Approve-all reads across workspaces and profiles — 2026-11-03

Owner: issue #1169, branch `approve-all-cross-workspace-reads`. Owner decision 2026-11-03 reverses
the part of User Scope Work ADR-003 that kept the profile axis and All projects aggregates out of
the permission mode. Security posture change: the built-in default mode is `approve-all`, so by
default agent sessions now read every profile and the aggregates.

- **Native tools / CLI / HTTP / UDS:** no tool ID, schema, route, DTO, error code, or reason code
  changes, so the generated catalog, OpenAPI, and SDKs are unchanged. Behavior: reads of another
  profile and aggregate reads follow the permission mode (writes still need the grant); a session
  tool with only a `session_id` is authorized against that session's own workspace and profile;
  `workspace_access_denied` and `agent_scope_denied` messages now name the denying axis. Results an
  agent reads outside its own workspace or profile are redacted at the native dispatch boundary.
  Operator, app-token and hosted-MCP operator paths are unchanged.
- **Extensibility / hooks / config:** no manifest, hook, SDK, or `config.toml` change. Post-call
  hooks and `tool.call.*` events see the redacted result for crossed calls. Audit events gain the
  `target_kind` value `unresolved` (additive).
- **User state / workspace isolation:** no schema or migration. Workspace isolation for
  `deny-all` is unchanged; `approve-reads` prompts for the new axes at the native-tool seam.
  Desktop `global`, other profiles' partitions, presence, and notification receipts stay
  operator-only.
- **Official skill / Web / Docs:** `skills/compozy/references/{native-tools,agent-definitions,
  runtime-operations}.md`, glossary, site docs (`sessions/permissions`, `sessions/index`,
  `profiles/index`, `user-scope/unrestricted-agents`, `all-projects/scripts`), QA scenarios
  `ET-workspace-access-mode-matrix` and `ET-workspace-access-prompt-outcomes`, release note. Web
  UI unchanged.

## Concurrent-session responsiveness audit — 2026-11-01

Owner: `perf/responsiveness-audit-20261101`, original baseline `de5ab2f4d`, integrated main `8c025ff8f`.
The owning evidence is `docs/qa/reports/2026-11-01-performance/README.md`, its package/system
inventory and linked measurement/review reports. This is an internal-code optimization;
unchanged public and persisted shapes need no compatibility shim or migration.
These statements describe the performance delta relative to its base. The integrated
Stays-on commit owns its new instance/memory contracts, migrations and identity dependencies;
this audit preserves them and records their source inspection and focused integration checks.

- **Native tools / CLI / HTTP / UDS:** existing IDs, verbs, flags, routes, DTOs, event payloads,
  ordering and scope authority remain. Scheduler capability/task projections, task-event
  snapshots, extension discovery, worktree aggregates and session catalogs do less repeated
  work. The worktree aggregate's permitted workspace selection reaches internal hydration
  first; HTTP/UDS response parity remains covered. Connection-only Web consumers reuse the
  existing `/api/status/identity`; full diagnostics remain on the existing status endpoint.
  Terminal approval selects one freshly constructed descriptor instead of rebuilding the
  full native catalog; IDs, schema metadata, permission policy and unknown-ID fallback remain.
- **Extensibility / hooks / config:** no manifest, hook, extension SDK or `config.toml` shape
  changes. Tool discovery takes a fresh per-request authority snapshot; development generation,
  attachment reach and enablement still apply. Skill metadata decodes the already parsed YAML
  node. Ordered hooks and their worker limits are unchanged.
- **User state / workspace isolation:** no SQLite schema, migration, persisted layout or
  workspace-file format changes. Queries use existing indexes and generated SQLC code.
  Profile/workspace filtering precedes rich projection where possible. Credential checks
  move outside the shared mutex with identity/publication fences; a late read cannot publish
  or clear another ownership generation. Positive read evidence, including unchanged-file
  evidence, also fences older reads; validation errors do not. Failed workspace resolution
  and retryable repository identity are not cached across later display rows, preserving
  transient recovery while batching successes and retaining stable negative identity policy.
  Failed PR-fact batches recover per key so a malformed persisted row cannot suppress valid
  siblings; successful batches remain a single read, and cancellation stops fallback work.
  A sequence-only collision on a credential mismatch triggers fresh evidence outside the mutex;
  application order alone does not establish observation order. Error classification is unchanged.
  Attachment checks retain authoritative retention,
  pins, scope and content verification. Package availability reuse is bounded and keyed by
  digest plus held-file identity/change evidence; installation always rehashes.
- **Web:** session/task/worktree invalidation avoids unrelated scopes; Dashboard/Loop bursts
  retain authoritative trailing reads and lifecycle fences. Loop/Home reconciliation belongs
  to each existing Query, so one pending read cannot block updates to healthy queries.
  Their shared subscription-local helper bounds a pending active cached read with the existing
  15-second/30-second refresh intervals, retaining promise identity and initial/disabled/static
  boundaries. No global HTTP timeout, cache authority or cross-subscription scheduler is added.
  Closed selectors/About defer
  unused work; restart consumers observe only relevant status fields. Terminal pane state
  drops identities removed by the authoritative catalog. No UI redesign or product-copy change.
  Accepted session retargets bind the new conversation or its loading state immediately,
  preventing live updates from keeping the previous conversation interactive under the new route.
  Keyed providers, composer replacement, drawer state and profile/workspace guards remain.
- **Docs / official skill:** the performance report, requested historical PR-template section
  and affected `docs/qa/scenarios/` notes record measures and verification limits. User-facing
  operations and skill contracts are unchanged, so `packages/site` and `skills/compozy/` need
  no behavioral documentation update. Local isolated fixtures use no production credentials.
- **Validation:** each optimization names its invariant and existing canonical suite before
  adding coverage. Real SQLite/Git/filesystem tests and focused race checks complement real
  QueryObserver/component tests. The report separately records concurrent-session browser
  observations, rejected experiments, tradeoffs and current-head CI; static audit is not
  runtime evidence. Heavy validation is assigned to CI under the user's explicit authorization.

## `@compozy/ui` → BnUI convergence — `theme-compozy`, contract tokens, single points

**Owning spec:** `.compozy/tasks/ui-bnui-convergence/_spec.md` (2026-10-31). Impact Analysis and
the delete targets are in Part II, and the decisions are ADR-001 through ADR-006. Implementation
slices link to this entry and update only the lines they change.

- **Native tools.** No change. No `compozy__*` tool, catalog or digest is involved.
- **CLI/HTTP/UDS.** No change.
- **Extensibility and hooks.**
  - Command palette icon tokens and extension manifest `icon` fields remain Lucide slugs
    (`internal/cmdpalette`, `internal/extension/manifest_profiles.go`).
  - The web registry `cmd-palette-icons.ts` only changes its import path.
  - No hook, skill or MCP surface changes.
- **Config.** No `config.toml` key changes. The Appearance fonts (`--user-font-*`) keep leading
  the theme stacks (ADR-006, UT-010, `theme-runtime.test.ts`).
- **Persisted user state.** Unchanged. Profile icons stay `lucide-static` slugs, validated against
  `internal/profile/lucide_icons.gen.txt` and rendered from the `lucide-static` sprite.
- **Workspace isolation.** Not applicable. This is build-time styling and module structure.
- **Web / Docs / official skill.**
  - `@compozy/ui` token vocabulary changes, and the change is internal-code hard cut:
    - `accent*` (orange) → `brand*`, tone and variant keys included;
    - `danger*` → `destructive*`, tone and variant keys included;
    - the gray `muted` ink → `muted-foreground` in every form;
    - bare `rounded` → the named utility of equal radius;
    - `accent`/`muted`/`secondary` take the contract meanings.
  - Contract values come from `packages/ui/src/bnui-theme.css`, a copy of BnUI `theme-compozy`.
  - Icons and toasts are imported only from `@compozy/ui`, and lint enforces it.
  - `packages/ui/CLAUDE.md`, `DESIGN.md` (via `make codegen`), the design-system lint plugin and
    the hand-mirrored copies follow the renames. The copies are `packages/launch-video`, the
    showcase and the mermaid theme.
  - `desktop/scripts/build-main.ts` resolves the boot values from the new sources and throws on
    unresolved `var()`.
  - `packages/site` keeps its appearance through a site override block (business rule 9).
  - Intentional visible changes (accepted ADRs):
    - the radius scale (ADR-003);
    - status emphasis inks (ADR-004): light `destructive`, `success`, `warning` and `info`, and
      dark `info`.
  - Affected QA scenarios: `ET-web-light-theme-readability`, `ET-web-theme-toggle-persists`,
    `ET-web-theme-system-follows-os`, `ET-web-appearance-fonts-sync` and
    `APP-theme-native-no-flash`.
  - The official `skills/compozy/` skill is not affected.
- **Cross-repo.**
  - BnUI (`reui-blocks`) gains `styles/themes/compozy.css`, the `@bnui/theme-compozy` registry
    item, parity/contrast/screen evidence, a §7 guide section and `icon-map.json` additions.
  - BnUI CI owns those checks.

## Worktree exit-plan read storm — 2026-10-31

Owner: `fix/worktree-exit-plan-status-refresh-loop`, PR #1121 (Web request storm on a
session bound to a worktree). `GET .../worktrees/{id}/exit`
refreshed the status with the emitting path, the Web ladder rereads the exit plan on
`worktree.status_refreshed`, and the exit query has no stale window, so every plan
read scheduled the next one.

- **Public surfaces:** the exit-plan read still refreshes and persists the cached
  status, and no longer emits `worktree.status_refreshed`. `GET .../status?refresh=true`,
  the CLI refresh, and settled actions keep emitting it. Event vocabulary, DTOs,
  OpenAPI, CLI, and UDS routes are unchanged.
- **Web:** the per-worktree stream coalesces lifecycle and terminal frames into one
  scope reread per quiet window (150 ms, with a 1 s ceiling so a steady trickle of
  frames cannot defer it) and pays a pending reread when the connection goes away, so
  the retained-history replay on first connect costs one reread. Each settled exit-plan
  read rereads the status key (a cached read that emits nothing), so the status strip
  follows the status the plan read persisted.
- **Isolation / persistence / native tools / extensions / hooks / config:** none.
- **Docs / official skill:** `worktrees/agent-surface.mdx` states which paths emit the
  frame; `ET-worktree-hook-event-contract` records the quiet read. `skills/compozy/` has
  no text on this frame.
- **Validation:** `TestExitPlan` case for the quiet read; `use-worktree-stream` hook
  suite for coalescing; local before/after request-rate measurement on a bound session.

## Release 0.4.6 catalog request repair — 2026-10-30

Owner: `fix/release-046-validation`, release PR #1042. The shell reuses the
operator attention summary for terminal approval counts instead of requesting a
second facets population on each catalog wake. The existing SQL aggregate retains
its workspace/profile intersections, including child sessions; list facets keep
their own population. No additional SQL read or page hydration is introduced.

- **Public surfaces:** HTTP/UDS attention-summary gains optional `terminal_approvals`
  entries with `workspace_id`, `profile_id`, and `count`. An omitted field means no
  pending approvals. Existing fields and operator-only authorization remain intact;
  OpenAPI and generated TS/Go SDKs co-ship. This is additive under SD-013.
- **Isolation / persistence:** exact profile IDs and workspace IDs select the badge;
  User scope maps to the empty persisted workspace ID. No schema, configuration,
  migration, native tool, extension, hook, or mutation-authority change.
- **Web / docs / official skill:** one shared refresh owner retains live wakes,
  disconnected fallback and error backoff. Terminal operating docs and affected
  catalog QA scenarios describe the additive read model.
- **Validation:** existing store, transport and OS hook suites own focused checks.
  The unchanged packaged desktop sixty-minute rate budget and broad gates remain
  CI-owned; local focused checks do not substitute for that pending evidence.

## Merge-train skip-link focus repair — 2026-10-29

Owner: merge train main CI run `40942387025`, web shard 2. Web-only focus styling
keeps Skip to content out of layout flow, preserving the desktop viewport and window
geometry. No native tool, CLI/HTTP/UDS, extension, hook, config, persisted-data,
workspace-isolation, or official `skills/compozy/` contract changes. The deep-link
isolation QA scenario records the failing journey and focused Chromium verification;
its existing E2E remains unchanged and full retest belongs to CI.

## Claude Keychain token refresh (#1023) — 2026-10-29

Owner: `fix/issue-1023-claude-keychain-access`; targeted evidence in
`docs/qa/reports/2026-10-29-issue-1023.md`.

- **Runtime / native tools / CLI / HTTP / UDS:** macOS Claude usage reads through the Apple
  `security` tool. Background intent checks ACL, partitions, unlock state, and confirmation flags
  without UI first. Explicit local intent may authorize directly. Existing fields and statuses
  remain; `keychain_read_timeout` is an additive error code in the existing unconstrained string
  field, mapped to `needs_consent` and Refresh. No DTO/schema/SDK shape changes or migrations.
- **Security / config / isolation:** `keychain_access` remains operator opt-in. Routed service and
  account, credential cache ownership, revocation, and profile boundaries remain authoritative.
  No shell, secret logging/persistence, or Keychain mutation. A short background deadline kills the
  process group; a check/read race can still show a brief prompt. No new hook or extension surface.
- **Web / docs / official skill:** the existing status model renders timeout recovery with its
  diagnostic. Provider usage docs, both affected QA scenarios, and `skills/compozy/` explain the
  metadata gate, stable reader, recovery, and race limit. No UI structure or copy framework changes.
- **Verification:** focused Go race tests and real macOS Keychain probes; isolated-daemon public
  API/CLI walk. Broad gates belong to CI per the issue's explicit instruction.

## TanStack data loading — 2026-10-28

Owner: branch `perf/tanstack-data-loading`; evidence and verification in
`docs/qa/reports/2026-10-28-tanstack-data-loading.md`.

- **Web:** settled pointer/keyboard intent warms dock app code and canonical data,
  session rows/cards warm only the selected transcript head, and caught-up session
  streams suppress redundant stale mount/focus rereads. Agents and Loop run loaders
  match their mounted consumers. Concurrent stream listener discovery shares one read.
- **Native tools / CLI / HTTP / UDS:** existing endpoints, DTOs and `compozy__*` IDs
  remain unchanged. Remote stream tickets remain individual; only listener discovery
  is shared. No public migration or compatibility shim is required.
- **Extensibility / hooks / config / workspace data:** no changes to hooks, extensions,
  config keys or persisted state. Profile/workspace authorization and query keys remain
  authoritative; speculative reads recheck scope after detail resolution. Cursor pages,
  stream fences, explicit invalidations and disconnected freshness remain intact.
- **Docs / official skill:** affected Web QA scenarios and the dated report co-ship.
  `skills/compozy/` needs no change because commands and operating contracts are unchanged.
  Local checks are affected suites, typecheck, lint and isolated real-daemon browser
  journeys. Global gates run in CI, as explicitly requested by the user.

## Subagent status review follow-ups (#993) — 2026-10-28

Owner: PR #993 review threads. Recovery settles a foreground native row from its committed tool
result before task summaries and reads each parent turn's transcript once. Finalization keeps a
known `child_activity` when the caller omits it. `subagent_summary.live` counts a resumed child, as
the rows and composer already do; the group clock hides while a resumed child works. **Public
surface (additive, SD-013):** `GET .../sessions/{session_id}/subagents` gains optional
`order=newest|urgency` (default unchanged); OpenAPI and TS/Go SDKs regenerated; the sidebar branch
pages most urgent first so a waiting or failed row is never behind "Show more". No migration,
config key, native tool, hook, extension SDK, or `skills/compozy/` change; isolation unchanged.

## Subagent activity panel — 2026-11-02

Owner: branch `feat/subagent-ui-proto`. Provider-native rows now keep the model and `subagent_type`
that later streamed events of the launching call name, and a running `usage` total (migration
`00173_schema.sql`, additive nullable columns). The composer panel drills into a subagent in place.

- **Native tools / CLI / HTTP / UDS:** additive only. `SubagentPayload.usage` (omitempty) in
  OpenAPI/SDKs and `compozy__subagent_status`/list results. A native row's `role` now carries its
  `subagent_type` instead of the fixed `general`; delegated rows are unchanged. No new routes or IDs.
- **Extensibility / hooks / config:** none; hook payloads keep their fields.
- **Workspace data / isolation:** existing rows read NULL usage and keep their role; writes are
  scoped to the row id and restricted to `provider_native`.
- **Official skill / docs / QA:** `skills/compozy/references/{native-tools,runtime-operations}.md`,
  `packages/site/content/docs/sessions/subagents.mdx`, `COPY.md`, `ET-web-subagent-card`.

## Subagent child activity and native task lifecycle — 2026-10-27

Owner: branch `fix/subagent-status`. Delegated rows gain a persisted `child_activity`
(`''|working|idle|stopped`, migration `00154_schema.sql`) that mirrors the child session after
settlement without touching status, result, delivery, or wake. Claude sessions request four raw SDK
task subtypes (`emitRawSDKMessages`) and settle background provider-native rows per task.

- **Native tools / CLI / HTTP / UDS:** additive only. `SubagentPayload.child_activity` (omitempty)
  in OpenAPI/SDKs, `compozy__subagent_status`/list results, and `session subagents show`. Provider-native
  rows keep their status/progress/result fields; they now settle earlier and may gain a result from a
  later task summary. A new `native_task` event type is persisted in the session ledger (visible in
  raw event reads) but is not a prompt-stream or transcript part. No new routes, IDs, or cancel authority.
- **Extensibility / hooks / config:** `subagent.settled` fires once per row; result enrichment is a
  normal row update. Claude session `_meta.claudeCode` gains `emitRawSDKMessages` for the Claude bridge
  only; existing options, wake exclusions, and other providers are unchanged. No AIR capability,
  native child sessions, or `backgroundSubagents` are advertised.
- **Workspace data / isolation:** lossless table-rebuild migration (existing rows read `''`); typed
  task observations are redacted like other transcript payloads; enrichment and replay are guarded by
  workspace, parent, parent turn, tool call, terminal status, and NULL result. `_claude/sdkMessage` passes
  the bound-session guard; foreign/fork ids are refused.
- **Official skill / docs / QA:** `skills/compozy/references/native-tools.md` and
  `runtime-operations.md`, `packages/site/content/docs/sessions/subagents.mdx`, and the
  `ET-web-native-subagent`, `ET-web-subagent-card`, and `ET-web-session-sidebar-threads` scenarios
  co-ship. Real Claude walks of the per-task lifecycle remain pending (see the native scenario).

## Appearance fonts (#984) — 2026-10-27

Owner: branch `feat/font-catalog-984`; plan `.claude/plans/font-catalog.md`, research
`.audits/exploration/20261027-163010-font-touchpoints/analysis/summary.md`.

- **Config and contract:** additive public surface (SD-013), no delete targets or migration.
  New global, live `[shell.appearance] ui_font` / `mono_font` (one family name, letters/digits/
  space/`-_.'`, ≤128 chars, `""` = default; invalid → `shell_config_invalid`). `GET/PATCH
  /api/settings/shell` gains optional `config.appearance` (PATCH: omitted preserves, `""` resets
  and deletes the key); HTTP and UDS share the route; OpenAPI, TS and Go SDKs regenerated. CLI
  `compozy config set|unset shell.appearance.*`. Native `compozy__config_*` allow-map unchanged
  (follows `shell.sessions.group_by`).
- **Web and desktop:** `--font-sans` / `--font-mono` lead with `--user-font-*`, set inline on
  `<html>` by `FontAppearanceSync` and replayed pre-paint by `/theme-boot.js`; the desktop boot page
  strips the override and keeps built-in fonts. Terminals load the new face, refit and re-propose
  PTY size on a live change. JetBrains Mono is a lazy chunk; the desktop grants `local-fonts` for
  the installed-font list. Mermaid diagrams and `--font-keys` keep their own fonts.
- **Isolation:** daemon-wide, not workspace- or profile-scoped; workspace overlays still reject
  shell keys. **Extensibility/hooks:** none. **Official skill:** `skills/compozy/references/
  configuration.md`. **Docs:** site `config-toml.mdx`, `COPY.md`; QA
  `ET-web-appearance-fonts-sync` plus impact notes on `APP-theme-native-no-flash` and
  `ET-web-font-assets-strict-csp`.

## Desktop update session continuity — 2026-10-27

Owner: branch `fix/update-session-continuity`; evidence in
`docs/qa/reports/2026-10-27-update-session-continuity.md`.

- **Runtime/CLI:** app-owned bootstrap provisions the verified replacement before requesting
  the existing durable restart operation over the configured local UDS. It no longer sends the
  user-stop signal. The existing session checkpoint/admission and subagent recovery owners
  retain their safety gates, ordering and exactly-once continuation identities. The daemon
  captures its executable path before an atomic binary rename can redirect Linux relaunch.
  Linux bootstrap also preserves the original path when replacing a released daemon that
  resolves its executable only at restart time: link the recovery copy, then atomically
  publish the new binary without renaming the running executable to the backup path.
  Runtime backup removal follows coordinated restart so an executing Windows binary can exit.
  Failed provisioning keeps live work; failed restart retains its backup and reports the error.
  Successful replacement retains the public bootstrap `provision` resolution through readiness.
- **Native tools / HTTP / UDS:** no new routes, DTOs, CLI flags or `compozy__*` IDs. Existing
  restart and session read surfaces remain authoritative. Explicit user stop stays cancellation.
- **Extensibility / hooks / config / data isolation:** no schema migration, config key, provider
  credentials or hook changes. No new store or recovery scheduler. Bootstrap targets only its
  local runtime home and its custom socket, including when the operator has a remote daemon
  connection selected.
- **Web / Docs / official skill:** no presentation workaround. Web receives the repaired
  runtime state. The desktop operations documentation and four affected QA scenarios co-ship.
  `skills/compozy/references/desktop.md` already describes verified bundle provisioning and
  runtime-owned lifecycle controls; its commands and ownership guidance remain unchanged.
- **Verification:** extend the existing bootstrap suite, daemon restart suite and native
  E2E-016 update journey. Native installation uses isolated fixture apps/homes and real daemon,
  storage and ACP subprocesses; it does not certify the published signing/distribution chain.


## Session responsiveness — 2026-10-26

Owner: branch `perf/session-responsiveness`; measured evidence and remaining work in
`docs/qa/reports/2026-10-26-session-responsiveness.md`.

- **Runtime and database:** compute catalog sort keys once, resolve board PR/default
  branch facts by workspace JSON key, and hydrate only active family members for detail
  relations. Session scope, ordering, exact totals, cursor fences and active overlay
  remain authoritative. Reuse the existing one-minute repository identity window for
  missing/local origins; cancellation, deadlines and runner-start failures do not enter
  that cache. No schema or persisted-data change.
- **Web:** combine each session cache wake into one TanStack invalidation. Live, usage,
  mutation, inactive-cache and profile-lens reread semantics remain intact; stream
  debounce/detach behavior is unchanged. Catalog reconciliation retains its trailing
  read and stopped-transcript obligations with fewer cache traversals. A pinned core
  dependency patch lazily creates tool pipelines and disposes them with their runtime,
  including abandoned React renders and normal session closure. Authoritative geometry
  subscribes at the window layer; shell chrome reads window membership and attention
  indicators, and the closed desktops overview suspends its geometry projection. Opening
  the overview reads current state immediately. Model-catalog projections retain their
  collections until provider/catalog inputs change, and agent create/duplicate callbacks
  capture stable mutation functions. Provider order, auth gating, refresh/recovery, and
  draft behavior are unchanged. Profile-selection writes survive document reload using the
  existing settings transport's keepalive pattern, retaining optimistic switching and failure
  rollback. Window persistence and live-data ownership are unchanged.
- **Native tools / CLI / HTTP / UDS:** existing session list/status/board results retain
  their schemas and semantics. No generator, SDK contract or public tool ID changes.
- **Extensibility / hooks / config / isolation:** no new hooks, extension behavior,
  settings, credentials or cross-workspace reads. Repository identity errors use the
  existing per-root bounded freshness window; provider/forge response freshness is unchanged.
- **Official skill / public docs:** `skills/compozy/` and product instructions need no
  change because public workflows are unchanged. The performance report and existing
  streaming/board QA scenarios co-ship. Browser memory, API and board evidence are recorded
  in the owning report; the existing desktop-shell lifecycle scenario also covers the
  unchanged 11-window performance envelope. Model-catalog cold-open and agent-create
  scenarios record the projection follow-up; the profile-switcher scenario records immediate
  reload persistence. Complete delivery gates are tracked on PR #983.

## Hosted MCP proxy reconnect after a model switch — 2026-10-19

Owner: session `sess-dcba53bda9072a50` nonce-invalid incident. Releasing the authenticated current
proxy rearms its existing launch for one replacement proxy within `tools.hosted_mcp.bind_nonce_ttl_seconds`.
Concurrent binds still fail closed; a stale release cannot reopen or extend the current window, and
session stop or a new launch invalidates the previous credential. Peer/binary checks, workspace/profile
scope, active-run identity and tool authorization remain unchanged. No persisted shape, migration,
public DTO, CLI flag, native tool ID, hook, extension SDK or config key changes. Web and site need no
production changes; the official `skills/compozy/` operating contract is unchanged. Regression owner:
`TestHostedServiceBindNonceLifecycle`; QA owners: `RT-agy-acp-provider` model-switch slice and `ET-048`
proxy-reconnect slice. The isolated real Agy 1.4.1 walk exercises Flash → Argon → Flash with successful
workspace reads and an unchanged ACP session ID. The operator chose code-only delivery: the live
daemon and original session are not restarted or modified.

## Agy session reasoning selector — 2026-10-19

Owner: session model-picker reasoning regression. The built-in `agy` now enables the existing
`acp_option` strategy, so model-specific `thinking_level` values survive catalog projection and reach
the shared reasoning slider. Explicit `models.reasoning.apply = "none"` overrides still win; no model
IDs or effort levels are invented. Native provider/model/session tools and CLI/HTTP/UDS reuse their
existing contracts. Hooks, extension SDKs, config keys, persisted shapes, and workspace/profile
isolation are unchanged; no migration or compatibility adapter is needed. Web needs no production
change. The provider site guide co-ships; official `skills/compozy/` already documents thought-level
selection and requires no contract change. Regression owners: the daemon Agy catalog/context suite
and the existing AGY picker-to-prompt browser case; QA owner: `RT-agy-acp-provider` reasoning slice.

## Authored inline code whitespace review repair — 2026-10-24

Owner: post-merge audit of PR #968. `StreamMarkdown` authored mode preserves consecutive spaces
in inline code without applying whitespace preservation to list containers or fenced code.
The session transcript browser scenario and ACP fixture co-ship the send/reload regression.

- **Web/Docs:** user-message rendering only; owning QA is
  `docs/qa/scenarios/RT-session-transcript-whitespace.md`. Assistant rendering is unchanged.
- **Native tools, extensibility/hooks/config, workspace data, official skill:** no contract,
  persisted bytes, schema, authorization, or `skills/compozy/` changes.

## Interrupted worktree removal review repairs — 2026-10-24

Owner: post-merge audit of PR #964. Existing CLI/HTTP/UDS removal and
`compozy__worktree_remove` retain their schemas and force acknowledgement. Empty orphaned
checkouts now respect Git locks; retries and boot recovery clear the saved Git entry before
tombstoning an absent checkout. Identity mismatch or cleanup failure remains retryable.

- **Isolation and data:** validate the saved admin directory and backlink under the repository
  lock; remove only that entry, never prune unrelated worktrees. No schema or migration change.
- **Hooks/extensions/config:** existing hooks and configuration stay unchanged; the removed event
  occurs only after directory and Git registration cleanup succeeds.
- **Web and official skill:** existing removal/refusal flows and the documented force policy
  remain valid; no Web, tool descriptor, SDK, or `skills/compozy/` contract change is required.
- **Docs/QA:** `packages/site/content/docs/worktrees/removal-and-recovery.mdx` and
  `docs/qa/scenarios/RT-worktree-reconcile-branch-safety.md` cover lock acknowledgement, interrupted
  cleanup, and identity mismatch. Real-Git lifecycle regressions own these invariants.

## Sessions Kanban — session PR link, `waiting` badge, board columns — 2026-10-24

**Owning spec:** `.compozy/tasks/sessions-kanban/_spec.md`. Impact Analysis is in Part II, the
decisions are ADR-001 through ADR-004, and the exploration is in `analysis/` (2026-10-23, revised
after peer review round 1). Implementation slices link to this entry and update only the entries
they affect.

- **Native tools.**
  - `compozy__session_list` gains the `board_column` and `children` input filters.
  - `compozy__session_list` and `compozy__session_status` results gain these fields: `branch`,
    `pull_request`, `pull_request_lookup`, `board_column`, `parent_title` and `children`.
  - The badge enum adds `waiting`.
  - No new tools; the catalog and digests regenerate in the same slice.
- **CLI/HTTP/UDS.**
  - CLI: `compozy session list` gains `--column` and `--hide-children`, and there is a new
    `compozy session pr <id> [--refresh]`.
  - `GET /api/sessions` accepts `board_column` and `children=exclude`, applied before pagination.
  - `GET /api/sessions/facets` adds `board` inside every existing facets object.
  - New routes: `POST /api/sessions/{id}/pull-request/refresh` (app-token allowed, like
    `GET /api/sessions/{id}`) and `POST /api/workspaces/{workspace_id}/worktrees/{worktree_id}/exit/prepare`
    (app-token denied, like the exit plan; resolves the native PR capability with an 8 s bound so plain
    exit-plan reads stay provider-free).
  - Session payloads gain seven fields (including `waiting_on`), and the badge gains `waiting`; monitors become the `active_monitor` work signal.
  - All of this is additive public surface (SD-013 ladder (a)); nothing is retired. OpenAPI and
    `@compozy/client` regenerate in the slice that adds each field.
- **Extensibility and hooks.**
  - The `forge/status` result of `forge.provider` keeps every existing field. It gains optional
    `checks`, `review_decision`, `mergeable`, `updated_at`, `selection` and `retry_after` (the last
    only together with `cause`, carried through the extension and daemon error adapters). Older providers keep
    working; their missing facts render as unknown.
  - The GitHub provider fills the new fields through paginated GraphQL with aggregate check counts.
  - No hook event, Host API, manifest or MCP changes.
- **Config.** None.
- **Workspace data isolation.**
  - New table `forge_pull_requests`, keyed by `(workspace_id, repo_key, branch)`. It cascades on
    workspace delete and is read only within the session/workspace read scope.
  - `worktree_forge_status` rows with a branch and a parseable `pr_url` (which gives the repository
    identity) are copied into it; the table is renamed to `worktree_forge_status_legacy`. Every
    row is retained, and the legacy table is never read (migration `00153`). Dropping it requires a
    later signed-off ADR.
  - Managed delivery and cleanup keep their exact provider evidence local; they neither read nor write
    the display cache, and request a canonical refresh on completion.
  - New column: `sessions.branch`.
  - Child rollups and parent titles respect the read scope.
  - No credentials appear in payloads, logs or errors.
- **Official Compozy skill.**
  - `skills/compozy/references/runtime-operations.md`: `waiting`, board columns, `compozy session pr`.
  - `skills/compozy/references/native-tools.md`: the new fields and filters.
  - `skills/compozy/references/worktrees.md`: the PR display cache versus exact delivery evidence.
- **Web/Docs.**
  - `web/src/systems/session`: PR chip, `ToggleGroup` view toggle, board, cards, badge dictionary,
    60 s visible re-read.
  - `web/src/systems/os/lib/attention-delivery.ts`: toast copy.
  - `packages/site`: a "Sessions board" page with a step-by-step tutorial, the updated badges, and
    the generated CLI reference.
  - QA: `docs/qa/scenarios/` deltas ship per slice; the final QA pair walks the real GitHub PR.

## Stable release line v0.4.0 — 2026-10-23

Owner: plan `.claude/plans/stable-release-040.md`, branch `feat/stable-release-040`, with
`compozy/releasepr` v0.0.31 (stable predecessor includes prereleases; `Release-As` footer from the last stable tag).

- **Release surfaces (public, SD-013):** automatic releases follow the `RELEASE_AUTO_CHANNEL`
  variable (`stable` or `beta`) through `scripts/resolve-auto-release-identity.sh`; stable publishes
  the release PR version. The manual `legacy` dispatch option and its runbook are removed — v0.2 is
  end-of-life. The beta path stays available for explicit dispatch. GitHub/site release bodies cover
  only the range since the nearest tag, prereleases included. `cliff.toml` bumps the minor for
  feature releases. npm `latest` and Homebrew carry stable; CI cannot move the npm `beta` dist-tag
  (trusted publishing authorizes `publish` only).
- **Desktop:** builds accept `stable` (`COMPOZY_RELEASE_CHANNEL`, `release:config`/`release:collect
  --channel`). The `desktop_feed` dispatch input lets the bridge beta `0.3.0-beta.39` read
  `channel-stable`; `channel-beta` stays frozen on it. Stable publishes to `channel-stable` only;
  `compatibility-channels` plus `min-app-version` keep the bridge app served.
- **Native tools / extensibility / hooks / config:** no tool, hook, extension, or config-key change.
- **Update and CLI:** the beta track offers any newer stable release; desktop provenance accepts
  `stable`; npm guidance is `npm install -g @compozy/cli`. No persisted state shape changes.
- **Workspace data isolation:** not applicable — release tooling only.
- **Official skill / Web / Docs / QA:** `skills/compozy/references/runtime-operations.md`, README,
  site install/landing/migration/desktop-release pages, `MIGRATION_GUIDE.md`, and
  `REL-beta-channel-contract`, `REL-beta-install-paths`, `REL-beta-self-update` co-ship; the
  scenarios need a re-walk before the v0.4.0 publication.

## User scope work — `user-scope-work`, 2026-10-21

Owner: spec `.compozy/tasks/user-scope-work/` (prerequisite of `all-projects`), branch
`feat/all-projects`, slices U1–U5 + UW. Evidence: `docs/qa/reports/2026-10-21-all-projects-user-scope.md`.

- **Native tools:** every `workspace` input parses `"@user"` before registry lookup (User scope of the
  call's profile); WM/desktop/layout tools map it to the reserved `user` partition. User ↔ project and
  same-workspace/other-profile requests are cross-scope and reach `workspaceaccess` (typed `TargetRef`
  with kind `workspace|user|aggregate` and profile; no same-workspace shortcut across profiles).
  Sessions with effective `workspace_access: unrestricted` pass workspace-axis checks, may pass
  `profile`/`all_profiles`, and read aggregates (`requireOperatorOrGrantedAgent`); `global` and other
  profiles' partitions, presence leases, and notification receipts stay operator-only.
  `compozy__agent_create` and agent update tools reject setting/raising the grant
  (`workspace_access_operator_only`). Native loop request reads carry the authenticated profile.
- **Extensibility, hooks, config:** new `[user_scope] work_dir` (default `~`, profile overlay, `live`,
  validated at use → `user_scope_work_dir_invalid`). New strict AGENT.md `workspace_access`
  (`unrestricted`); marketplace/extension sources drop it (`workspace_access_untrusted_source`); older
  daemons reject files using it. Hook payloads for User work carry empty `workspace_id` and session
  `scope: "user"`; `tool.pre_call` still runs before the grant decision. No new hook events, extension
  permissions, or tool IDs. App tokens never carry the grant.
- **HTTP/UDS/CLI:** `@user` on route paths and selectors; `POST /api/sessions` `scope: "user"`
  (`session_create_scope_conflict`); session payloads add `scope` and `effective_workspace_access`;
  agent DTOs add `workspace_access`; errors `user_scope_unsupported`, `user_scope_worktree_unsupported`,
  `workspace_name_reserved`, `workspace_reserved`; `workspace_home_forbidden` extended to
  `COMPOZY_HOME`. CLI `--workspace @user` everywhere, `compozy session new --user`, `agent info` prints
  `workspace_access`. OpenAPI, TS/Go SDKs, and CLI reference pages regenerated.
- **Workspace data isolation and user state:** User is per profile and never a `workspaces` row; every
  User read filters `workspace_id ''` (or `NULL`) **and** `profile_id`; watch events compare exactly.
  Migrations: `00145` rebuilds `loop_config`, `loop_definition_snapshots`, `loop_ui_annotations`, and
  admission claims with `profile_id`; `00147` relaxes the session-folder/derivation owners for User;
  `00150` adds `sessions.effective_workspace_access` and `grant_ceiling` on tasks, automation
  jobs/triggers, and Loop runs (empty for existing rows); `00151` + `00152_user_scope_data.sql`
  (hand-written data migration) add `user_scope_migrations`, `user_scope_migration_archive`,
  `workspace_name_aliases`, rebuild `attention_workspace_mutes` and `tool_approval_pending` for User
  owners, re-key the `COMPOZY_HOME` pseudo-workspace into User per profile, merge
  usage/cursor/palette counters, archive collisions and workspace-only rows, and rename reserved
  workspace names; workspacedb `00005` adds the journal `legacy_import` ledger. Boot reconciliation
  copies journal rows and retained blobs (digest-verified, source kept as `.migrated`) and layouts
  (existing User layout wins) before User writers start, then deletes the registration only after a
  live schema reference scan. `keep_project` keeps worktree-bearing or Loop-target sources as
  projects. Session DB owner stamps and v1 creation profiles are never rewritten (User sessions use
  creation profile v2 with `@user`). `task_run_terminal_commands.workspace_id` stays `''` for User.
  Automation run attribution re-keys to `''` and keeps `NULL` unknown. Grant ceilings survive re-key.
- **Compatibility (SD-013):** reserved-name aliases resolve with a deprecation warning through v0.4.0,
  removed v0.5.0; `global` on data selectors resolves only a migration-created alias. Stored/emitted
  `"global"` values unchanged. Cross-workspace ADR-007 §1 superseded by USW ADR-003 for this one field
  (glossary + official references). Internal delete targets: every `globalWorkspacePath` use,
  `Request.TargetWorkspaceID`, the web `$HOME` binding and hidden-home partition.
- **Official skill (`skills/compozy/`):** `runtime-operations.md` (User scope and All projects),
  `native-tools.md` (Workspace Boundary `@user`, grant, WM partitions), `agent-definitions.md`
  (Unrestricted Workspace Access + authority matrix), `configuration.md` (`[user_scope]`, migration),
  `window-management.md` (Reserved Partitions); router row added in `SKILL.md`.
- **Web/Docs:** User switcher destination and desktop, New session in User, Unrestricted badge, agent
  editor Access field (UW). Site: `user-scope/` (overview, quickstart, unrestricted agents),
  `configuration/agent-md` and `config-toml`, `sessions/permissions`, `workspaces/resolver`,
  `workspaces/window-management`, `profiles/index`, migration guide; glossary entries User scope,
  Unrestricted grant, amended Cross-workspace access and Profile; release note
  `.release-notes/user-scope-work-*.md`.
- **Fixed during docs lab run:** User session create (reply-watch sender listing) and CLI/HTTP
  admitted prompts to User sessions failed; fixed in the docs slice with regression coverage.

## All projects — `all-projects`, 2026-10-21

Owner: spec `.compozy/tasks/all-projects/`, branch `feat/all-projects`, slices A1–A4 + AW1–AW4.
Evidence: `docs/qa/reports/2026-10-21-all-projects-user-scope.md`.

- **Native tools:** `compozy__window_*`, `compozy__desktop_*`, `compozy__layout_*` accept
  `workspace: "global"` for the operator only (binder, before registry normalization); every agent
  identity, including granted ones, is denied on `global`; other tools reject it. Window data binding
  is `route.search.workspace`. Native list tools keep workspace pinning and gain no aggregate params;
  aggregates are open only to operators and granted agents.
- **Extensibility, hooks, config:** no new hook events; workspace-unregistration retirement publishes
  on the existing workspace event channel. New `shell.sessions.group_by` (`none|project|profile`);
  `shell.sessions.scope` stays functional as legacy breadth intent through v0.4.0 (write warnings,
  `group_by` derived only while unset, `legacy_scope.revision` in `app_metadata`
  `shell.sessions.scope_revision`) and is dropped tolerantly in v0.5.0. `manual` sort accepted.
- **HTTP/UDS/CLI:** new app-denied operator aggregates `/api/loop-runs`, `/api/loop-requests`,
  `/api/loops`, `/api/worktrees`, `/api/terminals` (+ `/catalog-stream`, local only),
  `/api/automation/suggestions`, `/api/agents/aggregate`; `all_workspaces=true` + `workspace_ids` on
  sessions, tasks, task dashboard, overview, automation jobs/triggers/runs (existing omission
  populations, envelopes, and app access unchanged); errors `workspace_breadth_invalid`,
  `workspace_reserved`, `window_binding_invalid`. DTOs add `RunPayload.workspace_id`/`attribution`,
  `LoopRequestPayload.workspace_id`/`profile_id`, loop catalog `workspace_id` + `source.layer`, session
  facets `by_profile`, `SettingsShellResponse.warnings`/`legacy_scope`. Bell `workspace_label`
  `"Global"` → `"User"` (display string, changed without window). CLI `--all-workspaces` (exclusive
  with `--workspace`) on loop runs/requests/list, task list, automation jobs/triggers/runs/suggestions,
  worktree list, terminal list, agent list, with a `PROJECT` column.
- **Workspace data isolation and user state:** aggregates keep the profile lens and listener tiers;
  the needs-you bell stays operator-wide. Cursors embed breadth, filter, and profile. Migrations:
  `00144` (`idx_tasks_profile`), `00146` (loop run/request indexes), `00148` +
  `00149_automation_run_attribution.sql` (hand-written backfill from surviving definitions only;
  unknown stays `NULL`). Command-time window binding validation in `global`; `ValidateSnapshot` stays
  registry-free. Session deletion and workspace unregistration reconcile every partition of every
  profile, including navigation, closed entries, and undo/redo. Client store
  `compozy:active-workspace:v4` v1→v2 is owned by USW.
- **Official skill (`skills/compozy/`):** `native-tools.md` (All-Projects Aggregates),
  `runtime-operations.md`, `configuration.md` (`group_by`, `scope` deprecation),
  `window-management.md` (Reserved Partitions).
- **Web/Docs:** All projects mode, Group by, Project filter, composer pickers, project badges,
  open-in-place (AW1–AW4). Site: `all-projects/` (overview, Web quickstart, CLI/HTTP scripts),
  `config-toml` `[shell.sessions]`, generated CLI pages; glossary entries All projects and topbar;
  release note `.release-notes/all-projects-*.md`; migration guide section.

## GitHub Copilot CLI first-class provider — 2026-11-03

Owner: branch `copilot-acp-provider` (#1168). Additive across every public surface (SD-013); no delete
targets and no migration. Config: new provider key `session_mcp_transport` (`stdio` default, `http`),
accepted by `compozy config set`; the `copilot` built-in gains `auth_login_command = "copilot login"`,
`auth_acp_method = "copilot-login"` (enables the promptless remote probe; login keeps the native
command), `models.reasoning.apply = "acp_option"`, and `session_mcp_transport = "http"`; operator
overrides still win. `permissions.provider_full_access` maps Copilot to the `allow_all = on` ACP option.
Copilot's Autopilot mode and `allow_all = on` now count as unrestricted, so they require approve-all at
start, prompt runtime, and Loop roles. Runtime: a session/new auth-required refusal is a provider-auth
failure with `provider_not_authenticated` login guidance for every ACP provider (previously a protocol
failure); prompt and start errors now carry that diagnostic (CLI exit code follows the diagnostic severity); session/load is unchanged. Model catalog:
`provider_live:copilot` uses ACP discovery. Native tools / HTTP / UDS / DTOs / hooks / extension SDKs:
unchanged; hosted MCP reaches Copilot through the per-session loopback bridge (`internal/mcpbridge`),
bearer token never logged, progress relayed over SSE responses, torn down with the agent process
(late bridges after an agent exit are closed instead of registered). Workspace isolation unchanged: one bridge
per agent process, bound to that session's hosted launch. Web/UI: `@compozy/ui` gains `CopilotLogo`
in the provider registry; the site landing uses it. Official skill (`references/runtime-operations.md`,
`references/agent-definitions.md`) and site docs (`agents/providers.mdx`, `configuration/config-toml.mdx`,
`sessions/permissions.mdx`) updated. QA scenario `RT-copilot-acp-provider` added; report
`docs/qa/reports/2026-11-03-copilot-acp-provider.md`.

## Session monitor kind — 2026-11-02

Owner: branch `feat/session-monitor-kind`. Additive across every public surface (SD-013); no delete
targets. Native tools: `compozy__monitor_create` gains `kind="session"`, `target_session_ids`, `states`,
and `until` values `any` and `all`; monitor results gain optional `target_session_ids`, `states`, and
`targets`. HTTP/UDS `SessionMonitorPayload` gains the same optional fields (OpenAPI, TS and Go SDKs
regenerated). Persisted state: migration `00174` rebuilds `session_monitors` to widen the `kind` check and
add three JSON columns; every existing row is preserved. Extensibility: hooks, extension SDKs, and config
keys are unchanged. Workspace isolation: every target must share the caller's workspace and profile,
checked at creation, because monitor reads report target names and states. Official skill (`references/native-tools.md`) and site docs
(`sessions/monitors.mdx`) updated. Web labels the kind in the composer popover and shows "Sessions settled"
on the wake divider. QA scenario `RT-session-monitor-wake` gains step 13.

## Session monitor visibility — 2026-10-21

Owner: branch `feat/session-monitor-visibility`. Additive across every public surface (SD-013); no
delete targets. HTTP/UDS gain `listSessionMonitors` and `cancelSessionMonitor` under
`/api/workspaces/{workspace_id}/sessions/{session_id}/monitors`, and `SessionPayload` gains the
optional `monitor_summary` (OpenAPI, TS and Go SDKs regenerated). Every monitor start, cancel, or
settled delivery publishes a session catalog `upserted` event. Native monitor tools, hooks, extension
SDKs, config keys, and persisted user state are unchanged; monitors stay daemon-memory only.
Operator reads use the existing workspace-scoped session route guard, so workspace isolation is
unchanged. `@compozy/ui` `StateGlyph` gains the amber `monitoring` state; Web shows it on session rows
and adds the composer monitor popover. Site docs (`sessions/monitors.mdx`), the official skill
(`references/native-tools.md`), and QA scenario `RT-session-monitor-wake` step 8 are updated.


## Terminal journal storage under the daemon home — 2026-10-21

Owner: `internal/store/workspacedb/` and `internal/daemon/terminal_boot.go`.
The terminal database now uses `<COMPOZY_HOME>/workspaces/<registered-workspace-id>/compozy.db`,
matching the existing terminal artifact and recording directory. The daemon injects its resolved
home; storage never derives it from the project working directory or an ambient environment lookup.
Workspace removal uses the same path after restart, including when the project root is missing.

- Native `compozy__terminal_*`, CLI/HTTP/UDS, Web journal queries, hooks, extension SDKs and config
  keys keep their existing shapes. No SQLite schema or generated contract changes.
- Workspace registration IDs partition files; the existing durable identity check and profile-owned
  rows remain. A different daemon home has independent storage for the same workspace.
- Site journal documentation and `ET-terminal-journal-recording` step 6 describe the new location.
  The official `skills/compozy/references/terminal.md` still describes the same journal and profile
  operations and does not promise a project-local storage path, so it needs no change.
- Canonical verification: `workspacedb.TestOpen` owns storage, reopen, isolation and removal;
  terminal journal suites cover persistence consumers; existing HTTP/UDS terminal integration
  journeys exercise real processes. Test fixture constructors now pass an explicit isolated home.

### ADR: accepted storage hard cut

Decision: retire project-local database reads and writes without automatic import or fallback.
The user explicitly approved a hard cut on 2026-10-21 ("pode fazer hardcut mesmo"). This is a
specific exception to SD-013 regime 1's automatic upgrade rule, not a general policy change.
The conventional alternative is a lossless migration; the accepted tradeoff is that old command
history and its recording/artifact index are absent from the new journal. Existing project-local
SQLite files and retained artifact bytes are left intact. No files from a running older daemon
are deleted. The release note includes migration notes; internal constructors change together.

## Console lifecycle failures — issue #873

Owner: `fix/issue-873-console-lifecycle`. Web session detail polling and presence acquisition stop
after a scoped 404/410; profile boundaries remain enforced and the existing foreign-owner lookup
remains authoritative. Worktree catalog subscriptions use a canonical workspace set so list reorder
does not reconnect the socket. Transcript terminal previews attach only to a catalog-confirmed
running PTY. Pipe terminals retain recorded output and their terminal-window action. Attach-ticket
admission returns the existing `terminal_not_interactive` refusal for pipes before issuing a useless
ticket; the Web client treats that refusal as terminal rather than retrying.

Native tool IDs, CLI/UDS DTOs, hooks, extension contracts, config keys, persisted state and workspace
isolation are unchanged. HTTP retains the existing terminal error shape; no generator or migration
is needed. Session Markdown displays image references as text instead of interpreting host paths
as app-origin URLs. Validated attachment tiles retain their existing byte routes. `StreamMarkdown`
exposes the component override contract of its underlying primitive. Official `skills/compozy/`
operations are unchanged: pipe output remains available through read/wait. QA owners are
`ET-terminal-session-block-handoff`, `RT-session-done-presence`,
`ET-web-session-deep-link-isolation`, and `RT-worktree-web-missing-resolution`.
Historical HTTP 500s remain under investigation; these changes do not suppress them.


## Remove discovered worktrees without adoption — 2026-10-20

Owner: `internal/worktree/remove_discovered.go` (`Service.RemoveDiscovered`). A Git-listed linked
worktree with no registry row is removed by its listed path: stale entries only lose Git metadata;
live checkouts reuse adoption identity checks and the dirty/unpushed refusals with a non-persisting
status read, and branches are never touched. Registered paths refuse with the new
`worktree_registered` code. Correction riding along: detached-HEAD removal risk compared
`HEAD --not --all`, which includes every linked worktree's HEAD and hid unique commits (this also
affected adopted detached worktrees); it now compares against branches, tags and remotes.

- **Native tools:** `compozy__worktree_remove` gains optional `path` (replaces `ref`; rejects
  `delete_branch`); `ref` is no longer schema-required but stays required in code unless `path`
  is set. Catalog golden regenerated.
- **CLI/HTTP/UDS:** `compozy worktree remove --path <path>`; `POST
  /api/workspaces/{workspace_id}/worktrees/discovered/remove` `{path, force?, expect_stale?}` → 204
  or the record removal 409 refusal payload; `expect_stale` refuses a checkout that reappeared with
  `worktree_discovered_changed` (Web sends it for stale targets). Removed/dismissed tombstones no
  longer claim their path in discovery or removal. OpenAPI and TS/Go clients regenerated.
- **Extensibility and hooks:** `worktree.pre_remove` payload gains additive `discovered: true` with
  an empty `worktree_id`/`origin`; stale entries skip the gate. No lifecycle event for discovered
  removals (no record ID). No config key.
- **Workspace data isolation:** the target must be listed by the workspace's own repository and
  must not belong to any registry row; no profile ownership exists to cross.
- **Official CompozyOS skill:** `references/worktrees.md` and `references/native-tools.md`.
- **Web/Docs:** discovered rows offer Delete worktree… / Remove stale entry… and join batch
  selection; single delete opens the batch dialog. Palette offers Remove for discovered rows. Site
  `worktrees/removal-and-recovery.mdx` and `agent-surface.mdx`; generated CLI page.
- **Compatibility:** additive public surface (SD-013); no shim, migration, or delete targets.
  QA owners: `RT-worktree-cli-lifecycle`, `RT-worktree-api-surface-parity`,
  `RT-worktree-web-removal-two-step`.
## Intel macOS release recovery — 2026-10-20

Owner: `.github/workflows/release.yml`, release run `39431274097`. The production
Intel runner uses TCP for Apple ticket delivery until actions/runner-images#14924
is resolved. Manual releases may reuse completed desktop artifacts from a prior
release run for the exact same source commit, then execute the existing smoke,
inventory, signing, and publication checks. The optional dispatch input is
additive. Native tools, CLI/HTTP/UDS, hooks, extension SDKs, config keys, workspace
isolation, persisted user data, Web, site docs, and the official `skills/compozy/`
contract are unaffected. Runbook: `docs/runbooks/release-recovery.md`.

## Session deletion lifecycle deadlock — 2026-10-21

Owner: `fix/session-lifecycle-freeze`, `internal/session/manager_delete.go`.
Deletion settles active/recovered stops, descendant cancellation, and session-owned Goals
before acquiring the global lifecycle lock for reversible history staging and catalog removal.
The per-session conversation operation remains held throughout, preserving serialization with
resume, another deletion, and workspace removal. This prevents subagent snapshot callbacks
from reacquiring a lifecycle lock already held by deletion and blocking all new session starts.

HTTP/UDS session DELETE and CLI session removal retain their existing contracts. Native session
creation/resume/spawn tools benefit from the released lifecycle lock; no native tool IDs, payloads,
hooks, extension contracts, config keys, persisted shapes, or workspace/profile boundaries change.
No migration, code generation, compatibility shim, Web implementation change, site documentation,
or official `skills/compozy/` update is required. Web deletion uses the repaired daemon path.
QA owner: `RT-session-delete-owned-history`, live delegated-tree deletion slice. The existing
daemon hosted-MCP integration suite exercises HTTP deletion followed by UDS creation/deletion;
`TestManagerDelete` retains ownership of rollback, history preservation, and crash recovery.

## Preserve configured commands across pre-start hooks — 2026-10-19

Owner: `internal/session/manager_start_launch.go` review correction. Pre-start hook command
rewrites stay in launch options; the runtime agent and inherited routing snapshot retain the
configured command and its built-in origin, while rewritten launches remain non-builtin. Compatible
spawned children apply their own hook once instead of inheriting the parent's rewritten command. Accepted route
fingerprints remain configuration-derived. `TestAgentPreStartHookProviderRouting` owns the
parent-first-prompt and child-launch regression; `TestAgentPreStartHookOpenCodeLaunchOrigin` also
proves that a child without its parent's hook retains npm fallback when native OpenCode is absent.
QA owner: `RT-session-spawn-wake` routing slice.
Native tools (including `compozy__session_spawn`), CLI/HTTP/UDS contracts, hook payloads and ordering,
extensions, config keys, workspace/profile isolation, persisted shapes, Web, site docs and the
official `skills/compozy/` contract are unchanged. No migration or compatibility shim is needed.

## Per-window session sidebar state — 2026-10-19

Owner: issue #843, branch `fix/session-sidebar-per-window-state`. Web-only: the session-window
sessions sidebar (open/closed, folder collapse, child-thread collapse) moves from one global client
store to per-window entries keyed by window scope (`byScope[windowId]`, shell entry = last-used state
new windows inherit). User state upgrades losslessly: the persisted `compozy:session:sidebar:v1`
blob (schema 2) migrates into the shell scope as schema 3; closed windows are pruned only by
the window-manager snapshot (workspace + profile partition) that listed them, so switching
workspace or profile keeps the other partition's windows. ⌘B, palette `sidebar.toggle`, and session cycling act on the focused window.
Native tools, CLI, HTTP/UDS DTOs, hooks, extension SDKs, config keys, the official skill, and
workspace/profile isolation are unchanged. Site `docs/sessions/index.mdx` and QA scenario
`ET-web-session-sidebar-per-window` record the behavior; sort order, list scope, and the All
profiles lens stay global.

## Composer mentions — 2026-10-19

Owner: spec `.compozy/tasks/composer-mentions/` (ADR-001..004); integration branch
`feat/composer-mentions`. `@path`, `@"path with spaces"`, `@folder/`, and `@session:<id>` tokens in
prompt text are resolved by the daemon on every admission path (send, queue, steer, replace,
promote) for every caller, independent of command ingress, against the receiving session's working
directory and workspace/profile. Files and folders reach the agent as literal text plus one ACP
`resource_link` each (no contents); sessions as a `<compozy_session_references>` block in reference,
inline (tools disabled + human ingress only), or unavailable form. Caps: 200 candidates, 50
files/folders, 16 sessions. Additive across every public surface (SD-013); no delete targets.

Native tools: no new IDs and no schema change — `compozy__session_prompt` accepts the tokens in its
`message` text; `compozy__session_history` is the tool the reference form points to;
`compozy__session_inputs_list` entries gain optional `mentions`. Extensibility/hooks/config:
`input.pre_submit` payload gains read-only `mentions` (`hooks.InputMentionMetadata`: `kind`, `token`,
`target`, `label`, `start`, `end`); a rewrite keeps only tokens still present and cannot add one;
extension SDK named types regenerate; `prompt.*` payloads unchanged; no `config.toml` keys (limits
fixed). Public wire: new `searchSessionFiles` route
(`GET /api/workspaces/{workspace_id}/sessions/{session_id}/files`, HTTP and UDS; 400
`invalid_request`, 404 `session_not_found`, 409 `session_directory_unavailable`), optional `mentions`
on `SessionInputPayload` and on transcript user-message metadata; CLI verbs, flags, and prompt DTOs
unchanged; OpenAPI and the generated Web client co-ship. User state: one additive Goose migration —
`mentions_json TEXT NOT NULL DEFAULT '[]'` on `session_prompt_admissions` and `session_input_queue`;
old event payloads simply lack `mentions`; the admission fingerprint version is unchanged. Workspace
data isolation: path mentions must stay inside the receiving session's working directory (real path,
at admission and again at dispatch); session mentions resolve only within the receiving session's
workspace and profile, never itself, through the same scoped lookup as `compozy__session_history`;
agent-origin prompts never receive inline history; persisted events, projections, hook payloads, and
API responses carry relative paths only. Official skill: `references/runtime-operations.md`
(session prompting: token syntax, resolution, delivery order, references forms, inspection).
Web/Docs: `_uiux.md` S1–S4 against `docs/design/opendesign/composer-mentions/` (VC-01..VC-22) — `@`
picker beside `/`, mention chip, placeholder, transcript chips; no new `@compozy/ui` primitive. Site:
new tutorial `sessions/mentions` ("Mention files, folders, and sessions"), the sessions index route
row, and the `input.pre_submit` note in `hooks/event-catalog`; regenerated API reference. Glossary
**Mention**; `COPY.md` §6 "Composer Mention Terms". QA: new `ET-session-mention-file`,
`ET-session-mention-folder-quoted`, `ET-session-mention-session`, `ET-session-mention-session-inline`,
`ET-session-mention-containment`, `ET-session-mention-typed-token`, `ET-session-mention-queued-input`,
`ET-session-mention-hook-rewrite`, `ET-session-mention-history-chips` (untested until the QA tail).
Data boundaries (`eng-data-boundaries` audit): `searchSessionFiles` scopes the session through
`requireSessionInWorkspace` and the profile read scope (foreign workspace or profile → 404 before the
working directory is resolved), HTTP and UDS share one handler with parity covering 404/409, and the
picker's session catalog query is scoped by workspace and profile on the server.

## Daemon idle-cost and renderer batching — 2026-10-18

Branch `perf/daemon-load-mitigations`. Hosted MCP projection streams wait on a `ProjectionEpoch`
change channel (3s fallback) instead of a 100ms poll, cache shared immutable snapshots, and Goal tool
availability uses a cheap per-session check invalidated on Goal/Loop transitions; the hosted MCP wire
(SSE names, digests) is unchanged. Model-catalog refresh reads owner IDs with `SELECT DISTINCT`, checks
TTL before ownership, honours TTL for providerless sources, skips row rewrites for unchanged content,
backs off failed probes, and bounds sweep parallelism; no schema change. Goal outbox and Loop effect
relays drain on post-commit store nudges; public config `goals.outbox_poll_interval` keeps its key but
now means the fallback sweep and its default moves 100ms → 2s (explicit values keep their cadence;
site config reference and official skill updated). Web live tail applies queued frames in one batch per
animation frame; smooth reveal pauses while hidden; desktop windows set `backgroundThrottling: true`.
Native tool IDs, hooks, extension SDKs, persisted state, and workspace/profile isolation are unchanged.

## Transcript survives a tool call crossing a Goal turn — 2026-10-18

Owner: issues #800, #801, #802. The transcript projector routes an identity-less `tool_call`
update (no tool name, title or input) to the entry that owns its tool lifecycle, the way results
already route. `dynamic-tool` parts always carry a `toolName`. The web client normalizes
`dynamic-tool` parts like `tool-*` parts, and it drops a part that still fails AI SDK validation
instead of failing the whole transcript. The live tail's transcript repair and query recovery back
off 5s → 60s. The Goal session outbox relay acknowledges a projection whose session was removed.
`ProjectionVersion` is unchanged: existing projections stay as stored, and the client salvages
their invalid parts.

Native tools, CLI/HTTP/UDS routes and DTOs, hooks, extension SDKs, config keys, workspace/profile
isolation and the persisted schema are unchanged. No migration is needed. The official skill and site
docs are unaffected. Web impact: a conversation that showed "Couldn't load this conversation" now
renders. QA owner: `ET-web-session-transcript-calm-grammar`.

## Role fallback after a provider refuses a title turn — 2026-10-18

Owner: PR #662. Automatic title generation runs each prompt inside its role-owned fallback
attempt. Typed authentication or rate-limit refusals before any output advance to the next route
only after the refused child stops. A turn that produced output remains accepted; failed child
cleanup retains ownership and ends the chain. Route account commands, ChainOwnerCaller, typed
start acceptance, cancellation deadlines and role.fallback.used events retain their current owners.
The retired checkpoint-summary and memory subsystems stay deleted. Existing auto-title and
role-fallback suites own the rejection, partial-output and cleanup boundaries.

Native tools, CLI/HTTP/UDS contracts, hooks, extension SDKs, config keys, workspace/profile data
isolation and persisted state are unchanged. No migration or compatibility shim is needed. The site
configuration reference describes the title-specific refusal boundary. Official skill commands and
Web behavior are unchanged; title generation uses the existing title QA journey.

## Release integration repairs — 2026-10-18

Pending-steer completion retains its provider outcome and retries persistence with bounded backoff
while preserving the dispatch lease. Logging happens outside the session lock, keeping status and
Stop responsive during a storage failure. Accepted steer events append by deterministic identity;
retries retain their complete event timestamp and correlation, and only newly inserted rows publish
post-record callbacks. The internal append result reports insertion without changing a wire shape.
`TestManagerAgentQueueDelivery` owns the regression and
`RT-session-message-origin` records the recovery walk. Native tool IDs, wire shapes, hooks,
configuration, official skill instructions, Web/Docs APIs, and workspace/profile isolation remain
unchanged; no schema migration is needed. Batch tool projection failures retain the existing safe failure-kind
logging once per batch. Event readers require metadata projection at compile time; the retired, unused
compaction-boundary test hook is removed in favor of complete context snapshots. Session fixture and
transcript-test imports follow the existing Web alias contract. Existing daemon integration assertions now match the
approved operator-first queue and restored sender-hop contract, while retaining exact delivery counts
and the independent forwarding-limit suite. The shared Go E2E seed disables host-load admission
for protocol journeys unless a scenario opts in, matching the existing daemon test harness. The seed
helper persists the complete load policy through the real config loader; production defaults,
deadlines and admission-policy coverage stay unchanged.

The App SDK rejects prompt EOF without a terminal marker and resumes transcript feeds with the
latest cursor, epoch and generation. The Go client preserves custom JSON wire values, caller deadlines
and wildcard-to-loopback discovery. The existing log-tail payload moves to the shared contract so
OpenAPI and both SDKs expose its SSE transport. App tokens cannot read operator status diagnostics or
register workspaces; identity and registered-workspace reads stay available. No native tool ID, hook,
configuration key or additional persisted shape changes; SDK site docs and stream QA co-ship.
Missing-session HTTP/UDS errors add the stable session_not_found code while preserving status and
message. Node-owned close waits for its launched child to exit within the stop deadline, including
when the CLI acknowledges shutdown early; replacement PID protection remains intact. The existing
SDK runtime journey, Node lifecycle suite, site guide and QA scenarios cover those boundaries.
The Web shell loads the remembered creation profile before an aggregate cold entry can read work;
the existing route and browser profile suites cover cache reuse and the reloaded destination. The
session_create description clarifies the resolved operator profile as well as inherited agent identity;
the generated native catalog co-ships, with no native ID, hook, config or workspace-isolation change.
Endpoint proof validates its request context after response-body cleanup, preserving timeout
diagnostics when cancellation produces EOF instead of a read error. Verification policy, nonce and
size checks, configured budgets, native surfaces and persisted endpoint state remain unchanged;
TestEndpointProbeDiagnostics and the connectivity-route QA scenario own this boundary. The pinned
Hey API generator patch handles its abort-cleanup Promise in the SSE template; patches/README.md
records the external reproduction and removal condition, and generated SDKs co-ship normally.

## Agent CPU priority and load-aware admission — 2026-10-17

Branch `perf/daemon-load-mitigations`. Agent ACP process groups now start at a background CPU
niceness (`setpriority(PRIO_PGRP)` after launch; Windows no-op) so tools they spawn inherit it, and a
daemon load sampler (1-minute load average / logical CPUs, darwin `vm.loadavg`, linux `sysinfo`)
makes the admission gate hold new sessions and prompts carrying the background-work context marker
(scheduled/trigger/extension automation dispatch, Loop action/judge sessions and prompts, scheduler
wakes) until pressure clears or a bounded wait elapses. User prompts, user-created sessions, subagent
spawns, and manual automation runs are never delayed. Public surfaces, all additive (SD-013): config
keys `daemon.load.agent_niceness` (10), `daemon.load.admission_threshold` (1.5, `0` disables),
`daemon.load.admission_max_wait` (2m), restart-required and agent-mutable through the config tools;
doctor item `runtime.load` over HTTP/UDS/CLI. Settings DTOs, OpenAPI, Web, native tool IDs, hooks,
extension SDKs, persisted state, and workspace/profile isolation are unchanged; no migration. Site
`configuration/config-toml.mdx`, the generated lifecycle matrix, and official skill
`references/configuration.md` record the keys.

## Session folders and manual order — 2026-10-17

Issue #781 adds daemon-owned session folders and manual session order. Persisted state: global
SQLite tables `session_folders` and `session_placements` (append-only migration 00139, additive, no
backfill; existing users see no folders and their current sort). Public surfaces, all additive
(SD-013): HTTP/UDS `GET|POST /api/workspaces/{workspace_id}/session-folders`,
`PATCH|DELETE …/session-folders/{folder_id}`, `PUT …/session-order/{folders,sessions}`,
`POST …/sessions/{session_id}/move`; `folder_id` on catalog rows and on `createSession`; catalog
sort and `shell.sessions.sort` gain `manual`; the catalog stream adds kind `layout` (no session id)
to `session_catalog_changed`. CLI: `compozy session folder list|create|rename|delete|reorder`,
`compozy session move`, `compozy session reorder`, `session list --sort manual`. Native tools:
`compozy__session_folder_{list,create,rename,delete,reorder}`, `compozy__session_move`,
`compozy__session_reorder`, and `manual` in `compozy__session_list`. Workspace/profile isolation:
folders and placements are keyed by profile and workspace; composite foreign keys prevent a session
from joining another workspace's folder; foreign sessions read as not found; subagents follow their
parent. Deleting a folder cascades only placements; session delete cascades its placement. Hooks and
extension SDKs are unchanged. Official skill `references/runtime-operations.md`, site
`docs/sessions/index.mdx`, generated CLI docs, and QA scenario
`ET-web-session-folders-manual-order` record the contract.

## Google Antigravity ACP provider — 2026-10-18

Native CLI replacement (2026-11-16), owner: `agy-native-acp`, branch `feat/agy-native-acp`.
The single replacement audit and SD-013 delete inventory are
`.compozy/tasks/agy-native-acp/analysis/change-impact.md` in the workspace root.
It supersedes the standalone executable choice below, not the historical evidence or native-auth
contract. The built-in now uses `agy acp`, negotiates advertised modes instead of injecting `yolo`,
and preserves authored overrides. Route changes rebuild options only from genuine retained runtime
intent; unknown-provenance options stay verbatim and incompatible values require public reselection
guidance. Runtime-clear is not confirmation. The existing transcript replay avoids loading a foreign
native session ID; unverified AGY routes also replay safely. Live native default and plan both bypassed
host write approval, so advertised mode names cannot establish constrained-policy safety; the native
execution boundary must refuse policies it cannot enforce, without silently granting approve-all.
Replay markers distinguish an absent verifiable binding (`native_route_unverified`) from a removed
configured route (`accepted_route_missing`), without changing the event shape or historical rows.
Local review `9f12f850e` co-ships those distinct assertions and real daemon-boundary coverage for
resolved-command refusal and lossless legacy-resume refusal; no new runtime surface is introduced.
Authored standalone/custom routes and promptless inspection retain their separate behavior.
No user data, public keys, routes, DTOs, tool IDs, hooks,
extension contracts, or schema change. Command/home-scoped discovery, readiness, host authority,
and default MCP transport remain unchanged; inventory recognizes `agy`. Existing Web fixtures,
site documentation, official skill references, QA scenarios, and
`.release-notes/agy-native-acp.md` co-ship the native CLI and upgrade guidance. Verification and
external acceptance limits for the lost 2026-11-16 lab are recorded in
`docs/qa/reports/2026-11-16-agy-native-acp.md`; those receipts are permanently missing and are
never inferred as PASS. The separately authorized 2026-11-17 consented re-walk closed that
acceptance gap for the executable scope with strict audit and `clean: true` teardown; its record
is `docs/qa/reports/2026-11-17-agy-native-acp-consented.md` with persistent evidence under
`.compozy/tasks/agy-native-acp/evidence/qa-20261117-consented/`, subject to the operator
exclusions recorded there (provisioning a new Google account, native execution outside Linux);
`RT-agy-acp-provider` stays `untested` until its remaining `missing_cli`/no-fallback and
hosted-MCP switch legs are walked.
PR #1913 review remediation (2026-11-21): the native boundary also refuses `deny` permission rules
under approve-all and recognizes the `antigravity` executable name; `interaction_*` permission
requests are Antigravity questions routed to the operator through the existing clarify broker, never
auto-answered; every AGY session sends `_meta.antigravity.disabledTools = ["run_workflow"]`; explicit
provider config refusals classify as `session_config_option_rejected`, and a refusal caused only by
agent-definition options gets agent-definition guidance under the same public code. No new route,
DTO, key, tool ID, or schema.

Owner: PR #773. The additive `agy` built-in launches the supplied `agy_acp_server`, uses
protocol-owned native login, and discovers exact model/configuration options through ACP. Provider
configuration and Settings gain the optional `auth_acp_method` field; source DTOs and generated
OpenAPI/client artifacts co-ship. Native tool IDs, existing CLI verbs, extension SDKs, hooks,
workspace/profile isolation and persisted database shapes are unchanged; no migration is needed.
Operator-owned login state follows the existing provider-home policy. Shared provider logos,
Settings fixtures, official skill provider/auth guidance and site provider/model-catalog docs are
updated. The long-tail provider removals and their compatibility window remain in effect.
Existing provider/auth, model-catalog, settings and KindIcon suites own the observable behavior;
the added provider QA scenarios retain their original journey steps. Authentication probes also verify
that the launch directory still exists before using it, falling back to the temporary directory
when the OS returns a stale working-directory path. The existing provider-handler subprocess
suite owns this regression.

## Long-tail built-in provider removal — 2026-10-17

Owner: branch `fix/issue-761-remove-longtail-providers`; issue #761.

The built-in registry drops `hermes`, `openclaw`, `blackbox`, `cline`, `goose`, `junie`, `kiro`,
`openhands`, `qoder`, `mistral`, `groq`, and `minimax` plus their 14 aliases. Kept: `claude`,
`codex`, `gemini`, `opencode`, `kimi-cli`, `qwen-code`, `copilot`, `cursor`, and the `pi_acp`
harness with `pi`, `openrouter`, `zai`, `moonshot`, `vercel-ai-gateway`, `xai`.

- **Native tools:** provider, model-catalog, and session tools lose the removed IDs from their
  projections; no tool ID, input, or output shape changes.
- **Extensibility/hooks/config:** provider IDs in `config.toml` (`defaults.provider`,
  `[providers.<id>]`), agent `provider:`, and Loop/automation runtime defaults are public surface.
  SD-013 deprecation window: a boundary shim in `internal/config/provider_retired.go` keeps
  removed IDs and aliases resolving with their former definition and logs one
  `provider.retired_builtin` warning per ID (`removed_in=v0.5.0`, `replacement` = exact
  `[providers.<id>]` TOML). Delete target in v0.5.0: the shim (public-surface regime); afterwards
  an undeclared reference fails as provider unavailable. A declared `[providers.<id>]` with its own
  `command` (and `harness = "pi_acp"` for pi IDs) is a plain custom provider. Hermes/OpenClaw
  special-casing (native `.agents/skills` readers, `HERMES_HOME`/`OPENCLAW_STATE_DIR` homes, Hermes
  live discovery, OpenClaw provider-managed strategy, auth-probe needle) is deleted (internal
  regime). Hooks and extension SDKs are unchanged.
- **Workspace data isolation:** no schema change or migration; persisted sessions and transcripts
  that name a removed provider stay readable. The Agents skill source now has no native readers,
  so `.agents/skills` is injected for every provider within the same workspace/profile scope.
- **Official skill:** `skills/compozy/references/{agent-definitions,extensions,native-tools,
  runtime-operations,tools-and-skills}.md` describe only kept built-ins, the custom-provider path,
  and the deprecation window.
- **Web/Docs:** Settings and pickers drop the removed providers and their logos; site docs
  (`agents/providers.mdx` gains "Run another ACP CLI" and "Retired built-in providers"), the bug
  template, `MIGRATION_GUIDE.md` (`kiro` → `unsupported_destination_value`), and the canonical copy
  trio (now Claude Code, Codex, and Cursor) are updated. QA: `RT-retired-builtin-provider-shim`
  added; `RT-hermes-live-model-readiness` and `RT-openclaw-provider-managed-runtime` retired.
  Release note: `.release-notes/twelve-long-tail-providers-leave-the-built-in-registry-1792269885.md`.

## Issue 764 — Idle UI polling and attention cost — 2026-10-17

`GET /api/notifications/attention` reads task attention once for every registered population
(`CatalogScopeAll`) instead of a global read plus one read per workspace; each inbox read
re-prepared the catalog CTE, so the cost grew with the workspace count. Notification identity
(`attention.Identity` over the task row), per-row workspace binding, `AllProfiles` read scope,
actor authorization, and the registered-workspace filter are unchanged; the needs-input escalation
read now maps the all population onto stored task scopes. In the web client, a session's
stream-backed reads (detail, by-id, usage, usage turns, prompt queue) drop to a 30 s safety read
while its transcript stream is live, background session windows stop polling their queue, and the
bell polls every 30 s while the document is hidden. Internal regime only: HTTP/UDS DTOs, CLI,
native tools, hooks, extensibility, config keys, persisted state, and official `skills/compozy/`
are unchanged; no migration or compatibility adapter is needed. Workspace/profile isolation is
unaffected. QA scenarios `RT-web-attention-title-count` and `RT-visible-session-streaming` record
the change. No site documentation changes are needed.

## Concurrent-session responsiveness — 2026-10-17

Owner: branch `perf/responsiveness-audit`; measured evidence, attempted experiments
and verification limits live in
`docs/qa/reports/2026-10-17-responsiveness.md`.

Database reads retain task activity/facets, pending terminal approval scope and
pagination. Workspace detail selects catalog IDs before hydrating their existing
metadata. Missing-origin Goal outbox rows remain durable and undelivered; they are
excluded before the delivery batch limit and become eligible if the origin is
restored. No schema or persisted-state shape changes are involved. Context reads consume
one ordered union of the five relevant ledger event types; usage notifications
read event metadata while retaining all-event cursor progression, snapshot
fences, cancellation and the existing store-owner retry behavior.

Web retains the same server-state keys, envelopes, workspace/profile partitions,
stream fences and visible-window ownership. Live catalog wakes coalesce canonical
detail rereads without canceling in-flight work or dropping the final wake. Weak
transcript-result retention releases obsolete arrays while held consumer views
remain valid. Exact query lookups preserve custom hashes and all by-ID profile
lenses when stream fallback timers are re-armed. Direct and permalink routes
start the canonical transcript prefetch after identity/scope validation without
blocking route entry on that optional data request.

MCP projection changes are internal: policy-invisible tools avoid backend probes,
unchanged stream projections avoid schema cloning, and extension availability is
batched within one projection. Calls retain their policy and backend revalidation;
no persistent availability cache or longer authorization staleness is introduced.
Native tool IDs, HTTP/UDS/CLI wire contracts, extension RPC contracts, hooks,
configuration and official skill behavior remain unchanged. Two paragraphs in
`skills/compozy/references/native-tools.md` are shortened without removing their
contracts so the startup manual fits its existing byte budget. No site guide,
compatibility adapter or migration is required. Generated SQL query code follows
the existing generator.

Affected QA legs are tracked in the owning workspace, live-session,
hidden-window, task catalog, attention catalog, usage/context, deep-link, Goal
lineage and tool-projection scenarios. Historical passes do
not prove this revision; the report records current checks and outstanding walks.

## Web runtime performance — 2026-10-17

Owner: branch `perf/web-performance`. Evidence and limits:
`docs/qa/reports/2026-10-17-web-performance.md`.

Web-only internal changes defer the empty-desktop composer and worktree dialog
modules, remove unconsumed attention queries, pause closed workspace-setup reads,
filter subagent cache subscriptions by their existing workspace/session key, and
reuse sparse facts from immutable transcript content. Message ordering, permission
and failure precedence, bounded paging, stream fences, stale handling, aggregate
counts, and existing Query keys remain authoritative. WeakMap entries follow the
lifetime of their source arrays; replacement/removal and workspace isolation stay
with the existing query/runtime owners.

Native tools and `compozy__*` IDs, CLI, HTTP/UDS DTOs and routes, hooks, extension
SDKs, configuration, user state, schemas, and official `skills/compozy/` are
unchanged. No compatibility adapter, migration, code generation, or site docs
change is needed. QA impact is flagged in `RT-047`,
`RT-visible-session-streaming`, `ET-hidden-window-live-resources`,
`RT-web-attention-title-count`, `LP-web-bell-loop-requests`,
`MS-web-workspace-add-directory-browser`, and `ET-web-catalog-navigation`.
Focused canonical suites and differential probes provide local slice evidence;
heavy final validation is CI-owned by explicit user instruction. Deferred-feature download failures are isolated by the existing window error boundary with local recovery surfaces; the worktree dialog remains dismissible and an explicit Reload retries module loading.

## Profile inheritance and global profile selection — 2026-10-18

Issue #792. `compozy__session_create` now binds the calling session's profile instead of falling
back to `default` (spawn, delegate and the in-session CLI already inherited it); no profile input was
added, so agent-native calls keep deriving their immutable session profile. Profile selection is one
global choice. User state (SD-013 regime 1): append-only migration 00140 seeds an empty Global slot
from the most recently remembered workspace slot and keeps every workspace row. Public surfaces
(regime 2, removal in v0.5.0): the CLI still resolves a workspace's legacy slot inside that workspace
with a stderr deprecation warning, and `PUT /api/profiles/selection` with `scope: "workspace"` returns
a `Warning` header; route and DTO shapes are unchanged. Writing the Global choice (`profile use`,
`profile create`, the Web switcher) clears the legacy slots, so an explicit new choice converges every
surface. Web (regime 3) drops the per-workspace lens: the switcher keeps its selection across
workspace and breadth changes, All profiles is kept by the browser across reloads, and creation under
All profiles lands in the remembered profile. Settings' "Where each profile is active" map is removed;
it only rendered `GET /api/profiles/selection`, which is unchanged. Hooks, extension SDKs and config
keys are unchanged. Scoped reads still return not found across profiles. Official skill
(`profiles.md`, `configuration.md`; `native-tools.md` is untouched to stay inside the startup budget), site profile pages, the release note, QA
scenarios `ET-profile-switcher-restore` and `ET-profile-selection-precedence`, and E2E-013 record the
contract. The skills-disabled startup-manual budget overflow is fixed by #793, which this PR depends
on.

## Profile-bound session actions — 2026-10-17

Owner: issue #783, branch `fix/issue-783-profile-session-404`.
Evidence and route-by-route audit: `docs/qa/reports/2026-10-17-issue-783-profile-sessions.md`.
Web lifecycle mutations carry the selected row's profile and workspace; rewind
and subagent cancellation refresh the current owner name through the canonical session detail query. Roster reads use the
existing authorized aggregate read scope, and terminal 404/410 control polls stop. Failed
cold-page walks require explicit retry. Existing workspace and profile authorization remains
unchanged. OpenAPI additively documents already-supported profile selectors for archive,
unarchive, rename, rewind, and subagent cancel; generated clients co-ship. HTTP/UDS paths and DTOs,
CLI verbs, native `compozy__session_*`/subagent tool IDs, extensions, hooks, configuration,
SQLite state, and workspace files retain their contracts; no migration or shim is needed.
Official `skills/compozy/` already describes explicit owner selection and needs no change. Site guides need no
behavioral rewrite. The session row, archive, profile-owner, and subagent QA scenarios cover
the affected interactions; other profile surfaces are outside this focused change.

## One-click product update — 2026-10-12

The menubar update indicator becomes an "Update" pill that applies every eligible
target through the existing `POST /api/settings/update/apply` in one click, holds a
spinner while the operation runs, and opens Settings only for a failed update or a
package-manager install. Settings → General → Updates folds the runtime and app
tracks into one "CompozyOS" row with one version and one Update action; the
runtime/app split no longer reaches the UI. A browser tab reloads itself once the
daemon settles on a new version; the desktop app keeps relaunching through the
existing installer handoff. Web-only (internal regime): HTTP/UDS DTOs, CLI
`compozy update`, native tools, hooks, extensibility, configuration keys, persisted
state, and official `skills/compozy/` are unchanged; no migration or compatibility
adapter is needed. Workspace/profile isolation is unaffected (host-global update
read). QA scenarios `APP-web-update-indicator` and `APP-web-update-two-track` record
the new contract. No site documentation changes are needed.

## Scheduled claim contention budget — 2026-10-11

Scheduled claims use a one-second default attempt budget, configurable through the
internal `WithSchedulerClaimTimeout` option, and observe scheduler cancellation.
Failed claims return control to the existing exponential backoff without advancing
the durable cursor. Durable finalization retains its cancellation-independent budget.
The existing real-SQLite `TestSchedulerIntegrationSQLiteContention` owns recovery
and exactly-once fire identity; QA scenario `TA-automation-crud-loop-target` records
the reproduction and verification. Native tools, HTTP/UDS/CLI, Web, extensibility,
hooks, configuration keys, and official `skills/compozy/` contracts are unchanged.
Workspace/profile isolation and persisted schemas are unchanged; no migration or
public compatibility adapter is needed. No site documentation changes are needed.

## Session startup, Windows caching, and attention polling — 2026-10-11

Owner: branch `fix/startup-cache-notifications`; issues #726–#730.
Evidence: `docs/qa/reports/2026-10-11-startup-cache-notifications.md`.

- ACP session creation uses a bounded 90-second default; other controls retain 30 seconds.
  Explicit `WithControlTimeout` overrides, caller cancellation, retry classification, and
  process cleanup remain authoritative. No new public configuration key is required.
- Session model binding reuses a provider-live row only within a separate ten-minute
  session binding window and the resolved provider/profile/workspace execution context.
  The global five-minute discovery interval is unchanged. This internal reuse policy
  adds no public configuration key.
  Missing, expired, stale, future-dated, or unusable bindings still force discovery.
  Claude and Cursor use their existing transport selection and validation rules.
- Detached raw stdout/stderr moves to `logs/daemon-stdio.log`; structured logs stay at
  `logs/compozy.log`, preserving rotation and all existing history. Raw startup failures
  still appear in process errors. No persisted state migration or relocation is needed.
- Skill discovery captures live filesystem metadata and ignores unstable NTFS directory
  allocation sizes. Content, membership, link containment, and invalidation checks remain.
- Attention reads omit unused inbox metadata through an internal query option. Public
  inbox totals/facets, actor scope, filters, ordering, cursors, and notification IDs remain
  unchanged. SQLite evaluates the shared facet population once through a materialized CTE.

Native tools, HTTP/UDS, CLI, Web, extensions, hooks, SDKs, and official `skills/compozy/`
retain their contracts. Web benefits from cheaper polling and startup; no UI change is
needed. No schema or generated contract changes. The affected QA scenarios link the
report. Heavy local gates are explicitly deferred to CI by the user; CI also runs the
native Windows filesystem and detached rotation regressions.

## App SDK — 2026-10-12

Owner: `.compozy/tasks/app-sdk/_spec.md`; implementation recorded 2026-10-17. This is the canonical
cross-surface audit for the spec and its delivery PR.

- **Public clients and contracts:** additive `@compozy/client`, Node-only `@compozy/client/node`, and
  `sdk/go/client` clients; resource methods, named request/response types, prompt streaming, typed SSE,
  daemon discovery, and version diagnostics. `GET /api/openapi.json` serves the release contract with
  ETag/gzip over local HTTP and UDS. OpenAPI componentization preserves wire JSON; prompt metadata now
  describes the existing UI message stream. One codegen path owns the document, TS/Go clients, and
  `openapi/sdk-samples.json`. Raw WebSocket upgrade clients remain outside the SDK scope.
- **App authorization and data isolation:** additive global app-token state stores secret hashes,
  metadata, origin sets, and revocation/last-use timestamps separately from paired devices and
  profiles. The schema migration preserves existing state. The local listener requires matching
  origin-scoped bearer authentication only for foreign browser requests and an explicit operation
  allowlist; management and privileged routes remain denied. Preflight does not authenticate the
  actual call. Opaque `null` origins are denied. Gateway rejects app tokens without last-use mutation.
  Existing local tokenless callers and the same-origin Web app retain their access. A token does not
  expand a session's workspace or tool permissions. Revocation closes token streams; disconnecting a
  client alone does not cancel an admitted turn.
- **Native tools:** no new `compozy__*` IDs or catalog shapes. Agents manage app tokens through
  structured `compozy app-token create|list|update|revoke -o json` or local HTTP/UDS. Existing prompt
  cancellation tools remain the explicit runtime cancellation path.
- **Extensibility, hooks, and configuration:** extension SDK packages remain separate from external
  app clients and keep their existing API. No token mutation hook, config key, or settings editor is
  added. SDK connection options and `COMPOZY_URL`, `COMPOZY_APP_TOKEN`, `COMPOZY_HOME`, and
  `COMPOZY_BIN` govern app connection/lifecycle; private Node homes isolate spawned daemons.
- **Web and Docs:** the Web app consumes `paths` from `@compozy/client`; its duplicate generated type
  file is removed as an internal hard cut. API reference samples consume the generated manifest with
  no method-name inference; browser documentation renders allowed operations from `app_access`.
  `packages/site/content/docs/apps/` covers Node, chat proxy, browser, Go, and token management with
  observable outcomes. The official skill routes to `references/app-sdk.md`; the glossary defines
  App token. SDK READMEs and pkg.go.dev link to the same tutorials and generated reference.
- **Compatibility and release:** SDK facade/resource layout, Node subpath, Go client, app-token
  CLI/HTTP, and browser-access error codes are experimental for the shipping minor release per
  ADR-004; all affected docs/help carry the explicit label. Runtime OpenAPI and generated operation
  types retain route stability. No legacy public surface is removed or shimmed. Release publication
  co-ships the npm client with the daemon and existing SDK; notes live in
  `.release-notes/app-sdk-and-browser-tokens-1792286400.md`.
- **Verification ownership:** SDK tests own transport/discovery/stream contracts; contract/gateway
  suites own authorization; codegen check owns full operation/sample agreement. The existing site
  `docs-api-reference.test.ts` owns SDK sample projection and browser allowlist rendering. Living QA
  journeys `J-build-external-app` and `J-authorize-browser-app` cover the end-to-end app and operator
  flows. Scenario status remains `untested` until a recorded real walk; authored plans and focused
  tests are not runtime evidence. Heavy gates and broad runtime/browser suites run in CI for this
  delivery, as requested.


The pending app-token schema migration is generated as 00141 after the profile-selection seed
00140. The existing device-row preservation suite verifies the upgrade without changing historical SQL.

## SQLite performance and contention audit — 2026-10-09

Owner: branch `perf/sqlite-contention`; evidence and verification are recorded in
`docs/qa/reports/2026-10-09-sqlite-performance.md`. This work excludes the incremental
transcript fold/cache/redaction already implemented in PR #715. Shared cancellation-aware
write admission, transaction cleanup, bounded queries, no-op maintenance, connection reuse,
and additive indexes reduce contention while retaining the existing public contracts.
Database shutdown uses passive checkpoints so retained readers do not prevent close;
committed WAL state survives reopen and explicit truncation still reports contention.

Native tools and CLI/HTTP/UDS/Web session, subagent, task, Loop, automation, extension,
and observation consumers keep their IDs, DTOs, ordering, scope, and mutation semantics.
No extension SDK, hook payload, or configuration key changes. Session health transitions
still persist before publishing hooks. Workspace/profile filters and existing authorization
remain authoritative; no cross-workspace cache or storage relocation is introduced.
User SQLite state upgrades through appended generated index migrations with reopen/data
preservation coverage. Official `skills/compozy/` and site guidance need no contract rewrite.
The owning QA scenario notes link the report and distinguish backend integration evidence
from historical browser/provider verdicts. Remaining profile callback lock duration and
unbounded inventory costs are explicit audit limits, not claimed as solved.

## Agent collaboration — 2026-10-09

Owner: spec `.compozy/tasks/agent-collaboration/` (ADR-001..004, §Compozy Cross-Surface Impact
Audit); branch `agent-collaboration`, integrated from the parallel task branches. Additive across
public surfaces (SD-013) except one recorded exception: `compozy__session_prompt` now rejects the
calling session as its target (`invalid_request`, "session_prompt cannot target the calling
session."), shipped without the one-release window per Business Rule 18 / ADR-002, with replacement
guidance in the release note. No delete targets. Native tools: `compozy__subagent_delegate` and
`compozy__subagent_status` gain `isolation`, `base_ref`, and the `worktree` facts object;
`compozy__session_prompt` stamps the sender from scope (no input override), adds
`notify_on_complete` and the `reply_watch` result, the self-target rejection, `message_hop_limit`
(8 hops), and `input_agent_authored` for edit/promote of a queued session message;
`compozy__session_status` gains `reply_watches`; no new tool IDs. Extensibility/hooks/config:
`spawn.pre_create` gains read-only `subagent.isolation` and `subagent.worktree_id` (a rebind patch is
`capability_denied`); `subagent.settled` gains typed `isolation` and optional `worktree` facts through
its daemon bridge,
with independent async snapshot copies and regenerated Go/TypeScript SDKs; worktree lifecycle
hooks fire for isolated worktrees; no config keys (reuses `[worktrees] run_branch_namespace`,
`setup_command`, `copy_list`) and no extension RPC. Public wire: CLI `compozy session subagents show`
(Isolation/Worktree/Branch/Pull request/Observed lines), `compozy session status` ("Waiting for
replies"), `compozy session input list` (`FROM` column); HTTP/UDS DTOs add `isolation`/`worktree`,
`origin` on session-message events, inputs and queue entries, typed `metadata.synthetic` on
`session_reply` wakes, the `data-compozy-session-message` transcript part, and `reply_watches`;
OpenAPI and the generated Web client co-ship. User state: three additive Goose migrations — admission
and queue `origin_json` plus `session_prompt_reply_watches`, and the `session_subagents` isolation,
worktree, git, and PR columns; lossless, existing rows default to `isolation = 'shared'`. Workspace
data isolation: isolated worktrees belong to the delegating session's workspace and are removed only
through the existing worktree access rules and refusals; origin records the sender workspace;
`session_prompt` reach is unchanged (the cross-workspace question stays open); reply watches are read
only through the sender session's read access. Official skill: `SKILL.md` routing,
`references/native-tools.md`, `references/tasks-and-orchestration.md`, `references/worktrees.md`,
`references/runtime-operations.md`.
Web/Docs: `_uiux.md` S1–S5 against the `docs/design/opendesign/agent-collaboration/` boards
(VC-01..VC-07) — session message card, reply card, sent card, queue row, and isolated-subagent branch,
PR link, hover facts and roster line; no new `@compozy/ui` primitive. Site reference pages
`sessions/subagents.mdx` (isolation and worktree facts) and `sessions/orchestration.mdx` (session
messages and replies), the new tutorial `sessions/isolated-subagents` ("Split work into pull requests
with isolated subagents"), regenerated CLI and API references; glossary **Isolated Subagent**,
**Session Message**, **Reply Wake**; `COPY.md` §6 "Session Message Terms" plus the isolated-subagent
line in "Subagent Terms". QA: new `RT-session-message-origin`, `RT-session-message-reply`,
`RT-subagent-isolated-worktree`, `ET-web-session-message-card`; reset to untested
`RT-subagent-delegate`, `ET-web-subagent-card`, `RT-session-spawn-wake`,
`ET-web-session-transcript-calm-grammar`.

Isolation details (tasks 06–07): shared remains the default; settlement facts stay absent until
observed. Git reads use `worktree.Service`, and forge PR states normalize case and whitespace.
Recovery stops unadmitted children before safe cleanup, retries pending cleanup, and preserves
admitted, dirty or ahead worktrees. Failed setup is the exception: force-remove its checkout and
branch, including files written by setup, because the agent has not started. Bound stopped children
retain a removed catalog tombstone; unbound failed materializations are deleted. Managed delivery
holds settlement facts until its worktree fence releases. CLI show follows the approved compact
`Branch … ← base · N ahead · clean/N changed`, numbered PR and `Observed` layout; missing facts are
omitted. CLI input lists show `FROM you` or the sender title and session ID. Native schemas describe
isolation/base_ref and enumerate all six PR states. The controller owns the integrated scenario walk;
this packet validates scoped race suites and real isolated-subagent daemon integration, without QA labs.

Review remediation (2026-10-10): reply admission retries re-arm only `send_failed` reservations;
returned watch state reflects persisted state. Event lookup uses the admitted input ID and then its
consuming turn; boot recovery tolerates individual row failures and warns for armed watches older
than 24 hours. Target deletion/archive reconciles outstanding watches immediately. Sent transcript
parts add actual `delivery` (`none`, `direct`, `after_turn`, `interrupt_then_prompt`); UI synthetic
metadata contains only the agreed typed fields, with `summary` only for `session_reply`. No new
hook, configuration, native tool ID, schema shape, or workspace access policy. The official native
tool reference and orchestration site document operator notify refusal and retry behavior. QA
ownership remains the scenarios above, linked by `J-session-collaboration`; the Web sent card gates
its Steered/Interrupted chip on `delivery`.

Long-running orchestration (2026-10-10, Pedro's report of an orchestrator stopped after 40 quiet
minutes): an armed reply watch whose target is live, or a fired watch not yet delivered, is the new
`awaiting_reply` work signal, so inactivity supervision never stops a sender while its answer can
still arrive. A reply resumes a sender CompozyOS stopped (timeout/inactivity, shutdown, agent crash)
and delivers once; operator stops, archive and delete are respected. Public surface: one additive
value in the closed `WorkSignalKind` vocabulary (OpenAPI, Web client) on session status/describe;
no new tool, route, config key or migration (new indexed query only). Docs: sessions lifecycle and
orchestration, the isolated-subagents tutorial, skill runtime-operations and tasks-and-orchestration;
QA `RT-session-message-reply` step 11. The broader durable multi-session watch is the next spec
(`.compozy/tasks/session-orchestration-watch/_brief.md`).

## Explicit release asset verification — 2026-10-09

Owner: branch `fix/explicit-release-web-assets`. Manual release planning builds
the Web output before comparing it with the pinned asset module. Run
`37984738188` failed on a fresh checkout because `webAssetsCheck` requires
`web/dist/index.html`, which the workflow had never generated. The existing
WebBuild target owns generation; stale-pin and main-branch mutation guards remain.
Native tools, hooks/config, workspace isolation, persisted user data, public Web
behavior, and official `skills/compozy/` are unaffected. Validation uses the
existing release workflow contract suite and a real Web build/pin comparison.

## Release smoke teardown verdict — 2026-10-09

Owner: branch `fix/release-smoke-teardown`. The QA teardown helper classifies
processes from final liveness after signal escalation, preserving failure for
live survivors while clearing stale signal-denial classifications for exited PIDs.
Release run `37975462651`, macOS x64 smoke job `113982345844`, recorded PIDs 5097
and 5108 in both `killed` and `survivors`; application provisioning had passed.
The earlier PR failure was a separate DMG detach error during packaging.

Native tools, extensibility/hooks/config, persisted user data, Web, and the
official `skills/compozy/` surface are unaffected. Lab process isolation and
signal scope remain unchanged. The bootstrap contract documents the verdict.
Coverage belongs to the existing QA bootstrap helper smoke suite, including
real owned/outside processes and signal-denial races at the OS I/O boundary.
Packaged release smoke remains mandatory for publication.

## Subagents — 2026-10-08

Owner: spec `.compozy/tasks/subagents/` (ADR-001..005, §Compozy Cross-Surface Impact Audit); one PR
from branch `subagents`. Additive across every public surface (SD-013); no delete targets. Native
tools: four new IDs in the `sessions` toolset — `compozy__subagent_capabilities`,
`compozy__subagent_delegate`, `compozy__subagent_status` (idempotent, not read-only: reading a terminal
result acknowledges delivery), `compozy__subagent_cancel`; all require an active caller turn
(`parent_not_active`). `compozy__session_spawn` and the creator wake keep their contracts; delegated
children set `notify_creator=false`. Extensibility/hooks/config: new observe-only `subagent.settled`
hook (family `subagent`); `spawn.pre_create` payloads gain `spawn_role: "subagent"` and a `subagent`
object, and a TTL patch for the subagent role is `capability_denied`; new `[subagents]
result_max_chars` (default 60000, 1000–1000000, global → workspace overlay); no new extension RPC; MCP
sidecars and marketplace unaffected. Public wire: CLI `compozy session subagents [show|cancel]` and
`compozy session list --subagents`; HTTP/UDS list/show/cancel routes, session-list `subagents` filter
(default `include`) and `subagent_summary`; SSE `subagents_snapshot`/`subagent_updated`; transcript
`data-compozy-subagent` part and optional `parentToolCallId`; synthetic `kind`/`subagent_ids`. User
state: new `session_subagents` and `session_subagent_wakes` tables and `session_input_queue.priority`
through one Goose migration. Workspace data isolation: records are workspace-scoped like sessions;
children run in the parent's workspace and worktree (no cross-workspace delegation); CLI/HTTP reads
use session read access and inaccessible sessions return `session_not_found`. Official skill:
`SKILL.md` routing row, `references/native-tools.md` (protocol), `references/tasks-and-orchestration.md`
(subagents vs spawned workers, shared worktree), `references/runtime-operations.md` (operator
surfaces, lifecycle, restart); the creator-wake text now includes the `completed` reason and the
canceled-turn suppression that `internal/session/spawn_wake.go` already implements (same drift fixed in
site `sessions/orchestration.mdx` and `autonomy/safe-spawn.mdx`). Web/Docs: `_uiux.md` S1–S10 (card,
group, hover, divider, waiting banner, tool phrases, status line, native nesting, sidebar chip,
inspector roster) with the `HoverCard` primitive in `@compozy/ui`; site tutorial
`sessions/subagents` ("Delegate to subagents"), `[subagents]` in `configuration/config-toml`,
`subagent.settled` in `hooks/event-catalog`; generated CLI and API references regenerate from Cobra and
OpenAPI. Glossary **Subagent** (delegated, provider-native, subagent wake) and COPY.md §6 "Subagent
Terms". QA: new `RT-subagent-delegate`, `RT-subagent-restart`, `ET-web-subagent-card`,
`ET-web-native-subagent`; `ET-web-session-sidebar-threads` reset to `untested` for the sidebar filter
and chip (ADR-005).

Follow-up 2026-10-09: acpmock `native_tool_call` executes injected hosted MCP tools from the
ACP agent process and emits correlated tool/result updates; the fixture and driver docs live in
`internal/testutil/acpmock/`. Hosted subagent bindings resolve an omitted turn ID only from a
matching authoritative active run/generation and the parent activity snapshot. No public wire,
hook, config, migration, or official skill shape changes. The daemon integration reads back the
parent transcript after a real delegate call, enabling the Web subagent-card E2E fixture without
operator-side delegation or synthetic tool results.


Store remediation 2026-10-09 (fix-store): scoped roster reads reject an empty workspace and
parent, cap pages at 200, and use direct ID lookup for internal cancellation/wait paths.
Wake lookup uses a read snapshot and parent/state index; progress and pending transitions
use the existing immediate transaction boundary. Recovery excludes stopped orphans and
provider-native reservations. The unreleased 00131 migration gains a parent/state wake
index and drops the redundant child index. M2 retry persistence and policy belong to fix-core. Parent catalog upserts follow summary changes while
progress remains on the roster stream. Native tool IDs, hooks, config, HTTP/UDS shapes,
workspace isolation, official skill and site contracts are unchanged. Existing owners:
UT-056, UT-060, IT-021, IT-031, IT-032; QA scenarios RT-subagent-restart and
ET-web-session-sidebar-threads retain their current fail verdict pending the controller's
integrated re-walk. Search ancestry (m19/S9) remains unresolved because the catalog service
combines active/durable rows and recuts pages after the store query; adding contextual
ancestors requires an explicit pagination contract beyond a store-only change.


Fix round 1 (sa-fix-core): wake steering freezes its batch on acceptance, channel-less pending
injection settles with its original turn, and failed wake attempts persist across successor batches
and restart (three failures dispose delivery and log `subagent.wake_abandoned`). The controller
authorized adding `attempts` to unreleased migration 00131 in place; Atlas and sqlc are regenerated.
Native work finalizes interrupted at turn/stop/recovery boundaries without a delivery wake. Recovery
isolates row failures, preserves sent input identity, and resumes delegated work after clean shutdown.
`subagent.settled` observers use the manager-owned asynchronous lifetime; denied concurrent replays
retain `capability_denied`; parent locks retire after their last waiter. Hosted MCP derives omitted
delegation keys from parent turn plus transport request identity when no provider call ID exists.
Public DTOs, tool IDs, configuration and workspace authorization stay unchanged. ROOT descendants
retain hosted native-tool access, verified over real MCP. Web consumers receive accurate native
terminal state, catalog stream and one root attention completion. Official skill/site wording and
real-provider scenario verdicts remain under sa-qa; automated evidence is in sa-fix-core-fix1.md.
The existing RT-subagent-delegate, RT-subagent-native and RT-subagent-restart scenarios own re-walks.

### API fix round 1

Subagent payloads add `created_at` for stable Web ordering. HTTP/UDS cancellation accepts an empty
body; tool request validation preserves `invalid_request` field messages through hosted MCP.
Descriptors own idempotency and validation-error metadata. A shared hosted-name normalizer feeds
transcript cards, native tool metadata, and hook classification. Later native task descriptions update
the stored roster and card; a provider is no longer guessed in the card payload. CLI show/cancel can
resolve an ID through authorized workspace routes without a registered cwd, and runtime display omits
empty fields. Delegated speed defaults to `normal`; elapsed CLI output supports hours. Native tool
IDs, config, hook shapes, workspace authorization, persisted schema, and official skill instructions
are unchanged. Generated OpenAPI, Web client, and SDK contracts co-ship. Existing subagent QA scenarios
remain failed pending the controller's re-walk; targeted API, daemon/SQLite/ACP, transcript, CLI, and
registry suites own regression coverage.


Tools fix round 2 (sa-tools): malformed hosted MCP `tools/call` params/metadata remain SDK-owned
request errors (`-32602`) without terminating the connection. Dispatcher `maxLength` validation
is opt-in through descriptor `InputErrorCode`, including descriptor registration; existing tool
bindings retain their prior behavior. No tool IDs, hook/config contracts, workspace isolation,
persisted data, Web or official skill/site changes. Owning automated evidence: hosted proxy
transport and tools dispatcher suites; existing scenario verdicts remain unchanged.

Fix round 2 (sa-fix-core): cancellation commits canceled/disposed before returning acceptance;
the manager-owned lifecycle task stops the descendant tree independently of client cancellation.
Interrupted pending steering remains deliverable and terminal wakes release transient tracking.
Failed wakes explicitly retry after 200 ms, preserving the existing three-attempt durable cap;
explicit turn cancellation takes precedence over a simultaneous error. Clean restart preserves an
already completed admitted answer instead of adding a continuation turn. Public tool/HTTP shapes,
workspace isolation, hooks/configuration and official skill contracts are unchanged. Web observes
the persisted terminal row before physical stop finishes, consistent with 202/cancel_requested.
Owning automated journeys and verification limits: sa-fix-core-fix2.md; real-provider verdicts remain
with the QA owner. Native-event ingestion must stay inline before turn-settled reconciliation.


Core fix round 3: async `subagent.settled` execution uses the service lifetime and the hook
executor's timeout, so returning from dispatch cannot cancel its subprocess. Subagent spawn denial
returns `capability_denied` with the hook reason alone. Wake retry backoff grows by 200 ms per failed
attempt (three-attempt cap unchanged); disposal derives steer tracking from row wake IDs and retains
partially claimed batches. Native tool behavior follows the existing contract; config/hook schemas,
workspace isolation, official skills and Web shapes are unchanged. Owning tests and limits are in
`sa-fix-core-fix3.md`; RT-subagent-delegate records automated coverage without changing its QA verdict.

Tools fix round 3 (sa-tools): `compozy__subagent_capabilities` previews at most 40 models per
delegable provider, current/default first, and omits model entries for unavailable providers.
Provider options add `models_total` and `models_truncated`; delegate validation still uses the full
catalog. Native descriptor/output schema and generated catalog co-ship with skill/site guidance.
No HTTP DTO, Web, hooks/config, persistence or workspace isolation changes. UT-017 and the native
binding suite own automation; RT-subagent-delegate retains its verdict pending the real-provider re-walk.

Subagents CI follow-up: the skills-disabled startup allowance tracks the two complete bundled
manuals (72,000 characters); the existing complete-manual assertion remains unchanged. No skill
content, public tool/schema, hook/config, isolation or Web contract changes. The memory-retirement
preservation test now isolates migration 00130, keeping its full data/schema/FK checks.

## Memory removal — 2026-10-07

CI Web layout-upgrade follow-up: E2E-008 now seeds the retired Knowledge window directly through the
clientstate store while its isolated daemon is stopped, and inspects the reread raw snapshot before
boot. The existing scenario then verifies registered Session visibility, Knowledge removal and stable
geometry after reload with no console errors. This repairs only the test boundary; production
reconciliation, public contracts, hooks/config, isolation and official skill behavior are unchanged.

CI runtime parity follow-up: the existing HTTP/UDS fixture now opens the registered `session` app
rather than the `sessions` palette view ID, and expects durable harness events for retained skills
and situation augmenters. Removed workspace-knowledge and memory augmenters cannot emit those events.
BR14 registered-app reconciliation and the existing no-op persistence/revision guards remain unchanged;
the exact race-enabled UDS transport CI selector passes. No production, wire, config/hook, isolation,
official skill or Web behavior changes are introduced by this fixture correction.

Review round 3: automatic prompt recovery retains the original prepared ordinary payload independently of the constructed wire request. Each replacement runtime receives one freshly bounded historical replay plus that payload; maintenance recovery retains its literal command and deferred context. The experimental compactSession operation now declares its existing 400 ErrorPayload refusal for inactive sessions (`session_not_promptable`), co-shipping generated OpenAPI/Web contracts. Existing prompt-lifetime, compact-handler and schema suites own coverage. Native tools, hooks/extensions/config, workspace isolation, SQL and official skill instructions are unchanged; existing automatic-recovery and Compact now QA scenarios record the checks. No handwritten Web changes or browser/live-provider walkthrough is claimed.

S14 / UT-W08 marker fields: experimental `compactions[].context_after` supplies the first event-level occupancy report after that ID's first terminal boundary and before the next ID's first terminal boundary; same-turn reports count, counter-only rows and later corrections do not. Experimental `context.cleared_by` identifies the compaction and first terminal sequence only while occupancy is unknown. Existing Go queries/contextusage/API conversions, CLI human/JSON/TOON and generated OpenAPI/Web types co-ship. Per-session ledger ownership, hooks/config and SQL are unchanged; the official runtime-operations skill and existing CLI usage scenario document the additive fields. The Web owner consumes the generated fields; browser scenario walks remain with that owner.

Review round 2: accepted ordinary replay delivery clears effective pending state even when its metadata acknowledgment fails; later lifecycle persistence retries the cleared snapshot without making history deliverable again. Cached replay is re-bounded from its original pre-maintenance message cut under the current workspace derive budget and effective history-tool framing. Native Compact domain codes are co-shipped through shared safe HTTP/UDS/hosted-MCP 409 mapping and the generated public ErrorCode enum. Existing replay/maintenance, tool-route parity and hosted-MCP suites own the regressions; session isolation, hooks/config shape and SQL are unchanged. Existing runtime and native-tools skill instructions remain accurate; affected QA cases are updated, with browser/live-provider walks owned by the controller.

Usage-stream follow-up (US-019 / BR11): the shared HTTP/UDS session stream emits the existing `session_usage_changed` payload for every persisted `compaction` snapshot and `session.compaction_fired` attribution, so Web invalidates the context reading and markers before prompt completion. Push and polling use the existing per-session cursor; no new DTO, native tool, hook/config, workspace scope, schema, or official-skill instruction is needed. Existing `TestWriteUsageChangedEvents` owns ordered mid-turn notification and replay deduplication; `ET-web-session-context-meter` now explicitly requires the mid-turn update. Browser scenario execution remains with the controller/Web QA owner.


Owning decision: `.compozy/tasks/memory-removal/_spec.md` with ADR-001 (hard cut that never blocks
the user), ADR-002 (CompozyOS-side compaction removed; every replay bounded), ADR-003 (workspace
knowledge augmenter removed), and ADR-004 (native ACP compaction observed and requested,
experimental). Release: the release after v0.3.0 (assumed v0.4.0); guide anchor `#memory-removal`.
This is the user's recorded exception to the SD-013 public-surface window for the memory family;
leftovers in user-owned files are retired without blocking the user.

- **Native tools / CLI / HTTP / UDS / MCP / SDK:** the `compozy memory` tree, 40 `/api/memory*`,
  settings, and workspace-ledger operations, the 35 `compozy__memory_*` tools with the
  `compozy__memory` and `compozy__memory_admin` toolsets, MCP `compozy_host__memory__*`, the Host API
  `memory/*`, `memory.backend`, consent `memory:read|write`, the `memory-backend-ts` scaffold, and the
  SDK members are deleted; tool IDs are retired permanently. Added, all `experimental`:
  `compozy session compact`, `compactSession`, and `compozy__session_compact` (toolset
  `compozy__sessions`, risk `mutating`; refusals carry the structural `session_busy` and
  `compaction_unsupported` codes on every surface, and the request is attributed `requested_by`
  `cli`, `http`, `tool`, `goal`, or `web`). Changed: `session.compaction_fired`, usage `compactions[]`
  markers (no `pressure_threshold`; `context_used`/`context_size` are omitted when unknown), the
  session `type` enum (no `dream`), the roles roster (`coordinator`, `auto_title`), and
  `StatusSchemaVersion` `2026-10-07` without `memory`. `GET …/history` and `compozy session history`
  keep returning raw grouped ledger rows (`compaction` snapshot rows plus `session.compaction_fired`);
  only the transcript projection folds one Compaction item per `compaction_id`. After a native terminal
  compaction, the session usage API reports occupancy `unknown` until a later usage update carries
  `used`; the Goal context readers stay unknown until an update carries both `used` and a positive
  `size`.
- **Extensibility / hooks / config:** `context.pre_compact` / `context.post_compact` become
  observation-only (`labels` patch only) with a `compaction_trigger` matcher replacing
  `compaction_reason` / `compaction_strategy`. `[memory]`, `[session.compaction]`, four roles, and the
  `memory.consolidated` trigger event are removed; `[session.derive]` bounds every replay.
  **v0.6.0 shim deletion list** (one shim generation, regime: public surface / user state):
  the `archiveRetiredMemorySettings` config archive (global, profile, workspace overlays), the SOUL
  `memory_policy` ignore rule, the retired tool-ID filter (`RetiredMemoryToolIDs`,
  `RetiredMemoryToolsetIDs`, `DropRetiredToolReferences`), and the extension manifest retired-entry
  filter (`dropRetiredMemoryManifestEntries`), plus AGENT.md and SKILL.md retired hook-matcher
  filters (`ignoreRetiredAgentHookMatchers`, `ignoreRetiredSkillHookMatchers`) for
  `compaction_reason` / `compaction_strategy`, warning once per owner. All of those boundary
  filters expire in v0.6.0. Session migration `00009` and global migration
  `00130` stay as migrations. Alongside the retired-ID tombstones, the session recovery list `retiredInternalSpawnRoles` records exactly
  `memory-extractor` and `checkpoint-summary`. Its recovery boundary is permanent and does not expire in
  v0.6.0 because retained session directories are never deleted.
- **Workspace data isolation:** no workspace or profile boundary changes. Migration `00130` drops the
  memory stream tables, `memory.consolidated` triggers and their dependents, and legacy `dream` /
  `memory-extractor` sessions; session migration `00009` restores events archived by the removed
  compaction (never inside a rewind receipt range). No file is deleted or rewritten: Markdown
  memory, `knowledge/` directories, and `ledger.jsonl` files stay on disk, unread. `<workspace>/knowledge/`
  is no longer injected into prompts. Disk recovery refuses non-empty unsupported session types or
  explicitly retired internal spawn roles before durable-owner verification or metadata normalization. It logs
  `observe.session_recovery_skipped` once per session per observer lifetime, and leaves those session directories unchanged. This is a permanent
  recovery boundary; ordinary user sessions and custom advisory roles such as `reviewer` remain recoverable
  without catalog rows.
- **Review round 1 boundary repairs:** session upgrade restores physically archived transcript entries
  and tool routes using persisted identities, preserves rewind exclusions and live projection state,
  and advances the projection generation once. Review round 2 restores completion from the original
  ordered event context, including boundaries before late routed tool results, while preserving the
  final updated sequence and completed text across repeated opens. Review round 3 preserves routing
  context predating interleaved entries and completion boundaries after intervening foreign events;
  restored entries retain their original identities without disturbing surviving or reused-tool routes.
  Review round 4 includes updates after failed historical compaction attempts, preserving the final
  identity and public transcript sequence through the eventual archival and repeated opens.
  Config retirement follows trigger array-element
  ownership across noncontiguous descendant tables, preserving retained filters. Installed extension
  automation resources ignore `memory.consolidated` before validation with
  `extension.retired_entries_ignored`; explicit API/CLI trigger creation remains rejected. Nested
  derive carries inherited omission evidence so the available history tool points to the immediate
  source session. Archive publication guards and permission failures warn with path/reason and leave
  retired settings inactive in the validated in-memory overlay; the next load retries publication.
  Existing explicit retired-key config writes remain refused. Migration `00130` also removes persisted
  `checkpoint-summary` roles while preserving advisory roles. The oldest-first suffix policy protects
  the last eight replay messages while framing and the first-user pin fit; its unused `KeepRecent` field
  is removed without changing the drop order. Layout reconciliation logs the profile, dropped app IDs and rewritten route count
  after persistence. These repairs add no native tools, hooks, config keys, or workspace/profile
  boundary changes; Web transcript reads/search/anchors retain restored history through the existing
  contracts, and the migration guide's full-history promise remains unchanged.
- **Official skill / Web / docs:** `skills/compozy/references/memory.md` is deleted and every memory
  or CompozyOS-compaction mention is removed; `compozy__session_compact` and Compact now are
  documented. Web drops the Knowledge app, Settings → Memory, the Home Memory tile, memory role
  panels, and the context-meter threshold warning, and gains the Compact now button (context rail meter
  section, no popover), the Compaction timeline item, agent/requested compaction markers, and the
  post-compaction meter sentence. Site: memory docs, the `cli/memory` subtree, landing Memory/Dream
  content, and the `defining-agent-sessions-compozyos` memory section are removed; new
  `sessions/compaction.mdx`; migration guide (root and site) and a breaking release note ship.
  COPY, README, PRODUCT, and the glossary drop memory vocabulary and gain a Compaction entry. Dated
  history (release notes, QA reports, `_done` boards, lessons) stays untouched.
- **QA / verification:** memory-only scenarios, journeys, and charters are deleted; compaction
  scenarios are rewritten; the retirement canary `ET-retired-product-surfaces-absent` covers memory,
  Dream, Knowledge, and CompozyOS-side compaction, including an upgrade leg. The upgraded-home lab
  walk, Compact now, and the real-adapter Goal compaction walk own the user-visible journeys.

## Automations — Jobs and Triggers merged in the Web UI — 2026-10-08

Owner: spec `.compozy/tasks/automations/` (ADR-001..004); one PR from branch `automations`.
The Web UI's Jobs and Triggers apps become one `automations` app (listing, detail, editor, dock,
palette, Settings › Automation row, Loop "Automate ▾"); the daemon keeps both entities and every
canonical noun (`job`, `trigger`). Native tools: ids unchanged;
`compozy__automation_{jobs,triggers}_{list,get}` results gain `last_run`, the two list tools gain an optional `target` input
(`agent|loop|task`) and one description clause naming the UI noun; `native-tool-catalog.json`
regenerates. Extensibility/hooks/config: hooks, trigger events, extension manifests and SDK types
unchanged; `window_layout` resources naming `jobs`/`triggers` are aliased to `automations` with
WARN `windowmanager.app_id_deprecated` until v0.5.0 (none in-repo); `config.toml` keys unchanged,
only Settings labels change. Public inputs on the one-release ladder (removal v0.5.0): web routes
`/jobs*`, `/triggers*` (redirect stubs), CLI `--app jobs|triggers` (stderr warning), window commands,
palette ids `app.open.{jobs,triggers}` / `palette.view.{jobs,triggers}` (WARN
`cmdpalette.command_id_deprecated`). User state: saved desktops migrate permanently through snapshot
v5 (no window closed); palette pins/recents/usage merge through Goose `00129`; `00128` adds the
latest-run indexes and the catalog `target` column. Workspace data isolation: `last_run` is computed
per owner column (`job_id` / `trigger_id`) inside the existing scoped list query; workspace/profile
filters and the other-project detail state are unchanged. Official skill: `SKILL.md` routing row
("Automations (jobs and triggers)"), `references/native-tools.md` (UI noun mapping, `last_run`,
`target`), `references/window-management.md` (retired app ids). Docs: site category
`automation/` retitled **Automations** with tutorials `run-an-agent-every-morning` and
`react-when-a-session-fails`; `jobs.mdx` → `schedules.mdx`, `triggers.mdx` → `events.mdx` (permanent
redirects in `packages/site/next.config.mjs`); inbound links, `loops/catalog.mdx` Automate menu and
`workspaces/window-management.mdx` deprecation note updated; generated CLI reference regenerates from
Cobra. COPY.md and glossary close the pending "Jobs / Triggers" alias row (Automations) and add a
glossary `Automation` entry. Release note `.release-notes/one-automations-window-*.md` carries the
migration block. QA: `TA-web-automations-listing`, `TA-web-automations-first-run`,
`TA-web-automation-detail`, `TA-web-automation-editor`, `TA-web-automations-shell-entry`,
`TA-web-automations-upgrade`, `TA-automation-last-run-agent` replace `ET-web-jobs-triggers-catalog`,
`ET-web-trigger-detail-rule-page`, `TA-web-jobs-zero-inventory-suggestions`,
`TA-web-triggers-zero-inventory-intro`, and `TA-web-automation-preview-toggle`; entry points of
`TA-automation-crud-loop-target`, `TA-scheduled-session-restart-recovery`, `ET-palette-domain-views`,
`ET-web-ui-resilience`, `ET-web-catalog-navigation`, and `TA-056` were flagged.

Fix round 1: native list descriptions preserve the canonical job/trigger nouns and UI mapping.
Shared retired-route vectors preserve explicit queries and leave nested detail paths unchanged.
No wire, config, hook, workspace isolation, or official skill contract changes.

## Modern Go adoption across module boundaries (#482) — 2026-10-06

Owner: this refactor PR (branch `modern-go-482`; issue #482). Behavior-preserving migration of
every Go module (root at Go 1.27.1, `sdk/go`, both SDK examples and both extension fixture modules
at Go 1.26.4) plus `magefiles`, with continuous enforcement: `make go-lint` now lints all modules,
`magefiles` (`mage` tag) and an `integration`-tag Modern Go pass; `forbidigo`/`depguard`/
`copyloopvar` cover the guideline gaps `modernize` does not; `scripts/gate.sh` and CI select nested
module lanes. Native tools: none — `compozy__*` descriptors, schemas and digests are byte-identical
(`make codegen` produced no generated diff). Extensibility/hooks/config: no interface, hook-order,
registry-order or `config.toml` key change; SDK and fixtures are now linted. Workspace isolation:
unchanged. JSON: 1,238 scalar/pointer tags moved to `omitzero` only where `encoding/json` output is
byte-identical; strings/collections, `IsZero` types, interfaces and generated or SDK-generator source
tags keep `omitempty`. Official skill and Web: unchanged. Docs: new developer runbook
`docs/runbooks/modern-go.md` (rule → enforcement map and retained exclusions). QA: no user-visible
behavior, no scenario change.

## Continue/fork runtime selection and top-level placement — 2026-10-06

Owner: this fix PR (branch `fix-continue-agent`; spec `.compozy/tasks/session-continue-fork/`).
A continued or forked child records its explicit runtime/route (fork: the source runtime) as
`runtime.selected` at revision 1, so the unbound child's composer and a runtime-less first prompt
bind the chosen runtime. Continue/fork lineage is provenance, not hierarchy: one predicate
(`store.HierarchyParentSessionID`, web `sessionTreeParentId`) keeps those sessions out of the
sidebar/catalog tree, the supervision active-child signal, and Goal descendant authorization.
Spawned, provenance, and recovery children keep nesting. No SQLite or wire shape changes:
`lineage.kind` (column + meta, backfilled by #684) already distinguishes the edge, and
`parent_session_id` keeps naming the source for the origin pill, the CLI, and the `parent=`/`root=`
filters (which match stored fields as-is). Native tools, hooks, config, and extensions keep their
shapes; workspace isolation is unchanged. Docs: `sessions/lifecycle.mdx`; official skill:
`runtime-operations.md`. QA: `ET-web-session-continue` (steps 10–11), `ET-web-session-fork-from-here`
(reset to untested), `ET-web-session-sidebar-threads` and `ET-web-sessions-catalog-modal` (flagged).

## Live model catalog freshness — 2026-10-06

Owner: `docs/qa/scenarios/MS-live-model-release-refresh.md`.
Claude live discovery now names version aliases after the release their provider label
advertises (`opus` + "Opus 5.5" -> `claude-opus-5-5`, transport binding stays `opus`) and curates
the advertised list, featuring aliases over pinned releases; user curation in `config.toml`
still outranks it. ACP model inspection keeps the advertised list when a per-model option probe
is rejected or runs out of budget (`acp.SessionModelInspection.ModelErrors`, internal); such a
model reports unknown reasoning with a row `last_error` rather than static seed levels. The Web
composer refresh sends `force: true`, matching the settings refresh, and reports failed sources
of signed-in providers that a 200 aggregate refresh returns. HTTP/UDS/CLI routes, DTOs,
`compozy__provider_models_*` tools, hooks, config keys, extension SDKs and SQLite shape are
unchanged; persisted selections of the bare alias (`opus`) still launch because unknown Claude
ids fall through to the transport value. Workspace/profile catalog contexts are untouched. No
official `skills/compozy/` or site documentation change is required.

Explicit caller cancellation aborts ACP discovery, including during its final option probe;
deadline exhaustion still preserves the advertised list. Only aliases resolving to Claude
release IDs receive live featured status; custom transport IDs remain ordinary curated rows.

## Dependency upgrades — 2026-10-05

Owner: `docs/qa/reports/2026-10-05-dependency-upgrades.md`.
Go/CEL/Bubble Tea/ULID and Bun library upgrades retain CLI, HTTP/UDS, native-tool IDs,
hooks, extensions and config contracts. Native TypeScript 7 remains the checker while the
OpenAPI generator uses its supported JavaScript compiler API. Profile input/storage decoders
translate six renamed Lucide slugs losslessly; no profile ID, ownership, workspace isolation,
database shape or stored payload is discarded. The same canonical slug reaches Web and native
profile reads. The compatibility decoder is scheduled for removal in v0.5.0 after persisted
names have been migrated. Official `skills/compozy/` instructions remain accurate.
Web composer hydration waits for the assistant-ui commit before persisting observations,
preserving per-session/project drafts. Catalog publication preserves existing compressed bytes
when decompressed package content is identical across Go toolchain changes. The profile identity
and composer text-entry scenarios plus existing CLI/profile/catalog suites own these journeys.
Desktop restoration commits window frames before mounting layout-heavy bodies, preserving
window identities, geometry, overlays and gestures. The existing 12-window performance E2E
and desktop-shell lifecycle scenario own this Web-only scheduling change; native tools,
data, public contracts, official skills and site documentation need no additional changes.
Release validation additionally repairs run-agent lane cleanup ordering: terminal binding
settlement records its cause before generic cancellation, while returned session IDs and
workspace/epoch ownership stay intact. `compozy__loop_node_cancel`, CLI/HTTP/UDS cancellation
and the Web control retain their shapes and semantics. No schema migration, historical data
rewrite, hook/config/extension change, or official skill/site update is required. The existing
binding integration suite and `LP-per-lane-node-control` own this internal settlement invariant.
HTTP/UDS request cancellation and notification-ledger fault injection are test-harness changes.
Web route entry now follows a live replacement of the remembered-profile read after silent
query cancellation during reconnect, rereading the workspace lens on retries and checking it
again after success. It still waits for authoritative profile identity before
loading scoped work and propagates real read failures. Native tools, HTTP/UDS/CLI contracts,
hooks, config, extension SDKs, persisted data and workspace/profile isolation are unchanged;
no migration or official `skills/compozy/`/site documentation change is required. The existing
route-preloading integration suite and terminal shell-config restart journey own verification.

## Untested QA sweep — 2026-10-02

Owner: `docs/qa/reports/2026-10-02-untested.md`; update this audit as further repairs land.

- **PR 691 CI remediation:** Failed extension removal preserves nullable Profile creation
  attribution with the rest of its rollback snapshot. Token-only programmable view opening
  resolves registered attachments independently of command-channel readiness, retaining
  foreign-client rejection. Web shows the fixed safe non-loopback refusal while keeping
  arbitrary runtime errors hidden; Storybook co-ships catalog WebSocket fixtures.
  No public DTO, route, native-tool ID, hook/config key, migration, SDK or workspace/Profile
  ownership changes. Site and official skills/compozy contracts remain accurate.
  [CI remediation evidence](../qa/reports/2026-10-05-pr-691-ci.md) records owning suites;
  broad deferred QA remains deferred.


- **Durable wait example:** not applicable — editorial only. The site's DSL example
  replaces an unknown event with catalog-backed task.run.completed and links the hook
  catalog. The exact YAML validates through the public CLI. Native tools, CLI/HTTP/UDS,
  Web runtime behavior, extension/hook/config contracts, workspace/profile isolation,
  persisted data and the official skills/compozy/ contract are unchanged. No migration
  or new test file is needed. LP-live-run-survives-extension-disable and
  BUG-20261005-loop-wait-example-unknown-event own the current-cycle evidence.

- **Orchestrated task results:** The bundled staging transform uses the existing namespace
  reference form for task IDs. Managed Goal normal/recovery readers concatenate ACP message
  fragments verbatim, so completed outputs retain the final summary and task identities.
  Action and verdict-only judge collectors also retain whitespace-only message chunks;
  the existing adapter suites own their separate answer/verdict boundaries.
  CLI/HTTP/UDS/native loop status and Web output inspection keep their existing schemas.
  Hook/config/extension SDK contracts and workspace/profile isolation are unchanged; no
  migration or historical output rewrite occurs. The site's copyable implement-tasks YAML
  co-ships the same mapping; the official skill's traceability contract stays accurate.
  LP-implement-tasks-orchestrated-mode and TA-080
  own the fresh replay; the embedded runtime suite and daemon Goal reader suite own the
  regressions. Bugs: BUG-20261005-loop-staged-task-id-literal and
  BUG-20261005-goal-result-loses-fields; BUG-20261005-loop-result-drops-whitespace.

- **Loop catalog profile scope:** Web passes the existing selected-profile or explicit
  aggregate params through the catalog hook, route preloads, filter normalization and
  adapter. The canonical cache key includes that scope; continuation keeps it. The
  cross-workspace command palette preserves its existing acting profile on every page.
  HTTP/UDS, CLI and native loop_list contracts and server filtering remain unchanged.
  Extension enablement, hooks/config and workspace data keep their existing owners;
  no schema migration or official skills/compozy/ contract change is needed. ET-052 and
  BUG-20261005-loop-catalog-ignores-profile own the real leave/return replay. The existing
  query-options suite owns paginated population isolation; route-preloading owns
  loader/hook cache reuse and the adapter suite owns query serialization.

- **Runs filter recovery:** Web carries origin/session filter presence into the existing
  empty-state model and clears all roster filters through their current setters. Server
  filtering, CLI/HTTP/UDS/native tools, extensions/hooks/config, workspace/profile isolation,
  storage and the official skill remain unchanged. LP-008 and the route-composition suite
  own recovery proof; the site Runs guide describes the clear-filter action. Bug:
  `BUG-20261005-loop-filter-hides-existing-runs`.
  Keep the toolbar mounted through query loading/failure so the session-id draft remains
  editable. The existing real-daemon Loops Web E2E owns this distinct lifetime invariant
  for `BUG-20261005-loop-session-filter-disappears`. The existing shared filter search stops
  forcing focus back on blur, allowing its input and menu focus lifecycle to complete.
  No new focus context, exported component prop or visual token changes; the same real-daemon
  E2E covers initial input focus, continuous typing, reload and Escape-to-trigger.
  The Runs view computes its optional filter fallback in the component body so React
  Compiler can compile it; its existing default/explicit-filter behavior is unchanged.

- **Breadcrumb destination:** The Web routing coordinator consumes a navigation-stack entry
  only when it matches the selected parent. A deep link can leave a different entry behind;
  that case uses the existing explicit navigation command. Matching history still pops once.
  Native `compozy__window_*` tools, CLI/HTTP/UDS `window.navigate` semantics, persisted stacks,
  layout migrations, hooks/extensions/config and workspace/profile ownership are unchanged.
  The official window-management reference remains accurate for explicit pop commands; the
  site Runs trail description remains valid. The coordinator suite owns the bridge invariant
  and LP-web-runs-breadcrumb owns the real deep-link/Back/crumb replay. Bug:
  `BUG-20261005-loop-breadcrumb-history-overrides-parent`.

- **Human gate decisions and context:** Accepted approval/request-changes decisions rearm only
  the matching wait epoch inside the existing decision transaction. Reevaluation settles the
  awaiting verdict projection once; the append-only event ledger retains both observations and
  final verdicts cannot be overwritten. HTTP/UDS, CLI and `compozy__loop_approve` keep their
  authorization, routes, flags and decision contract. Pending criteria add an optional rendered
  `prompt` to existing JSON diagnostics and detail DTOs; OpenAPI and generated TypeScript co-ship.
  Existing history remains readable and is not rewritten. The approval event carries the question
  and actual criterion count. Web projects the current generation/gate from durable detail and
  fences its live fallback by the same identity. No SQLite table shape, migration, hooks,
  extension/config changes, or workspace/profile ownership changes. The official skill's approval
  semantics remain correct; the site guide describes durable questions and correct CLI flags.
  The existing gate evaluator, store wait/history/coordinator, and Web run-page suites own the
  distinct boundaries. LP-009/010/011 own the real decision replay. Bugs:
  `BUG-20261005-loop-request-changes-finishes-done`, `BUG-20261005-loop-human-prompt-missing`.
  The Runs table also reserves readable name width inside the shared scrolling Table primitive;
  LP-008 owns mobile/desktop visual proof. No new component, token or public contract is introduced
  for `BUG-20261005-loop-mobile-run-names-truncated`.
  Usage and approval fallback facts now use the daemon's adjusted `started_at` budget clock;
  the elapsed duration shown in Runs keeps its existing semantics. No new wire field is needed.
  The existing usage projection suite and finished review replay own
  `BUG-20261005-loop-usage-counts-human-wait`; the site approval guide explains the distinction.

- **Managed Loop tool policy:** Carry the authored node's allowed_tools through managed
  session creation and reject explicit restrictions that differ from an active pinned
  profile. The existing Manager owns subset validation against the Agent ceiling.
  CLI/HTTP/UDS/native Loop calls retain their routes, fields and deterministic validation
  errors; Web consumes the existing node failure payload. No hook, extension, config key,
  workspace/profile ownership, storage shape or migration changes. Official Loop guidance
  and the DSL reference describe the enforced restriction and immutable reuse policy.
  The existing managed runtime integration suite owns this boundary; LP-046 owns the real
  provider-backed subset/refusal replay. Bug: BUG-20261005-loop-managed-allowed-tools-ignored.
  Session subset failures also retain a typed policy cause through the existing error chain.
  The Loop action_failure shape adds the specific allowed_tools_policy_violation code,
  rejected tool and safe recovery guidance. Existing ErrValidation matching and raw CLI
  error text remain stable; arbitrary errors still receive the safe generic projection.
  This extends the existing failure taxonomy without a new DTO or migration. The same
  integration case owns end-to-end refusal projection; existing session subset and daemon
  safe-failure suites remain canaries. Reopened bug: BUG-20260713-loop-failure-hidden.

- **Loop runtime field names:** Run and automation input wrappers pass their visible caption
  IDs through the existing typed control to RuntimeSelector's caption-plus-value accessible
  name. No shared selector behavior changes. CLI/HTTP/UDS/native tools, extension/hook/config
  contracts, workspace/profile isolation, storage and official skill commands are unchanged.
  LP-002 records the Web impact; no site contract changes. The existing LoopRunInputField
  runtime case owns field distinction and value selection; fresh run/automation form walks
  own real UI proof. Bug: `BUG-20261005-loop-runtime-labels-generic`.

- **Vault name correction:** the existing validator keeps the namespace/path grammar and
  `ErrUnsupportedSecretRef` identity, but reports a usable format correction without echoing the
  rejected ref. CLI/HTTP/UDS/native callers retain their current status and DTO contracts. Web
  New secret composes the existing field HelpTip; rejected writes retain their draft. No hook,
  extension, config, storage, workspace/profile isolation, migration, or generated shape changes.
  Official `skills/compozy/` commands remain valid; the site Vault guide explains supported names.
  `TestVaultHandlersRejectInvalidRequests` owns rejection before storage and safe diagnostics;
  Dora's real Vault recovery/overwrite walk owns UI evidence. Bug:
  `BUG-20261004-vault-name-recovery-missing`.
  The same editor now places its overwrite confirmation in the existing wrapping `AlertActions`
  row instead of the absolutely positioned compact-action slot, keeping the consequence readable.
  No shared primitive or consent behavior changes; browser layout replay owns
  `BUG-20261004-vault-warning-covered`.
  Settings rows also accept an explicit accessible help label for decorated field labels; Vault
  supplies About name without changing input names or the shared HelpTip interaction lifetime.
  The existing settings-field-row suite owns that association. Bug:
  `BUG-20261004-vault-help-name-generic`.

- **Attention policy after workspace deletion:** Channel-only Web writes omit the optional
  profile mute replacement, preserving the server's current list. The canonical policy query
  rereads after workspace-catalog removal; it never filters or rewrites daemon-owned mute rows.
  SQLite replacement retains its transaction and rollback while reporting the existing typed
  missing-workspace error, consumed by the shared HTTP/UDS 404 mapping. CLI/native config controls,
  route/DTO/tool IDs, hooks, config keys, storage shape and profile/workspace ownership are unchanged.
  Official configuration guidance and MS-attention-settings-roundtrip co-ship. The existing Web
  page and SQLite repository suites own their separate write/reconciliation and atomic-error
  invariants; the same public scenario owns the real replay.
- **Task session and start-response ownership:** Dedicated and automatic task workers carry
  the task's stable profile into session admission, and role reuse refuses a different profile.
  Nominal run transitions and task execution retries retain inherited profile identity; shared
  start/publish/approve handlers decorate the existing task/run fields. Task and run inspection
  label their existing task summary through the same owner map. CLI, HTTP/UDS, Web and
  hosted agent start consume that identity without changing routes, DTOs, tool IDs, hooks,
  extension methods, configuration, workspace placement or stored schema. Existing sessions are
  preserved; no history is reassigned. The official task guidance and TA-048 own public replay;
  daemon bridge/role, task service and handler suites own their separate boundary invariants.
- **Scheduler and run-page reads:** Active Dashboard scheduler status/backlog queries refresh at
  the existing dashboard cadence and stop while its window is inactive. The scheduler remains
  daemon-wide. Task/run detail, inspection, history, review lists, result pages and streams carry
  the current profile read scope; route preloads share the same scoped cache identities.
  Application entry hydrates the workspace lens and resolves its remembered profile before
  parallel loaders and shell consumers start; an explicit local view retains precedence.
  A failed identity read reaches the existing route retry boundary without default-profile work.
  Missing OpenAPI selectors are restored from the existing task actor contract, including
  single-profile writes and explicit aggregate reads; generated JSON/TypeScript co-ship.
  This is additive public documentation of accepted parameters, with no renamed surface,
  storage migration, config/hook change or native-tool ID change. Workspace authorization
  remains server-owned. Official task guidance and TA-048 record the visible behavior;
  handler, public-schema, query-controller, adapter and route suites own their distinct invariants.
- **Attached command client lifetime:** HTTP/UDS and CLI client discovery, plus native
  command invocation targeting, use the WindowManager's active command channels. Closed tabs no
  longer cause multiple_clients or remain targetable. Registered presentation/context and attachment
  authorization survive disconnection for reconnect; workspace scope and profile ownership remain
  unchanged. No DTO, route, native-tool ID, hook, extension API, configuration or storage change.
  The official native-tools reference explains live targeting. Existing daemon integration IT-031
  owns disconnect/reconnect behavior; Web E2E-027 and the structured targeting scenario own real replay.
- **Multi-client profile navigation:** the Web runtime refuses admission during a known conflict
  before publishing an optimistic route. Completion of an accepted open uses the window's current
  route, preserving an already consumed dialog intent. Existing conflict recovery and newer-intent
  fences remain authoritative. No public surface, persisted state, native tool, hook, extension,
  configuration or workspace/profile boundary change. Runtime/routing suites own the two races;
  the profile palette and remote-write scenarios retain original-flow and adjacent Back evidence.

- **Delegated profile selection result:** Web persists the canonical selection, returns the
  client-command result over its original connection, then activates the new profile. Direct
  UI selection keeps its optimistic behavior. The internal reply continuation is carried through
  every consumer together; public CLI/HTTP/UDS/native command shapes, WebSocket frames, extension
  contracts, hooks, configuration, storage and workspace/profile authority are unchanged. The
  existing channel/stream suites and E2E-027 own verification; official profile guidance describes
  the persisted result, and the same palette/remote-write scenarios own public replay.
- **Profile palette argument handoff:** Attached CLI/HTTP/UDS/native command invocations retain
  their existing action/args envelope; Web now reads the supplied profile and preserves scalar
  navigation arguments through the same route builder as direct palette dispatch. Settings
  carries create/rename suggestions into the canonical dialogs and consumes their route intent.
  The existing profile selection, lifecycle plan revisions, destructive confirmation and local
  authority remain unchanged. No native-tool ID, extension, hook, config, storage shape, migration
  or workspace boundary changes. Official profile guidance explains the handoff. Existing
  client-op, route and profile E2E suites own validation; the palette and remote-write scenarios
  retain the public replay and the separate unresolved navigation stall.
- **Profile owner response completeness:** Scheduler backlog runs inherit the owning task's
  stable profile ID, and shared handlers decorate backlog task/run owners and task-update owners.
  Existing HTTP/UDS fields now contain their promised identity; CLI and Web consume those same
  fields. No route, DTO, native-tool ID, Host API method, hook, configuration, workspace boundary
  or storage shape changes. Existing task-service and handler suites own the regressions;
  official task guidance and the profile lifecycle scenario carry the public replay.
- **Profile admission race diagnostics:** Session insertion translates only the two known SQLite
  profile availability guards into a typed store refusal, including identity-bound registration.
  Shared HTTP/UDS error handling returns the existing profile conflict payload and recovery action;
  failed automation history retains that guidance. Native session/automation tool IDs and extension
  methods are unchanged; their session admission guard remains authoritative. No new hook, config,
  DTO, schema, migration or workspace/profile ownership rule. Web uses the existing error/history
  fields. Store registration, transport error and automation history suites own their respective
  invariants; official profile guidance and the lifecycle race scenario own operational recovery.
- **Task run and operator action profile selection:** Run lifecycle and recovery, single/bulk
  force controls, fan-out, task update/delete, dependencies and review request/submit now use the
  existing CLI mutation selection boundary. HTTP/UDS routes and DTOs, native task tool IDs,
  extension methods, hooks, configuration and workspace storage are unchanged; no migration.
  Session-bound branches retain their authenticated identity. The existing CLI profile suite
  owns request selection; the profile lifecycle and task-control journeys own real replay.
  Official task guidance documents the affected commands. Web already sends the correct profile.
- **Empty task block lists:** The shared mapper returns an allocated empty array to honor the
  existing non-nullable response schema. HTTP/UDS and native `compozy__task_blocks` share this
  boundary; CLI reads preserve it. No new route, tool ID, schema, hooks, configuration or workspace
  ownership change. The existing HTTP task-block response suite owns regression coverage.
- **Task CLI control profile selection:** Pause/resume/cancel, block/unblock/recover and block reads
  use the existing single-profile boundary before transport. Task routes, native tools, extension
  methods, hooks, configuration, workspace storage and Web behavior do not change; no migration
  is needed. The existing CLI profile suite and the adjacent TA-010 walk own verification. The
  original overview approval repair remains verified. Approval-pending CLI copy is made neutral
  because source policy can require approval for read-only commands too.
- **Extension task response state:** Host API task payloads derive draft from the canonical status
  and copy the persisted creator notification flag, cursor, current run, pause inheritance, block
  reasons and attention metadata, including detail summaries. Free-text state stays redacted. Existing task
  methods, SDK/OpenAPI shapes, native-tool IDs, hooks, configuration, workspace/profile ownership
  and storage remain unchanged; no migration or generated-contract change is required. The task
  serialization suite and TA-001's adjacent extension-command replay own verification. Official
  extension guidance documents the fields; Web already displays the correctly persisted state.
- **Extension Host API workspace/profile binding:** The shared boundary recognizes the existing
  workspace_profile process scope and retains its workspace for domain calls and actor derivation.
  Own-workspace task creation keeps the bound profile; global and foreign workspace requests remain
  refused. Resource methods retain their full compound scope for kernel authorization. Host API
  method names, SDK shapes, native-tool IDs, hooks, configuration, database and workspace placements
  do not change. Existing resource and task handler suites own coverage; the profile approval
  scenario owns the real command replay. Official extension guidance and site permissions docs
  explain the binding. Web consumes the existing execution result without a new contract.
- **Pending palette decisions:** Add `approvals resolve <id> --decision approved|denied` and
  `POST /api/tools/approvals/{id}/resolve` on HTTP/UDS. Existing show/cancel behavior remains;
  OpenAPI now documents their existing profile selector as well. The shared profile resolver
  rechecks availability and session immutability before the coordinator enforces recorded ownership,
  expiry and the single-decision fence. HTTP uses the existing privileged loopback mutation guard.
  Deferred tools retain current policy checks and single-use authorization under the original
  workspace/profile. Web keeps a pending invocation open, exposes an explicit decision, and reads
  asynchronous execution state through a profile-keyed canonical query. Public contracts, generated
  Web types, CLI/site documentation and official native-tool guidance co-ship. No new native-tool
  ID, hook, extension contract, configuration key, database shape or workspace placement; existing
  `compozy__cmd_palette_invoke` callers receive the same approval ticket. No migration is required.
- **Settings restart truth:** Web reads the daemon's existing configuration status for current
  restart requirements, including writes from CLI/HTTP/UDS and other documents. The settings apply
  owner retains restart-required scoped writes outside the global hash until the next daemon boot;
  unrelated live writes cannot erase that requirement. Existing status payloads carry this truth
  across CLI/HTTP/UDS without a shape change or persistence migration. The latest apply
  record identifies the notice dismissed by the operator; it does not decide whether a restart is
  required. A previous successful operation cannot hide a later requirement. Settings mutations
  and terminal restart observations invalidate the canonical status/apply queries. The existing
  session-storage envelope upgrades losslessly from version 0 to 1, retaining operation identity
  and pending mutation while adding the dismissed apply-record ID. No daemon schema, public route,
  native-tool ID, hook, extension, configuration key or workspace/profile ownership changes.
  Official configuration guidance, MS-037 and its existing hook/presentation suites own verification.
- **Native permission cancellation:** ACP emits a terminal system cancellation when its caller or
  connection closes; session persistence marks the interaction canceled and clears derived pending
  attention. The existing native approval deadline reports `approval_timed_out` even when ACP
  returns its normal canceled outcome. Operator allow/reject choices, tool IDs, HTTP/UDS routes,
  authorization, hooks, configuration and workspace/profile ownership stay unchanged. The existing
  interaction status accepts cancellation, so no schema migration is needed. Web consumes the
  canonical projection; official runtime guidance and the profile/attention scenarios co-ship.
  Existing ACP, session transition and daemon bridge suites own the regressions.
- **Extension-declared profile provenance:** Global migration 00127 preserves every declaration
  marker and adds nullable creation provenance: existing rows remain unknown; new profile creation
  records true and binding records false. Creation claims also require the current profile ID, so
  deleting/recreating a name cannot transfer authorship. Existing create-once markers still prevent
  reseeding. Install/apply results consult persisted provenance before emitting the existing
  `extension.profile_created` event when creation races with the operator. CLI, HTTP/UDS and native
  extension detail retain the boolean `created_by_extension`; true confirms authorship, while false
  includes binding and unknown historical origin. No verb, route, native-tool ID, configuration,
  resource placement or authorization changes; workspace/profile ownership remains enforced by the
  existing extension and profile boundaries. Web already reads the shared payload and needs no new
  control. Official extension guidance and site installation docs explain the historical limit.
- **Retained Global history upgrades:** Catalog and health readers accept the workspace-free
  scope written by the existing home-to-Global migration. Creation profile versions 3–5 retain
  their original sandbox/Network fields solely as hash-bound provenance; current creation still
  writes version 6. The catalog's logical scope and the immutable events.db owner are resolved
  separately, with the original creation witness proving Global ownership. Metadata, database
  owner rows and historical hashes are not rewritten; no new schema or migration is introduced.
  HTTP/UDS add read-only `/api/sessions/{session_id}/transcript`, `/transcript/search`,
  `/transcript/outline`, `/status`, `/events`, `/history` and `/stream` routes for Global history,
  enforcing both Global ownership and profile read scope. Existing project routes and mutation
  boundaries stay intact. CLI transcript, search, outline, status, events (including follow) and
  history reads select the owning route; filters, archive selection, bounds and SSE cursors
  retain their existing semantics. Global status omits project-only Heartbeat wake enrichment;
  project Heartbeat failures still propagate. Native session tools keep their existing
  project/caller scope and IDs. No hook, extension SDK or configuration changes. Web links ask
  to enable Global without replacing the remembered project and render retained history read-only.
  Out-of-scope documents hide a session locally without retiring its shared window; only
  confirmed deletion or an explicit delete retires it. Existing presence and content guards remain.
  Generated OpenAPI/Web types, official runtime guidance and session control-plane docs co-ship.
  The retained-history bug and Global scope scenarios own the released-binary upgrade replay.
- **Native tools / CLI / HTTP / UDS:** Generic CLI tool invocation preserves public
  `credential_requirements` metadata and its discovery schema, matching the existing daemon
  contract. Validation patterns retain their exact syntax only inside discovery schemas; descriptions,
  defaults, and unrelated data keep normal secret redaction. Scoped session-list JSONL restores its documented leading `profile_resolution`
  frame for both empty and populated pages; aggregate frames and trailing page metadata remain.
  Profile selection reads retain the effective `profile` and add optional `note` for archived
  remembered fallback; CLI resolution preserves that provenance. No route, tool ID, or command changes.
- **Document-wide streams:** `/api/sessions/catalog-stream`, `/api/worktrees/catalog-stream`,
  and `/api/logs/stream` add WebSocket upgrades with one existing SSE frame per text message.
  HTTP/UDS SSE remains supported. Session/log upgrades resume through `last_event_id`, preserving
  header precedence and leaving existing numeric log query filters unchanged. Stream scopes,
  redaction, event names, payloads, and gateway tickets retain their owners. Upgraded connections
  join transport shutdown through the existing stream lifecycle primitive. Three Web consumers
  opt in so background notifications and profile lifecycle sweeps stay live across documents.
  Official runtime guidance, generated OpenAPI/Web types, and session/worktree docs co-ship.
- **Extensibility / hooks / config:** The shared redactor recognizes the public metadata field;
  nested secret fields and secret-shaped free text retain their existing protection. No new
  configuration, hook, or extension capability.
- **Overview CLI validation:** An explicitly supplied `--usage-window=0` now receives the same
  accepted-value validation as other invalid numbers. Omission retains the 30-day default; HTTP,
  UDS, native tools, and generated contracts already express 7, 30, or 90. No migration is needed.
- **Task execution CLI:** Publish, start, approve, and reject now resolve the selected profile
  through the existing command wrapper before transport. The daemon retains its existing
  ownership checks, including not-found responses for a foreign profile. No wire, native-tool,
  Web, hook, configuration, or persistence change; official task guidance co-ships.
- **Approval CLI ownership:** `approvals show` and `approvals cancel` resolve the selected profile
  through the existing command wrapper before transport, including flag, environment and remembered
  selection. The daemon's ownership checks remain authoritative. No command, wire, native-tool,
  Web, hook, configuration, extension or stored-state shape changes; no migration is required.
  Official native-tool guidance and the existing palette command suite co-ship; the QA report
  records the real pending-approval replay and profile lifecycle plan readback.
- **Automation cursor scope:** CLI transports opaque job/trigger cursors to the daemon. Shared
  HTTP/UDS and native-tool parsers receive the resolved profile scope before fingerprint validation.
  Canonical filter/order/count/cursor validation remains authoritative, including refusal after
  profile or filter changes. Extension Host already binds scope first and is unchanged. Web
  continuation consumes the repaired HTTP boundary. No DTO, cursor version, route, tool ID,
  hook, config, workspace storage or migration changes. Existing CLI cursor fixtures now carry
  real profile identity; public replays cover TA-052/TA-056. Official native-tool guidance co-ships.
- **Global automation details:** The Web detail boundary recognizes the resolved Global lens
  and retains refusal for a different concrete project. Project-owned edit forms resolve agent
  and Loop catalogs from the returned definition's workspace. Server profile authorization,
  mutation ownership and managed-source restrictions remain authoritative. No native-tool, CLI,
  HTTP/UDS, extension, hook, config or stored-state contract changes; no migration is needed.
  Official skill commands and site API guidance remain current. TA-052/TA-056 and the existing
  detail-hook suite own the repair evidence; fresh Chrome/CLI/UDS replay covers saved behavior.
- **Global scope persistence:** Daemon-derived window-scope cleanup no longer persists a stale
  document's navigation snapshot. Workspace readers skip observations for an already retained
  desktop. Explicit selection and first desktop resolution still persist with the same v4 key,
  version 1 envelope and lossless version 0 migration. Open documents retain their own view;
  reload uses the saved selection. No native tools, CLI/HTTP/UDS, hooks, configuration, extension,
  workspace-file or daemon-storage change. Official skill and site commands remain current.
  The workspace persistence suite and MS-web-menubar-global-scope-toggle own the repair evidence.
- **Task-backed job detail:** The Web job read surface reuses the form preview's pure run digest
  to display the persisted task title, description and owner, including the existing job-default
  fallback. Agent and Loop destinations retain their presentation. No native-tool, CLI/HTTP/UDS,
  extension, hook, configuration, profile/workspace isolation or stored-state contract changes;
  no migration is needed. Official skill and site interfaces remain current. TA-052 and the
  existing job detail/form suites own the regression and fresh browser replay.
- **Retained Loop window scope:** A foreground scoped Loop route adopts its known project;
  retained background windows and later shell scope choices no longer trigger that adoption.
  Route ownership validation and persisted scope formats stay unchanged. No native-tool,
  CLI/HTTP/UDS, extension, hook, config or workspace-storage contract changes; no migration.
  Official skill and site commands remain current. The existing Loops E2E suite owns the
  regression, with fresh Bruno replay shared by the Global toggle and automation catalog scenarios.
- **Offline automation pagination:** Jobs and Triggers carry Query's paused state to their
  shared pagination control. Loaded rows remain usable while the disabled control explains that
  continuation is waiting for connectivity. Existing reconnect, focus and invalidation policies
  remain authoritative. No native-tool, CLI/HTTP/UDS, extension, hook, config, profile/workspace
  isolation or stored-state changes; no migration. Official skill and site contracts remain
  current. The existing catalog component suite and both live catalogs own verification.
- **Trigger submission feedback:** The Web trigger editor keeps server submission errors beside
  its persistent actions in both form and preview views. Existing request validation, mutation
  ownership and draft recovery remain authoritative. No native-tool, CLI/HTTP/UDS, extension,
  hook, configuration, workspace isolation or stored-state contract changes; no migration.
  Official skill and site interfaces remain current. ET-web-jobs-triggers-catalog and the
  existing trigger form suite own the hidden-error regression and fresh recovery replay.
- **Automation preview directions:** Job schedule recovery and Trigger webhook/template guidance
  name the existing form/preview footer actions after the permanent preview rail was removed.
  This is a presentation-only correction; draft, validation and submission behavior are unchanged.
  No native tools, CLI/HTTP/UDS, extension, hook, config, workspace isolation or stored-state changes;
  no migration. Official skill and site interfaces remain current. TA-web-automation-preview-toggle
  owns the before/after real replay; existing form/editor suites retain behavior coverage.
- **Saved Loop target recovery copy:** Incompatible and unavailable automation targets give
  edit-mode remedies that preserve the immutable target; creation keeps its picker remedy.
  The existing mode and availability projection remain authoritative. No native-tool,
  CLI/HTTP/UDS, extension, hook, config, isolation, stored-state or migration changes. Official
  skill/site interfaces remain current; both real editors and existing form suites own proof.
- **Local Web bundle revalidation:** Static HTTP responses use the opened file's modification
  time, so COMPOZY_WEB_DIST_DIR rewrites invalidate prior HTML and asset validators without a
  daemon restart. Embedded zero-time assets retain the existing start-time fallback. Routes,
  CSP, range handling, native tools, CLI/UDS contracts, extensions, hooks, configuration keys,
  workspace data and persisted shapes stay unchanged; no migration. Official skill/site
  contracts remain current. The existing HTTP static suite and real entry/rewrite replay in
  TA-web-automation-preview-toggle own regression evidence.
- **Trigger authoring and error recovery:** The Loop mapping example follows the existing
  accepted template grammar; the preview serializes strings as valid sample JSON. Failed
  Trigger detail reads expose the existing catalog-return action alongside the daemon error.
  No native-tool, CLI/HTTP/UDS, extension, hook, configuration, workspace isolation or stored-state
  contract changes; no migration. Official skill and site contracts remain current. The existing
  trigger form/detail suites and fresh Bruno replays own verification, including mapping save
  and independent readback. The mapping copy uses replay evidence rather than a prose assertion.
- **Profile archive audit:** The daemon records `profile.archived` under the permanent operator
  owner, matching the existing delete audit convention. The payload retains the affected profile
  and operation identity. CLI, HTTP/UDS and palette lifecycle calls share the repair; Web receives
  the existing named event and sweeps the unavailable view. Ordinary writes under archived owners
  remain refused. No schema, wire, native-tool, hook, config or extension change, and no migration.
  The existing daemon recorder suite uses real SQLite; official profile guidance and QA replay
  document the event's ownership and restored live projection.
- **Profile operation recovery audit and reservation:** Failure/recovery audits use the same
  permanent operator owner as archive/delete, retaining the affected profile and operation in
  their existing payload. Archived identity audits follow the same rule using an internal subject
  state snapshot; active identity event ownership is unchanged. Pending operations block edits inside the
  canonical manager transaction. CLI, HTTP/UDS and delegated actions share this guard; ordinary
  unavailable-owner writes remain refused. No wire, tool ID, hook, config, extension or storage
  shape changes; no migration is needed. Web observes the existing event stream and refusal.
  Official profile guidance and the recovery QA scenario co-ship. Existing daemon-recorder and
  profile-availability suites own regression coverage.
- **Unavailable profile Web entry:** The window-manager HTTP adapter retains typed profile
  refusals emitted before its handler. The existing desktop projection carries its load error
  to the menubar, which exposes profile recovery and the server's remedy instead of a generic
  layout retry. An explicit profile switch provides access to Settings; remembered ownership
  and the unavailable-owner guard stay intact. No CLI, HTTP/UDS, native-tool, hook, config,
  extension or workspace-storage shape changes; no migration. The Profiles E2E suite and the
  existing recovery scenario cover cold entry and subsequent recovery. Official profile guidance
  names this Web recovery path; site documentation has no separate affected contract.
- **Profile view recovery:** The Web shell keeps its global profile lifecycle feed alive while
  desktop authority reconnects, so externally deleting the viewed profile can sweep the client
  to default. Other stream budgets remain unchanged. Public CLI, HTTP/UDS, native tools, hooks,
  configuration, extensions and persisted state retain their contracts; no migration is needed.
  The official profile workflow remains current. The existing profile E2E suite and fresh
  browser/CLI/UDS replay cover recovery, refresh persistence and retained neighboring profiles.
- **Profile dialog feedback:** Lifecycle mutations retain their failed state for their sole dialog
  consumer instead of also emitting a raw error toast. Inline validation and plan-retry callbacks
  remain active; existing success notices are preserved. Name refusals bind to the submitted value,
  while operation failures remain visible at form level and pending mutations retain their lifetime.
  This changes only Web feedback ownership and the internal create-dialog props/story.
  CLI, HTTP/UDS, native tools, hooks, configuration, extensions, workspace isolation and persisted
  shapes are unchanged; no migration or official skill command update is needed. The owning
  Settings E2E flow covers reserved/duplicate refusals and recovery with a valid name; the existing
  create-dialog suite covers current-value validity, operation errors and pending submissions.
- **Profile emoji keyboard navigation:** Create and edit-identity dialogs let arrow keys reach
  Frimousse's existing navigation listener through Base UI's event customization API. Escape,
  focus containment and all other modal consumers keep their existing behavior. The shared picker
  and dependencies are unchanged. CLI, HTTP/UDS, native tools, hooks, config, extensions, workspace
  isolation and persisted shapes retain their contracts; no migration or official skill change.
  E2E-014 covers keyboard identity selection and the saved public response; fresh keyboard replay
  covers both dialogs, canceled creation, focus return and reload persistence.
- **Profile archive automation pause:** CLI, HTTP/UDS, Web and native profile actions share a
  resource-aware archive plan and atomic pause transaction. Dynamic definitions retain their resource
  identity with a new version; configuration/extension definitions retain their content and receive
  existing enabled overrides. A journaled runtime synchronization finishes before success; failed
  synchronization remains unavailable until explicit operation retry. Other profiles remain unchanged.
  No wire, tool ID, hook, config key or schema shape changes. Official profile guidance co-ships.
  Web renders the same existing paused-list fields; both Web and CLI lifecycle scenarios track replay.
- **Profile deletion ownership:** Public counts and the transactional delete guard include canonical
  job/trigger resource owners and unshadowed legacy definitions, regardless of enabled state.
  Web uses the corrected count to withhold deletion of nonempty profiles. CLI, HTTP/UDS and native
  lifecycle actions share the existing profile_owns_work refusal. No tool ID, wire, hook, config,
  extension or persisted shape changes; no migration is required. Other owners and resource content
  remain unchanged. Official profile guidance and the two lifecycle scenarios co-ship.
- **Profile lifecycle navigation:** Browser Back/Forward uses the existing dialog close operation,
  including its transient drafts and success state. Palette route intents are consumed by the owning
  Settings window after raising a canonical dialog, so cancellation cannot be replayed on reload.
  The existing window-manager route replacement persists the consumed state. Public lifecycle
  commands, HTTP/UDS/native tool IDs, hooks, extensions, config, workspace content and storage shapes
  retain their contracts; no migration or official skill command change is needed. Web lifecycle
  QA and the existing profile E2E suite own the changed behavior.
- **Profile project restoration:** Web transfers the active view only when changing between
  workspace and Global breadth. Leaving a distinct project releases its ephemeral view; re-entry
  waits for the remembered selection query to settle before pinning the client view. External
  updates still leave an already-open client's profile unchanged. CLI, HTTP/UDS, native tools,
  hooks, extensions, config, workspace files and persisted shapes retain their contracts; no
  migration is needed. The official profile guidance and switcher QA scenario co-ship with the
  existing E2E-013, while aggregate breadth and two-client E2Es retain their separate invariants.
- **Profile rename repository offers:** Web derives accepted repository ids from the current
  daemon plan and retains only explicit declines in transient dialog state. Offers start selected,
  name edits preserve declines, and absent candidates cannot enter the request. E2E-016 uses real
  repositories to verify accepted-only movement and unchanged declined content. Public CLI,
  HTTP/UDS, native tools, hooks, configuration, extensions, workspace isolation and persisted
  shapes retain their contracts; no migration or official skill command change is needed.
- **Session stop ownership:** Web single, retry, and batch stops carry the selected session's
  workspace/profile through mutation and cache invalidation. OpenAPI now declares the profile
  selector already enforced by the shared HTTP/UDS handler; generated Web types co-ship. The
  existing native tool, CLI, hooks, config, and persistence contracts stay intact. Session lifecycle
  docs and the official runtime skill explain explicit owner selection. No migration is required.
- **Retained history isolation:** Boot logs typed session-database identity refusals and excludes
  those stores from subsequent boot history processing, allowing healthy sessions to remain
  available. CLI, HTTP/UDS, Web, and native history reads retain the existing ownership refusal;
  no store is adopted or rewritten. Migration failures and cancellation still stop boot. No wire,
  schema, config, hook, or extension change. The daemon operations guide and official runtime skill
  document complete-directory recovery; the existing boot suite and isolated runtime own evidence.
- **Extension manifest compatibility:** TOML and JSON static-resource string paths normalize into
  the current path/profile objects at decode. Current placements, strict unknown-field rejection,
  and canonical build output remain. This SD-013 regime-2 adapter is removed in v0.3.0-beta.31;
  authoring/manifest guides, official extension guidance, and a migration release note co-ship.
  CLI, HTTP/UDS, and native extension build/dev/install callers share the loader; there are no new
  routes, tools, hooks, config keys, Web controls, or stored-state changes.
- **Workspace data isolation:** No persistent state or workspace selection changes.
- **Native invocation approval:** HTTP/UDS approval issuance shares the native input binder with
  dispatch, so workspace names, paths and inherited operator workspace selection produce matching
  approval digests. Supplied input digests are checked before binding; digest-only approvals retain
  their existing bound-input contract. Final post-hook input, profile/session/workspace/agent scope,
  expiry and single-use enforcement remain at the approval store. No tool ID, schema, route, CLI
  flag, Web control, config key or stored-state change; no migration is required. Official tool
  guidance and the owning boot suite co-ship, with real operator replay in the QA report.
- **Native workspace identity:** the shared input binder emits the registration key used by
  session authority and automation/task persistence. Registered IDs, durable IDs, names and paths
  remain accepted selectors. CLI/HTTP/UDS and hosted native tools now address the same project;
  aliases for the caller's project no longer trigger foreign-access approval. Persisted memory
  and configuration identities retain their own resolver paths. This changes no stored shape,
  public field, permission mode, hook contract or Web control and requires no migration. Official
  native-tool guidance and the boot/automation owning suites co-ship; the dated report owns replay.
- **Task catalog workspace selection:** the task service preserves an explicit authorized target
  through the existing task-resource workspace policy instead of replacing it with the caller.
  Omitted targets retain caller defaults and the acting profile still fences the catalog. Native
  dispatch continues to canonicalize aliases and refuse agent global/all scope. CLI/HTTP/UDS
  operator behavior, Web reads, hooks/config, extensions, stored data and public shapes are
  unchanged; no migration is required. The existing task integration suite and official task
  reference co-ship, with a real hosted replay in the owning QA report.
- **Hook authoring reference:** not applicable — editorial only. Tool-event examples and the
  official extension skill use the existing `tool_id` matcher/payload field; permission-event
  `tool_name` remains documented separately. No runtime, wire, config, hook or workspace-state
  contract changes. Public create/restart/catalog/delete replay confirms authoring recovery.
- **Agent context runtime identity:** The shared situation projection prefers the session's
  effective model over its configured agent default. Authenticated HTTP/UDS context reads and
  the fresh prompt context share this correction; pending runtime selection remains intent.
  There is no DTO, tool ID, CLI, Web, hook/config, or persistence change. Existing startup
  snapshots remain historical. The owning situation suite, real provider replay, RT-031 and
  official runtime guidance cover the change; no migration or compatibility adapter is needed.
- **Directory-browser recovery:** The shared Web browser retains known parent/home/root
  destinations when a directory read fails. Both Add project and first-run onboarding consume
  that navigation state; the failed path and error remain visible, and no stale directory entries
  are substituted. Filesystem HTTP/UDS responses, CLI/native tools, hooks/config, stored workspace
  state, and official skill commands are unchanged. The directory-browser suite and the existing
  Add project scenario own regression/replay evidence; no compatibility migration is needed.
- **Onboarding Skip scope:** Explicit Skip enables the existing persisted Global scope only after
  completion succeeds, retaining the remembered project. Normal Finish and failed completion retain
  their previous scope. The change is internal Web orchestration: no API/CLI/native-tool, hook,
  configuration, workspace data, or schema changes. Official structured-surface commands remain
  unchanged; the owning Add project scenario records the populated-catalog handoff and its replay.
- **Official skill / Web / Docs:** Profile guidance documents the optional fallback note. Web
  consumers continue using the existing effective profile field; generated DTOs co-ship. Onboarding
  references now match the observed empty workspace catalog and optional Skip-to-Global flow.
  Onboarding grid sections allow long paths to truncate within their columns; existing controls,
  tokens, and state remain unchanged. Four-width browser replay confirms visible controls.
- **Compatibility:** The profile-selection note is additive under SD-013's public-surface regime.
  Existing profile values and persistence remain unchanged; no migration or deprecation is needed.
- **Verification:** Both regression cases failed before the change. The full redactor race suite
  passes (80.1% coverage); a rebuilt CLI reproduces complete structured HTTP/UDS parity. The two
  session-list regressions also failed before repair; the complete CLI race suite passes, and
  rebuilt scoped/aggregate JSONL output retains one leading frame and a usable trailing page.

## Release PR 680 — CI and generated extension packaging

- **Native tools / CLI / HTTP / UDS:** existing extension init, build, install, update,
  disable, remove, and tool invocation contracts are unchanged.
- **Extensibility / hooks / config:** TypeScript tool, memory, and connectivity templates
  bundle runtime dependencies with the existing Bun build convention after type checking.
  Newly generated packages remain executable outside the source tree. No SDK API, hook,
  permission, or configuration schema changes.
- **Workspace data isolation:** no persistent state changes. The nightly journey uses its
  isolated daemon home, registry server, and generated source directories.
- **Official skill / Web / Docs:** no operator command changes in `skills/compozy/` and no
  product UI changes. The extension quickstart documents the standalone build; the existing
  authoring QA scenario maps to the restored TypeScript/Go nightly lifecycle coverage.
- **Compatibility:** existing user sources are untouched; the template build-script correction
  applies to newly scaffolded extensions. No migration is required.
- **Verification:** the scheduler integration fixture explicitly claims its active run because
  equal queue timestamps are ordered by run ID. Its escalation assertions remain intact.
  Nightly coverage continues to reject an empty executable scenario set.

## Shell rail v2 — rail dock, flush tiling defaults, light and dark themes

Owning design: `docs/design/opendesign/shell-rail/` (`shell-rail-v2.html`, `DESIGN-NOTES.md`,
`brand-spec.md`, `IMPLEMENTATION-PLAN.md`); orchestration contract `.compozy/tasks/shell-rail/CONTRACT.md`
(decisions D1–D9).

- **Native tools / CLI / HTTP / UDS:** additive only. `compozy__layout_arrange` and
  `compozy layout arrange --arrangement` gain `main_stack` (the first listed window takes a 60% main
  column; the rest stack beside it); the OpenAPI enum and generated clients carry it. The command
  palette registry gains `layout.arrange.main-stack`, `layout.arrange.columns`, and
  `window.move_to_desktop.1` … `.9`, all unbound by default and bindable through
  `window_manager.shortcuts`. `layout.arrange` gains an optional `keep_frames` boolean (DTO,
  OpenAPI, generated Web types, `compozy__layout_arrange` schema, CLI `--keep-frames`): set, each
  named window stands for its whole tab frame and a deck is arranged whole; omitted, every named
  window is still its own participant, exactly as before. The shell's Window › Arrange sends it.
  No `compozy__*` ID, route, DTO field, or verb is renamed or removed.
- **Extensibility / hooks / config:** no new hook, event, or extension capability; arrange presets
  and move-to-desktop run through the existing layout/window commands and emit the existing
  window-manager events. Three public `[window_manager]` **defaults** change (SD-013 public-surface
  change, auto-migrating because only the default moves): `gaps.*` 8/8/10/8/10 → `0`,
  `new_window_policy` `floating` → `beside_focus`, `bindings.bottom_center` `reserved` → `zoom`.
  Explicit values in `config.toml` or layout documents keep winning; no key is renamed and no stored
  value is rewritten. The repo `config.toml` example follows the new defaults. The theme is not a
  config key: the preference lives in browser localStorage (`compozy.theme`: `light` | `dark` |
  `system`, default `dark`) and is applied before first paint by the same-origin `/theme-boot.js`.
- **Workspace data isolation:** unchanged. Window arrangements stay per (workspace, profile); new
  presets and moves act only on the addressed workspace's topology. The theme is per browser, never
  per workspace or per profile, and never crosses to the daemon.
- **Official CompozyOS skill:** `skills/compozy/references/window-management.md` documents
  `main_stack` and `--keep-frames` / `keep_frames`; its configuration section states no default values, so the default changes need no
  skill edit. `references/configuration.md` points to the same section; checked, no stale values.
- **Web / Docs impact:** the Web shell is redesigned — full-width 52px topbar with the desktop pager
  and All desktops in the tray, the dock as a 60px left rail with a profile / theme / Settings foot
  (bottom tab bar below 960px), gutterless flat tiling with 9px hairline seams, browser-style window
  tabs, quiet window controls, a flat default desk with an empty-desktop card, Inter/Geist Mono type,
  and light plus dark themes across every primitive. `packages/site` keeps its own theme and type
  (D9, pinned in `packages/site/app/global.css`). Public docs updated:
  `configuration/config-toml.mdx` (new defaults), `configuration/shortcuts.mdx` (new palette ids),
  `cli/layout/arrange.mdx`, `workspaces/window-management.mdx`. Internal design references updated:
  `DESIGN.md` (per-theme tables), `docs/design/opendesign/design-system/` (chapter 02 and the shared
  CSS), `COPY.md`, `docs/_memory/glossary.md`.
- **Compatibility:** user state is untouched (no migration; layout documents, profiles, and
  `config.toml` values survive as written). Users who relied on the old defaults restore them with
  explicit values; the release note carries the SD-013 migration block. Retired internal tokens
  (`--shell-glass*`, dock/window shadows and radii, traffic-light sizes) are internal-regime and are
  deleted with their last consumer, without aliases.
- **QA:** changed shell scenarios are reset to `untested` and new ones added (seam resize, arrange
  presets, move window to desktop, dock foot + compact tab bar, empty-desktop card, Inter type ramp,
  theme scenarios); `ET-web-dock-magnification` is deleted and `ET-web-geist-wght-medium-510`
  retired. The final QA pass walks them.
- **Polish round 2 (P6, window opening):** `new_window_policy` gains `tab` and it becomes the default
  in both config layers (was `beside_focus` on this unreleased branch, `floating` in the last
  release): a client open joins the client's focused window as a tab when that window is visible on
  the open's desktop, otherwise it falls back to beside-focus placement (an empty desktop gets one
  full pane). Clientless opens never join a frame by policy; a peer client keeps its visible tab when
  another client's open creates a new frame. `window.open` gains an optional `floating` flag
  (additive: contract DTO, OpenAPI/TS, `compozy__window_open`, `compozy window open --floating`);
  it conflicts with `insert_tiled`/`stack_target_window_id`. The Settings enum, Settings › Layouts
  picker (Tab in focused window), `config.toml` example, site docs (`config-toml.mdx`,
  `window-management.mdx`, generated `cli/window/open.mdx`), the release note's migration table, and
  `skills/compozy/references/{window-management,native-tools}.md` carry both. Web: rail ⌥-click
  splits, ⇧-click opens on a new desktop, and the rail menu (now on Sessions too) offers new tab /
  split / new window / new desktop / Go to tab. Workspace data isolation unchanged. QA: dock default
  size, Sessions launch, multi-instance, terminal native flow, and tab deck scenarios updated.
  E2E triage on the integrated tree added three product fixes with no contract change: snaps store
  exact zone fractions (odd-width desks drifted), a client's fallback focus after a close resolves to
  the frame's shown tab (daemon `focusForDesktop`), and Continue/Fork "New window" opens the child as
  a split so the source stays visible under the tab default.

## PR 685 — Wake creator on child turn completion

- **Native tools / CLI / HTTP / UDS:** no `compozy__*` ID, toolset, route, DTO, flag, or schema
  changed. `SpawnWakeReasonCompleted` ("completed") is an internal session wake reason consumed by
  the daemon bridge; no public surface gains a value.
- **Extensibility / hooks / config:** no new hook, extension capability, SDK shape, permission, or
  config key. The existing `NotifyCreator` lineage flag and notification opt-out still gate delivery.
- **Workspace data isolation:** unchanged. Wake dispatch resolves the creator from the child's
  recorded lineage parent and rejects self-wakes; no new table, migration, or cross-workspace read.
- **Official CompozyOS skill:** checked `skills/compozy/` spawn/wake/creator-notification guidance
  (`references/runtime-operations.md`, `references/native-tools.md`, `references/tasks-and-orchestration.md`);
  no reference needs updating — no public verb, tool, or config changed.
- **Web / Docs impact:** no `web/` route, component, or hook change; no `packages/site` doc change is
  required.
- **Compatibility:** additive internal behavior — `SpawnWakeReasonCompleted` is a new reason value and
  the `BadgeDone` mapping was previously a no-op for waking; no SD-013 public-surface break, no migration.

## Package cleanup — Network, Bridges, and managed Sandbox hard cut

Owning decision: `.compozy/tasks/pkgs-cleanup/adr-hardcut.md`; implementation and validation evidence:
`.compozy/tasks/pkgs-cleanup/implementation.md`. This is the user's explicitly authorized exception
to SD-013; no compatibility window or lossless translation of retired product data is required.

- **Native tools / CLI / HTTP / UDS / SDK:** remove retired product commands, tools, routes, schemas,
  flags, and DTO fields together. Tasks/autonomy, Goal, SOUL, HEARTBEAT, attention, status cursors,
  local session operation, MCP/ACP adapters, and transport networking remain.
- **Extensibility / hooks / config:** remove Bridge providers, notification presets/subscriptions,
  Network participation and managed Sandbox configuration. Retain tool extensions, hooks, authored
  context access, webhooks, and Gateway; `[gateway]` uses `gateway.private` / `gateway.public` and
  digest-confirmed requirements. Preserve Herdr hook IPC and native provider execution policy.
- **State / isolation:** migration 00121 deletes retired product tables, Network wake runs and their
  dependent records, and obsolete fields; clears retained references; rebuilds retained ownership
  constraints. Local sessions, Tasks and ordinary runs, workspaces, SOUL, HEARTBEAT, notification
  cursors, and recorded Gateway consent remain. Backup and destructive-state disposition are in the
  release-note migration block and public migration guide.
- **Web / docs / official skill:** remove product routes, panels, forms, search/navigation entries,
  landing sections, Marketplace Bridge catalog, screenshots and dedicated RFC/design guidance.
  Rewrite mixed Task/Loop/agent documentation around retained local functionality. The canonical
  `skills/compozy/` instructions describe only supported operations. Published release history stays
  historical; old blog descriptions carry a current-scope notice.
- **QA / verification:** owning suites verify retired surfaces are absent and retained local journeys
  remain, including SOUL/HEARTBEAT authoring and wake policy. Current QA scenarios drop obsolete journeys
  and retain historical run evidence. Site content generation, typecheck, tests, build, and generated
  CLI checks are tracked in the implementation checkpoint with their actual status.

PR 681 review/CI remediation: migration 00121 deletes triage owned by retired Network actors rather
than relabeling it into a retained actor's composite key; existing daemon triage flags survive
upgrade and reopen. Extension TOML/JSON loaders reject `network_participation` with Gateway rebuild
and digest-confirmation guidance; no compatibility conversion or implicit authorization is added.
Migration/release guidance distinguishes preservation of the recorded consent tuple from authority
for a new manifest. Public routes, native tools, hooks, workspace boundaries, and the official skill
remain as audited above. Web rendering sections are decomposed without changing controls or state.
Owning migration, manifest, runtime, and browser suites verify the corrected paths.

## Issue 669 — Preserve whitespace in session transcripts

- **Session transcript:** canonical, legacy, and raw agent text retain whitespace-only chunks between
  nonblank chunks through projection; raw nonblank text also retains surrounding spaces. The existing
  Web renderer keeps split Mermaid fences within their code block and renders subsequent Markdown
  headings and paragraphs normally.
- **Persisted sessions:** projection version 2 replays only assistant entries containing whitespace-only
  chunks or padded raw text when a version 1 session database opens. It leaves the authoritative event
  ledger, unrelated entries, message identity, sequence fences, active entry, and generation unchanged.
  The upgrade is transactional and idempotent; no SQL schema migration is needed.
- **Surfaces and isolation:** the session transcript REST and stream payloads inherit the corrected
  text. Routes, SDK shapes, configuration, native tools, hooks, and workspace ownership are unchanged.
  Inactive-session query opens upgrade version 1 through the owned writable path before returning a
  read-only reader; direct read-only opens still never mutate a database.
- **Verification:** transcript parser/projection regressions and the persisted version 1 upgrade
  regression cover exact Markdown bytes, unrelated data, identity, generation, and repeated open.

## Issue 671 — Awaited child output matches its declared shape

- **Native tools / CLI / HTTP / UDS:** Loop validate and publish reject unsupported `run-loop`
  `produces` fields, types, or constraints. Existing run/status/result routes and IDs stay unchanged. Awaited
  nodes with the exact declared `loop_run_id` and `status` strings persist those terminal values.
- **Extensibility / hooks / config:** no new hook, extension capability, or configuration key.
  The authored `produces` schema selects the structured result already allowed by the Loop DSL.
- **Compatibility / isolation:** awaited nodes without `produces` retain their scalar terminal
  output. Historical unsupported declarations retain that scalar too. Existing Run snapshots and
  workspaces are unchanged; child identity still comes from the same-workspace parent-owned Run.
- **Web / docs / official skill:** the shared validator supplies Web editor diagnostics without a
  UI change. Site authoring references document both result forms. The official Loop skill already
  directs operators to the persisted `child_loop_run_id`; no instruction change is needed.
- **QA / verification:** `LP-run-loop-await-child-ordering` adds declared-output and validation
  checks. Focused linter and coordinator tests cover rejection, child `done`/`no-op`, legacy scalar
  output, and downstream template rendering. A live restart walk remains separate evidence.

## PR 661 CI remediation — metadata-only session restart

- **Native tools / CLI / HTTP / UDS / extensions / hooks / config / official skill:** no contract or configuration change. The existing restart action can reach ready when a concurrently accepted, unbound session has metadata but no event database.
- **Workspace data isolation and compatibility:** the boot upgrade still verifies catalog ownership and migrates every existing retained event database. Only an owned session with no runtime transition or ACP identity and no database has nothing to upgrade; missing histories for previously bound sessions, even if now unbound, and incompatible existing databases still refuse boot. No state is deleted or migrated by this change.
- **Web / Docs / QA:** no UI or public documentation shape changes. `TA-scheduled-session-restart-recovery` and its existing `jobs-hardening.spec.ts` browser journey own the restart evidence; the manager query suite covers metadata-only boot and the bound-session refusal.

## Clarify keepalive — unbounded default plus ACP ping

Owning spec: `.compozy/tasks/clarify-keepalive/_spec.md` (Part II §Impact Analysis lists delete targets and regimes; ADR-001 records the ping-transport decision; reuses `.compozy/tasks/clarify-timeout` ADR-001 for the unbounded default).

- **Native tools / CLI / HTTP / UDS:** `compozy__clarify` keeps its ID, schemas, and risk; `session clarify pending|answer` keep their verbs and shapes except unbounded pending reports `deadline: null`. No route, DTO, or verb added or removed.
- **Extensibility / hooks / config:** extension `clarify/ask` and both SDK `AskClarification` paths inherit the wait and keepalive with no manifest, permission, or SDK change. Config `tools.clarify.timeout` keeps its key and duration shape; omitted/`0s` becomes unbounded (default flips from 5m), `1s`–`24h` stays finite — SD-013 regime 2 with release-note migration block, explicit finite values auto-keep working. The key is agent-mutable at user scope only: workspace and profile writes are rejected (`--scope user` guidance). New ACP agent-facing notification `_compozy/clarify_ping` (identity-only, ignorable by non-supporting agents). Follow-up (2026-09-18): the ACP ping alone does not keep real agents alive — opencode's MCP client aborts any hosted tool call after its ~60s default request window, and the ACP notification never reaches that timer. The hosted stdio proxy now emits standard MCP `notifications/progress` (every 30s while a call blocks, token echoed from the request) so `resetTimeoutOnProgress` clients reset instead of canceling; clients without a progress token receive nothing.
- **Workspace data isolation:** pings resolve session → own live agent process only; no cross-session or cross-workspace delivery. Pending waits stay broker-owned in memory; no stored-data change, no migration.
- **Official skill:** `skills/compozy/references/runtime-operations.md` clarify section stays valid (same verbs); provider contract note for `_compozy/clarify_ping` co-shipped in `packages/site/content/docs/agents/providers.mdx` ("Clarification keepalive") alongside the spec's `_dx.md`.
- **Web/Docs/QA:** no `web/` rendering change in this spec (zero-deadline display owned by `clarify-timeout`); the nullable wire deadline co-ships only the regenerated OpenAPI nullable flag, the generated TS type, and a matching `string | null` parameter widening. `packages/site` co-ships the config reference, the provider doc, and the stale-bounded-wording sweep (`tools/toolsets.mdx`, `sessions/permissions.mdx`, `extensions/develop.mdx`); the durable clarify transcript projects `deadline: null` for unbounded waits. QA: `J-answer-agent-requests` gains the unbounded branch, MS/RT scenarios and four charters carry the cycle. Verification owned by `_tests.md` (bridge/config/session/acp suites plus E2E-001/E2E-002).

## Issue 667 — Start session workspace default agent

- **Web:** unspecified Start session actions preselect the active workspace registration's
  `default_agent`; worktree actions use their owning workspace registration. Agent-specific
  actions preserve the explicitly selected agent. An absent default retains the existing
  `general` fallback and still requires a valid agent before submission.
- **Native tools / CLI / HTTP / UDS / extensibility / hooks / config / SDK / official skill:** no
  contract, configuration key, or behavior change. The Web reads the existing workspace catalog.
- **Workspace / profile isolation and compatibility:** the chosen agent comes from the exact
  target workspace row; no other workspace default, session profile binding, or persisted session
  data changes. Existing sessions retain their agent bindings.
- **Docs / QA:** workspace configuration guidance and the Start session scenario describe the
  preselection. The session-create hook suite covers ordinary and worktree launches; the
  isolated daemon-served browser replay confirms the registered default in the dialog.

## Issue 655 — Claude model identity and effort discovery

- **Native tools / CLI / HTTP / UDS:** routes and tool IDs are unchanged. Model payloads add
  `reasoning_known` and `reasoning_apply`; OpenAPI and generated Web/Go/TypeScript SDKs co-ship.
  Discovery retains each transport's inspected options and projects the same deterministic route
  used by Claude launch. Successful writes require matching provider readback.
- **Extensibility / hooks / config:** no new hooks or configuration keys. Explicit apply strategies
  and authoritative configuration matrices remain enforced. Future advertised effort identifiers
  remain provider-owned strings.
- **Compatibility / isolation:** saved selections, favorites and runtime configs keep their identities.
  Exact versions, account/profile/workspace keys and private transport mappings remain distinct.
  Global migration 00120 adds a validated per-binding option snapshot with an unknown default;
  existing rows and dependent selections survive unchanged. Failed discovery retains prior rows,
  last-success evidence and an explicit stale/error status. No manual cache repair.
- **Web:** unknown capability has its own footer state. Session options hydrate only the effective
  model when negotiation is enabled, including initially unknown effort; they do not replace pending
  or queued intent. Standard thought levels are dedicated controls, not advanced-option duplicates.
- **Session lifecycle:** unbound logical resume defers catalog validation until the next prompt's
  actual binding, matching initial creation. Bound sessions retain their existing resume behavior.
- **Docs / official skill / QA:** site and runtime-operation guidance explain exact discovery,
  negotiation policy and confirmed application. Existing catalog, selector and continuity scenarios
  own the real walkthrough; the issue 655 report tracks evidence and remaining limitations.

## Issue 654 — Bulk worktree removal and missing-record cleanup

- Web composes existing singular remove/dismiss operations in both workspace lists, using immutable workspace/profile/record identity, bounded selection, per-item receipts and failed-only reconciled retry. Successful cleanup clears only matching workspace UI scopes.
- Shared HTTP/UDS remove and dismiss handlers enforce explicit or authenticated session profiles against the retained record owner; operator calls without a selector infer the existing owner at the API boundary, preserving shipped clients (SD-013 lossless boundary translation); optional profile selectors now co-ship in OpenAPI and generated Web types. Existing routes, verbs and native tool IDs remain unchanged. The catalog stays cross-profile and is not mutation authority.
- Dismissal uses the domain usage fence and active-session check, is idempotent by retained ID, and never touches files or branches. Missing reconciliation uses compare-and-swap so stale list reads cannot overwrite removal/dismissal. Restore rejects a competing dismissal and a foreign owner.
- No SQLite/config/extension/SDK/hook shape changes or migrations. Existing removal hooks and Git safety checks remain authoritative; no force or session-stop batch operation is introduced. The official Compozy skill's ownership, cleanup and retained-history commands remain valid.
- Owning tests: worktree removal/recovery and real Git lifecycle; shared API core worktree suite; existing Web hook, scope-store and two list interaction suites; real-daemon worktree E2E. QA report: `docs/qa/reports/2026-09-16-worktree-bulk-delete.md`. Site removal/recovery docs and affected scenarios explain selection and recovery.

## Issue 653 — Rendered Markdown hierarchy

- **Web:** every `<Markdown>` surface gains a real heading ladder (22 / 18 / 16 / 15 / 13.5 px over the 15 px body), semibold emphasis, accent-strong underlined links, wider block rhythm, and framed tables with a tinted header that scroll inside their own frame at narrow widths. `compact` surfaces (tool panels, palette previews, and now the reasoning panel) keep their previous heading sizes, cell padding, and indents, and still gain the link, emphasis, and table-frame fixes. The reasoning panel uses `compact="relaxed"`, which keeps its previous paragraph rhythm.
- **Design system:** adds `--text-prose-h1..h3` and `--tracking-prose-h1..h3`; inline code now uses the existing `--text-inline-code`. `DESIGN.md` and the font-size class list are regenerated. Links are a deliberate, reviewed use of accent in prose; the underline keeps them recognisable without colour.
- **Native tools / CLI / HTTP / UDS / hooks / config / extensions / SDK / official skill:** none. The Markdown safe-mode contract (sanitisation, URL transform, image fallback) is unchanged.
- **Workspace / profile isolation and compatibility:** none. No stored data, routes, or public shapes change.
- **Docs / QA:** `ET-web-session-transcript-calm-grammar` (message bodies), `RT-055` (reasoning), `TA-107` (streamed width), `ET-web-agent-detail-tab-parity` (AGENT.md via `DescriptionCard`), `ET-palette-domain-views` (compact palette detail), `TA-web-task-detail-redesign` (task description card), and `TA-web-task-result-disclosure` (Markdown task result) carry dated impact entries; the `DescriptionCard` and task surfaces were not inspected with the Storybook verification and the live-runtime walk still owed. A token contract test, reading the same constants the components render with, keeps H1–H3 above the prose body and the link text and underline at their contrast floors on every prose surface; `MessageMarkdown` stories `LongAnswer` and `NarrowColumn` are the representative sample.

## Issue 651 — Session deletion profile scope

- Web single and bulk deletion send the selected session owner profile and workspace.
- Successful deletion rereads the owning workspace catalog, global catalogs, and attention counts even without catalog SSE; unrelated workspace caches remain untouched. Browser response matchers require the profile query and QA captures retain separate profile evidence.
- OpenAPI and generated consumers now declare the already-supported optional deletion profile selector. HTTP/UDS routes and authorization are unchanged; wrong-profile requests remain rejected.
- Native tools, CLI, hooks, configuration, extensions, SDK and official skill syntax are unchanged.
- No stored-data migration or profile boundary relaxation. Existing session QA covers non-default owners and neighbor preservation.


## Issue 644 — Marketplace acquisition recovery and production images

- **Native tools / CLI / HTTP / UDS:** existing Marketplace operations retain their IDs, routes and
  schemas. GitHub repository tarballs use the API JSON Accept type before following the archive
  redirect; binary release assets keep their binary media type. Source diagnostics retain safe HTTP,
  DNS, TLS and outbound-policy classifications without exposing upstream bodies or credentials.
  Git archive global PAX metadata is consumed without creating filesystem nodes; the decompressed
  byte limit still includes metadata and all actual entries retain path/type/count safeguards.
- **Extensibility / hooks / config:** no new keys, permissions, hooks or SDK shapes. Public plugin
  acquisition remains unauthenticated, commit-pinned, bounded and governed by outboundpolicy.
- **Workspace / profile isolation and compatibility:** existing source generations, cached entries,
  installation ownership and user data remain intact. No migrations or compatibility removals.
- **Web:** only degraded sources are named in refresh failures. Retry invalidates and rereads the
  canonical catalog as before. Shipped catalog icons reuse the repository assets in the web bundle;
  supported data images remain available and unsupported remote icons fall back before a request.
  CSP stays unchanged. No arbitrary image proxy or browser network allowance is introduced.
- **Official skill:** `compozy` tools-and-skills guidance remains correct: inspect source diagnostics,
  preserve cached entries and retry through the existing refresh operation; no command change.
- **Docs / QA:** Marketplace index and source docs explain recovery, diagnostics and image support.
  The existing landing scenario and Marketplace E2E suite cover partial failure, cached entries,
  Retry/Refresh recovery, production CSP image loading and viewport screenshots. Public acquisition
  is an opt-in CI integration probe; first CI reproduction fetched 52 plugins and then failed at the
  archive endpoint with HTTP 415. The next probe exposed rejection of Git global PAX metadata;
  canonical extraction tests now cover metadata acceptance and byte limits. All corrected-head
  gates and real browser evidence run in CI.

## Context rail quiet defaults (fix/context-rail-quiet)

- **Native tools / CLI / HTTP / UDS:** none. `/usage`, `/usage/turns`, and the session context
  read keep their DTOs; `reported_turn_id`, `reported_at`, and `pressure_threshold` still arrive and
  still feed the stale cue, the bar tick, and the tooltip compaction sentence.
- **Extensibility/hooks/config:** no contract, hook, permission, SDK, or config changes.
- **Workspace data isolation:** no schema, query, or authorization change.
- **Web / Docs / official skill:** Web only. The composer tooltip drops its provenance row
  (`reported` chip, `as of turn <id>`); the rail meter drops its `reported` chip and the
  clock/threshold line, keeping a chip only for loading, unavailable, stale, near compaction, and
  estimated size; Turns ships folded behind the same chevron head as Compozy context. The current
  row in the sessions sidebar drops its accent left bar and keeps the selected tint. QA scenarios
  `ET-web-session-context-meter`, `ET-web-session-context-sidebar`, and
  `ET-web-session-sidebar-threads` record the new reads. No skill or docs-site change.
- **Verification:** owning unit suite `session-inspector.test.tsx` and the focused browser E2E
  `session context E2E-001` against the acpmock fixture.

## Pending stop recovery after a Goal generation change

- **Native tools / CLI / HTTP / UDS:** existing Goal cancel/clear/replace and session-stop recovery
  select checkpoints from the Run's current generation. Historical checkpoints remain retained;
  an already-fenced prompt in an older generation cannot block daemon readiness.
- **Extensibility/hooks/config:** no contract, hook, permission, SDK, or config changes.
- **Workspace data isolation:** the existing scoped Run authorization and transactional ownership
  checks remain authoritative. No schema migration or data deletion is needed.
- **Web / Docs / official skill:** desktop startup and existing Goal controls inherit the fix.
  No UI or skill syntax changes. The affected QA scenario records the restart regression.
- **Verification:** `TestGoalTurnRuntimeLifecycleIntegration` covers current-generation cancellation
  and retained history with real SQLite. Time-travel and inline Goal replace/clear suites also pass
  with the race detector. Recovery passed on a database copy and through two real daemon boots.
  The full integration-tagged lint scan reports six pre-existing findings outside the changed lines.

## Issue 639 — Checkpoint role configuration status

- **CLI / HTTP / UDS / Web:** the shared role projection reports checkpoint availability from the
  daemon-level session-compaction configuration or the existing memory gate, subject to the effective
  role switch. List and detail keep their schemas, provenance, diagnostics and configured runtime.
  Web consumes that same projection; no component, layout or interaction changes are needed.
- **Invocation:** the resolver continues to require an actual compaction invocation when memory is
  disabled. Status reads neither invoke a summary nor prove that compaction has executed.
- **Native tools / extensibility / hooks / config:** no role-inspection native tool exists; existing
  CLI/API management surfaces remain authoritative. No tool ID, hook, SDK, key or default changes.
- **Workspace / profile isolation:** use the existing effective configuration resolver; workspace
  and profile role/memory overrides remain scoped. Both compaction availability and the pressure
  scheduler use the daemon-level compaction setting; scoped compaction overrides do not reconfigure
  that scheduler. The daemon memory master still suppresses workspace memory.
- **Compatibility / recovery:** no persistent shape or public schema changes; no migration or data
  repair is necessary. The corrected status becomes available with the upgraded daemon.
- **Official skill:** existing role inspection guidance in `skills/compozy/references/agent-definitions.md`
  remains accurate; no operation or skill change is needed.
- **Docs / QA / verification:** the memory guide explains availability versus invocation;
  `MS-inspect-background-role-routing` owns the regression walk. `TestRoleStatusProjection` covers
  switch combinations, invocation distinction and scoped configuration. `TestRoleResolverIntegration`
  uses the real CLI and isolated daemon over HTTP/UDS; the PR race shard explicitly runs this suite.
  All tests, lint, builds and QA execute in GitHub CI, with no local validation claimed.

## Issue 643 — Cancel unbound Goals before session deletion

- **Native tools / CLI / HTTP / UDS:** existing session stop/removal and Goal cancellation
  keep their IDs, routes and schemas. The canonical cancellation transaction projects the persisted
  session origin when its checkpoint has no session binding; a moved binding still wins.
- **Extensibility / hooks / config:** no new hooks, configuration, permission or SDK surface.
  The existing transactional outbox and relay remain the publication owners; clear still emits
  an unbound tombstone, and catalog-origin cancellation emits no session projection.
- **Workspace / profile isolation:** origin lookup and outbox validation keep the existing Run,
  workspace and session checks. The daemon retains its profile-scoped owned-Goal dispatch.
  The fallback does not create a binding, change a checkpoint's session or erase Goal audit history.
- **Compatibility / recovery:** no stored shape change or migration. After upgrading, retry the
  failed deletion through the existing UI/API. Other selected sessions already deleted stay deleted.
  Historical-generation selection is separate work; this change does not alter that query.
- **Official skill / Web / Docs:** `skills/compozy/references/loops.md` already documents cancellation
  before removal and retained Run history. No command change is needed. The existing bulk controller
  preserves individual errors and retries only failed IDs. Session deletion and bulk-action QA
  scenarios include the stopped/unbound case and distinguish automated evidence from a full manual walk.
- **Validation owner:** the store lifecycle suite covers cancellation projection and idempotency;
  the real Manager/SQLite integration covers stopped-session deletion; the existing bulk hook suite
  owns partial failure/retry and the browser suite covers active/stopped selection and preservation.
  All executable checks and rendered evidence run in GitHub CI under this issue's delivery contract.
  [PR #647](https://github.com/compozy/compozy/pull/647) owns the exact-head verification receipts,
  screenshots and dispositions of the first CodeRabbit/Greptile review findings.

## Issue 627 — Overlay model discovery and binding

- **Native tools:** existing provider model list/status/refresh/curate and session-create tools keep
  their IDs and schemas. CLI, HTTP, UDS and Extension Host consume the same corrected catalog rows.
- **Extensibility/hooks/config:** no new key, hook, SDK or permission. `runtime_provider` selects a
  registered adapter when the overlay ID has none. The overlay's command, auth mode, credential
  slots and home/environment policies remain authoritative. Settings reconciliation adds/removes
  live sources together with the durable catalog generation; no daemon restart is needed.
  Removing an overlay deletes only its derived live cache across all execution contexts in that
  transaction, so recreating it offline cannot revive the removed account observations.
- **Workspace data isolation:** account observations keep the overlay provider/source IDs and
  profile/workspace execution contexts. Command/runtime changes invalidate discovery identity.
  Session binding reads the overlay source, never the runtime family's account observations.
  Active and stopped runtime-selection admission resolve the configured runtime family while
  retaining the overlay ID for catalog membership.
- **Compatibility:** existing config, model IDs, database shapes and public DTOs remain unchanged.
  Built-in model identities are mapping hints for advertised Claude aliases only; they create no
  overlay rows and confer no account availability. Existing short curated aliases remain valid.
- **API follow-up:** provider inventory/auth and global agent creation, resolution and projection read
  the active Settings snapshot, so live additions are usable immediately. Snapshot errors propagate;
  workspace/profile loaders retain their existing ownership. No new routes or migration. See
  `docs/qa/bugs/BUG-20260912-live-provider-api-snapshot.md` and the September 12 integration report.
- **Official skill:** runtime operations now explain overlay-scoped discovery and binding.
- **Web/Docs/QA:** no Web component or layout changes; Settings and runtime selectors receive the
  shared corrected projection. Model catalog docs and `RT-model-catalog-cold-open` cover overlays.
  Owning checks: live-source and session suites, daemon reconciliation suite, and the SQLite/ACP
  subprocess catalog integration suite. Real provider authentication is not inferred from fixtures.
- **Related work:** PR #550 owns curated-merge semantics and broader picker/startability changes.
  This fix is based independently on main and changes only overlay discovery/binding plus necessary
  source lifecycle handling. Its overlapping Claude binding code must preserve overlay ownership
  when that PR is integrated. Issue #623 owns auth classification; it is excluded here.

## Issue 629 — Unicode terminal prompt redraw

- **Quote follow-up:** PTY `terminal_read` line ranges and CLI quotes now render the retained bytes
  with the existing VT emulator before selecting rows, so cursor edits do not leak into excerpts.
  Raw `tail`, pipe output, stored bytes, profile authorization, routes and DTOs keep their contracts.
  The projection respects buffer trimming and current terminal dimensions; no persistent migration.
  Existing hooks/config/extension IDs and official skill call syntax remain applicable. Web consumes
  the same corrected line projection; site quote docs and the shell-fidelity scenario record it.

- **Native tools / CLI / HTTP / UDS:** existing terminal input, stream, read, wait and quote paths
  preserve UTF-8 characters containing C1 byte values. No IDs, DTOs, routes or flags change.
- **Extensibility / hooks / config:** marker authentication and OSC/DCS security policies remain;
  scanning recognizes controls at character boundaries, including UTF-8 encoded C1 code points. No hook, SDK or config
  changes. The bug also occurs with shell integration disabled.
- **Workspace / profile isolation:** state is held by the existing per-session input/output filter.
  No database or file format changes, migrations, ownership changes or user-state loss. Existing
  sessions need the upgraded daemon/new terminal to use the corrected parser; previously discarded
  output cannot be recovered. Existing size bounds and ACK backpressure remain authoritative.
- **Official skill:** checked `skills/compozy/references/terminal.md`; existing untrusted-output,
  terminal-read and quote contracts remain accurate, with no new operation or guidance required.
- **Web / docs / QA:** browser rendering consumes corrected bytes without frontend production
  changes. The canonical terminal E2E suite owns separate zsh keystrokes, quote parity and reconnect.
  `ET-terminal-shell-config-fidelity` gains the controlled Unicode/ASCII walk; the
  [targeted report](../qa/reports/2026-09-12-terminal-unicode-prompt.md) records evidence and limits.
  Display-width tables, raw-mode visibility (#628), and ZDOTDIR behavior (#626) are outside this fix.

## Issue 616 — Supervised work recovery

- **Native tools:** existing session stop, task inspection/recovery and Loop status IDs and schemas
  stay unchanged. Only verified inactivity settlement queues a bounded linked task attempt.
  `task.run_recovered` carries `reason=supervised_silence`, stop identity and attempt counters;
  its existing `requeue` action contributes to the existing Requeued projection.
- **Extensibility/hooks/config:** no new configuration, hook family, SDK or permission. Existing
  `quiet_after`, `stop_grace` and `max_attempts` own policy. The task enqueue hook observes the
  committed successor. Zero grace remains warning-only. No general session auto-restart.
- **Workspace data isolation:** session/profile/workspace ownership and the exact task lease fence
  gate the atomic write. Success, cancellation, deletion, a pending terminal command or a new owner
  wins over stale recovery. The successor preserves worktree, participation and capability selectors;
  Loop recovery validates the node epoch and owned binding. Borrowed Goals retain their controls.
- **Compatibility:** no database shape change, migration, user-file rollback or public removal.
  The existing verified stop receipt remains until task settlement succeeds, including after restart.
  Multiple owned runs settle independently; a failed candidate does not roll back recovered work,
  and replay selects only the remaining active bindings.
  Prior lease recoveries remain charged; exhausted work is parked for attention. Committed outputs
  remain intact; external partial effects require application-specific reconciliation/idempotency.
- **Official skill:** runtime, tasks and Loop references distinguish Loop silence attention from
  configured session inactivity stop and document retry limits and side-effect boundaries.
- **Web/Docs/QA:** existing Tasks/Loop history and attention consume corrected durable state;
  no Web layout or controls change. Session health docs and `TA-action-run-liveness` are updated.
  Existing store/lifecycle suites plus the CI-only disposable ACP integration own verification.
  Local gates, builds and runtime labs are deferred under the explicit delivery instruction.

Use for changed runtime behavior, public contracts, config, or feature documentation. Record this analysis once in the owning spec/task/PR and link it from implementation slices; update only the affected entries. A small change needs only concise findings. Editorial changes with no runtime contract may state `not applicable — editorial only`.

- **Native tools:** changed `compozy__*` IDs, toolsets, descriptors, schemas/digests, risk flags, capability gates, diagnostics, and CLI/API fallbacks.
- **Extensibility and hooks:** extensions, hooks, skills/capabilities, resources, registries, bridge SDKs, MCP sidecars, and config lifecycle. Config changes co-ship defaults, loader/overlay behavior, validation, docs, and compatibility under SD-013.
- **Workspace data isolation:** classify changed data as global/workspace/session/agent-scoped. Follow `workspace_id` through affected CLI/HTTP/UDS/core/store/web/cache/SSE/event paths and verify the owning boundary prevents cross-workspace leakage.
- **Official CompozyOS skill:** update `skills/compozy/` when public behavior, tools, CLI paths, hooks, capabilities, resources, or memory/network/task semantics change.
- **Web/Docs impact:** name affected `web/` routes/components/hooks and `packages/site` docs, plus their verification owner. Backend changes carry this analysis with the feature.

For an unaffected entry, name the checked surfaces and why the change cannot affect them. Do not create separate artifacts or re-audit unchanged surfaces for every checkpoint. Breaking changes also name delete targets and the user-state/public/internal compatibility regime; apply SD-013 before deletion.

## Session continue and fork — derived sessions, lineage kind, `handoff`

Owning spec: `.compozy/tasks/session-continue-fork/_spec.md` (Part II §Impact Analysis lists delete targets and regimes; ADR-001…008 record the decisions; exploration in `.compozy/tasks/session-handoff/analysis/summary.md`, decisions D1–D9 in `../session-handoff/DECISIONS.md`; peer review round 1 incorporated 2026-09-11). Implementation slices link here and update only affected entries. Program order (D8): `fallback-account` ships first and owns route/account resolution, the accepted-binding commit, and resume affinity; this spec consumes that contract as a hard prerequisite.

- **Native tools:** new `compozy__session_continue` and `compozy__session_fork` in the sessions toolset (risk `mutating`, same permission gate as `compozy__session_create`); `compozy__session_create|rewind|describe` keep their IDs and schemas; session read payloads gain `lineage.kind`, `lineage.origin_message_id`, `lineage.origin_agent_name`, `derivation` (`kind`, `source_session_id`, `seed`, `native_state`, `native_fork_error`, `first_prompt`), and `runtime.acp_caps.supports_fork_session|supports_resume_session` (additive); the compact status read (`GET …/sessions/{id}/status`, `compozy session status`) gains optional `lineage` and `derivation` for continued/forked sessions so the CLI prints its `Origin`/`Derivation` lines (task_05). Tool catalog and digests regenerate.
- **Extensibility and hooks:** no hook, manifest, skill/capability, Host API, bridge SDK, or MCP sidecar change; hooks keep dispatching at their call sites (post-create for the child after its commit); hook payloads that embed lineage gain the optional fields only. ACP: `initialize.agentCapabilities.sessionCapabilities.fork|resume` captured; unstable `session/fork` called only on an idle, bound source that advertises it, under the source's exclusive prompt slot; every ACP notification and callback is routed by session id (bound / fork sink / foreign-dropped) so clone traffic never reaches the source (ADR-003). Failure vocabulary: `provider_error.next_action` gains `handoff` (additive enum value; decorated by the session owner from the typed session type; older clients render it as their neutral step). Config: new `[session.derive] max_replay_bytes` (default 131072, min 4096, hard bound) and `max_message_bytes` (default 16384, 1024…max_replay_bytes), workspace overlay; no other key changes. Event: new `session.derived` written to the daemon event ledger for the child (`compozy logs --session <child> --type session.derived`), emitted right after the committed creation transition. Derive response (task_03): `derived.child_session_id` is always set and `session` is omitted when the recorded child was deleted (`child_deleted: true`).
- **Workspace data isolation:** the child session belongs to the source's workspace/worktree and profile; the derive routes use the workspace route guard (a source in another workspace is 404). Global `sessions` gains `lineage_kind`, `origin_message_id`, `origin_agent_name` (migration `00122` — the spec text says `00110`, but `00110`–`00121` shipped first — lossless backfill from `session_type`/`spawn_role`/`parent_session_id`); per-session `meta.json` documents written before the feature are upgraded at the read boundary by the same rule (regime 1, no rewrite on read). New global side table `session_derivations` keyed `(workspace_id, idempotency_key)` with an immutable outcome; rows are tombstoned (`child_deleted_at`) by the session delete path, never removed. The carried context is one immutable payload in the child's own meta (`imported_context`), taken from one read-only snapshot of the source and never written to the source; attachment bytes are not copied. The optional first message is admitted through the existing `session_prompt_admissions` (key `<derive key>:first`). Nothing crosses workspaces or profiles.
- **Official CompozyOS skill:** `skills/compozy/references/runtime-operations.md` §sessions documents `session continue|fork`, `derive/preview` (`native_fork_possible`, `cut.turn_id`), `lineage.kind`, `derivation`, retry semantics (`replayed`, `child_deleted`), `handoff`, and the two tools.
- **Web/Docs:** `web/src/systems/session/components/session-row-actions.tsx` and `hooks/use-session-topbar-slot.tsx` (two menu items), `components/session-continue-dialog.tsx` / `session-fork-dialog.tsx` / `session-fork-message-action.tsx` / `session-origin-pill.tsx` / `session-continue-divider.tsx` (new), `components/session-status-line.tsx` (pill), `components/session-inspector-origin-section.tsx` (new — Origin + Seed rows in the Context sidebar, since the ledger meta panel was removed by #635; task_04), `components/runtime-activity-notice.tsx` + `lib/provider-error.ts` (`handoff`), `web/src/components/assistant-ui/message-actions.tsx` (fork action), `web/src/systems/os/apps/session/session-window-content.tsx` ("Restart in a new session", `lineage_kind: recovery`). `packages/site`: `sessions/lifecycle.mdx` (new section incl. durable carried context, native bootstrap states, retry semantics), `sessions/resume.mdx` (cross-link), `agents/providers.mdx` (`handoff`), `cli/session/continue.mdx` + `fork.mdx` + `new.mdx` (`--lineage-kind`) + `status.mdx`, `api/sessions.mdx` (three operations, additive fields), `configuration/config-toml.mdx` (`[session.derive]`), `sessions/events.mdx` (`session.derived`). `COPY.md` + `docs/_memory/glossary.md`: `fork` = conversation fork (this feature); recovery button renamed; `handoff` stays a Network term. Verification owners: `_tests.md` (UT/IT/E2E), `eng-ui-screenshot` bundles for `docs/design/opendesign/session-continue-fork/`, QA scenarios `RT-conversation-rewind` (rewind on provenance/derived children; carried context kept; "Fork from here" beside Rewind), `ET-web-session-sidebar-threads`, and `ET-web-sessions-catalog-modal` (row-menu Continue/Fork; task_06) updated and reset to `untested`; new `ET-web-session-continue`, `ET-web-session-fork-from-here`, `ET-cli-session-continue`, `RT-session-derive-native-fork`, `RT-session-derive-retry`, `RT-provider-error-handoff`, `RT-session-lineage-upgrade` (pre-feature home; task_07 plan `docs/qa/reports/2026-09-28-session-continue-fork-plan.md`).
- **Compatibility:** SD-013 regime 1 for the `sessions` migration and the `meta.json` read-boundary upgrade (both lossless); regime 2 additive for routes, CLI verbs, tools, DTO fields, config keys, event, and the `handoff` value; the rewind rule relaxation (`--parent` children become rewindable) is additive public behavior; the label "Fork into a new session" → "Restart in a new session" is a copy change with its QA scenario; `conversationHasParentLineage`, the `Status`-based parent lookup in `validateCreateLineageReferences`, and the id-agnostic `handleSessionUpdate` path are internal hard-cuts with no shim.

## Fallback account — route `command`, agent `fallback_chain`, `use_fallback`

Owning spec: `.compozy/tasks/fallback-account/_spec.md` (Part II §Impact Analysis; ADR-001…005 record the decisions; exploration in `.compozy/tasks/session-handoff/analysis/`, 2026-09-11; issue #617; peer review round 1 incorporated 2026-09-11). Implementation slices link here and update only affected entries. D8 sequences this spec before `session-continue-fork`, which consumes the route `command` and owns the post-acceptance `handoff` offer; this spec solves refusals **before** ACP acceptance only.

- **Public projections:** `RoleFallbackStatus.command_fingerprint` and `AgentPayload.fallback_chain[].command_fingerprint` (additive, `sha256:` over the resolved route command, present iff `command` is set) — consumed by `session-continue-fork` for its Route label.
- **Native tools:** `compozy__agent_create` gains an optional `fallback_chain` argument (array of `{provider, model, reasoning_effort?, speed?, acp_options?, command?}`); descriptor schema/digest regenerate; no ID, toolset, risk flag, or capability gate changes. `compozy__session_create` unchanged (no chain on create; sessions it creates run the agent chain as session-owned launches). Agents observe attempts through `compozy logs --type session.fallback.used|role.fallback.used` over UDS or `GET /api/logs`; the row for an attempt exists before that attempt starts and survives later cleanup.
- **Extensibility and hooks:** no hook, manifest, skill/capability, Host API, bridge SDK, or MCP sidecar change; the two events are observation surfaces, hooks keep dispatching at their call sites. Config: `roles.<role>.fallback_chain[].command` (string, default empty) and agent frontmatter `fallback_chain` (array, default empty), validated by the provider command parser only — **no route-count or command-length limit, so every previously valid `config.toml`/`AGENT.md` keeps loading**; values forwarded literally (no `~` expansion); overlays keep whole-chain replace; SD-013 regime 2 ladder (a): additive. Precedence: explicit route `command` wins on any provider; otherwise the existing provider-aware rule (agent command only on the agent's provider). Failure vocabulary gains `use_fallback` (pre-acceptance only; additive enum value). Events: `role.fallback.used` payload gains `provider_command_fingerprint`; new session-scoped `session.fallback.used` on the daemon ledger. Internal hard-cuts (regime 3, one change): `acp.AcceptedStartError` as the single acceptance fact through driver, session, role, and transient consumers; `ChainOwner` + `Command` on `CreateOpts`/`SpawnOpts`/`TransientModelCall` (one chain owner per launch; role-owned launches never run the agent chain); attempt-aware transcript marker input. The memory-controller chain is live through the write-controller tiebreaker unless `memory.controller.mode = "rules"`.
- **Workspace data isolation:** no new tables. Per-session `meta.json` gains `accepted_route` (`{attempt, provider, model, auth_mode, home_policy, command_fingerprint}`, opaque provenance, session-scoped, committed with `acp_session_id` and replaced on every accepted binding). Resume loads a native ACP id only on a route matching that record; otherwise the id is cleared and context replay runs (reason `accepted_route_missing`). Route commands resolve per workspace config and profile like agent/provider commands today; spawned children inherit a creator command only when neither the attempt nor the agent supplied one and the creator's route is compatible (`compatibleSpawnProviderRoute`). Raw commands never enter the ledger, logs, markers, notifications, or crash bundles (fingerprint only); each refused attempt keeps one `provider_failure` marker attributed to the refused route.
- **Official CompozyOS skill:** `skills/compozy/references/configuration.md` (fallback routes with `command`, no limits, literal values), `agent-definitions.md` (`fallback_chain`, `--fallback-route` with `command` last), `runtime-operations.md` (`use_fallback` in the `next_action` list; pre-acceptance advance vs. keep-available after acceptance until `session-continue-fork`; the two events; role-owned vs session-owned chains).
- **Web/Docs:** `web/src/systems/settings/components/role-fallback-editor.tsx` (Account command field), `web/src/systems/settings/lib/roles-config.ts` + `types.ts` (command on the route value), `web/src/systems/session/lib/provider-error.ts` + `components/runtime-activity-notice.tsx` (`use_fallback` copy). `packages/site`: `configuration/config-toml.mdx` (fallback table + example with absolute paths), `agents/definitions.mdx` (frontmatter table + example), `agents/providers.mdx` (recovery section: before vs after acceptance), `cli/roles/show.mdx`, generated `cli/agent/*` docs. Verification owners: `_tests.md` (UT/IT/E2E), QA scenarios `MS-background-role-fallback` (extended: route `command`, accepted-with-error fence) and new `RT-session-fallback-chain` (work-session advance, exhaustion, no reroute after acceptance, resume affinity) and `MS-settings-role-fallback-command` (settings field), reset to `untested`.

## Session context — composer meter, Context sidebar, usage contract

PR #635 CI follow-up: terminal input waits for an in-flight authenticated marker admission before
checking the journal audit state, including inputs queued behind another submission. This preserves
the existing fail-closed contract without changing native tool IDs, HTTP/UDS/CLI schemas, hooks,
configuration, stored data, workspace isolation, Web layout, or official skill/site instructions.
`ET-terminal-journal-fail-closed` and the existing terminal/API integration suites own verification.

Owning spec: `.compozy/tasks/session-context/_spec.md` (Part II §Impact Analysis lists delete targets and regimes; ADR-001…007 record the decisions; exploration in `analysis/summary.md`; peer review rounds 1 and 2 incorporated 2026-09-11, `qa/peer-review-incorporation-round{1,2}.md`). Implementation slices link here and update only affected entries.

- **Native tools:** no `compozy__*` tool added, renamed, or changed; `compozy__session_describe|events|history` keep their IDs, schemas, and digests (`session_events` now also lists `prompt_delivery` events through the existing passthrough). Agents read context through `compozy session usage -o json [--turns]` over UDS or `GET …/usage` / `GET …/usage/turns`.
- **Extensibility and hooks:** no hook, manifest, skill/capability, Host API, bridge SDK, or MCP sidecar change; `prompt.post_assemble` keeps its contract (a replaced startup prompt is measured as one opaque `system_prompt` span). New public session ledger event type `prompt_delivery` whose canonical content carries a typed `delivery` field (`turn_id`, `sent_at`, `estimate`, `spans[]` incl. `startup_dedup`), recorded after the transport confirmed a prompt; new named session-stream event `session_usage_changed` (`{sequence, turn_id, kind}`) for `usage` / `done` / `prompt_delivery` ledger events beyond the cursor (push and poll paths). ACP decoder: prompt-response cache counters read as `cachedReadTokens`/`cachedWriteTokens` (schema names); the former `cacheReadTokens`/`cacheWriteTokens` spelling stays accepted in v0.4.0 and v0.5.0 with a once-per-session deprecation warning naming the replacement and is deleted in v0.6.0 (boundary alias only); `usage_update._meta` decoded tolerantly (objects only), passed through `redact.ClaimTokensJSON` (keys named `claim_token` removed at any depth, token-shaped values replaced), kept on the recorded usage event content and forwarded as `meta` on live/prompt/transcript usage payloads (additive), never persisted into columns or counters; `used < 0`, `size ≤ 0`, negative counters dropped at the boundary with one warning per session. Config: no new key; `[session.compaction] enabled|pressure_threshold` populate `context.pressure_threshold` only when the current report carries an agent-reported size.
- **Workspace data isolation:** globaldb `token_stats` gains nullable `cache_read_tokens` / `cache_write_tokens` by Goose migration (accumulated per session/agent on done turns like the other counters; historical rows read NULL → absent); no session-DB schema change (the delivery manifest is a ledger event archived and wiped with the session ledger; usage payloads gain a wire-only `sequence`); `context` is derived per session from that session's ledger (observations, deliveries, compactions), projection, and effective model; the catalog window lookup is keyed by the session's provider/model; nothing crosses workspaces or sessions.
- **Official CompozyOS skill:** `skills/compozy/references/runtime-operations.md` §session usage documents cache totals, `context` (`state` incl. `unavailable`, `used`, `size`, `size_source`, `stale`, `sequence`, `pressure_threshold` eligibility, `injected` rows), `--turns` (union rows ordered by sequence, compaction markers with `span_archived` — a fact, never a completion claim), the `prompt_delivery` event, and the `session_usage_changed` stream event.
- **Web/Docs:** `web/src/components/assistant-ui/session-composer-action-row.tsx` (new context control), `web/src/systems/session/components/session-inspector*.tsx` (tab-less Context sidebar; Memory/Files/Vault sections deleted — Vault stays at `/vault`, file audit stays in the transcript roll-up, the ledger stays on `getMemorySessionLedger`), `web/src/systems/session/hooks/use-session-context.ts` + `use-session-usage-turns` (new), `hooks/session-stream-source.ts` + `hooks/session-live-tail-runtime.ts` (named `session_usage_changed` listener and invalidation), `web/src/systems/os/apps/session/use-session-window-controller.tsx` (usage query ungated; ledger/vault wiring removed). `packages/site`: `cli/session/usage.mdx` (cache lines, Context block, `--turns`), `api/sessions.mdx` (`context`, `getSessionUsageTurns`), `sessions/events.mdx` (`prompt_delivery`). Verification owners: `_tests.md` (UT/IT/E2E), `eng-ui-screenshot` bundles for `docs/design/opendesign/session-context/`, QA scenarios `RT-052`, `RT-session-cost-provenance`, `RT-024`, `ET-web-session-inspector-toggle` updated and reset to `untested`; new `ET-web-session-context-meter`, `ET-web-session-context-sidebar`, `ET-cli-session-usage-context`, `RT-acp-usage-cache-meta`.

PR #635 review follow-up: usage SSE keeps its own replay watermark and reads ordered ledger events.
Web teardown flushes pending aggregate and turn invalidations; an unavailable context snapshot no
longer hides newer token/cache totals. The window owns activity subscriptions and passes presentation
data into the Context panel. CLI TOON retains report timestamps, delivered rows, and separate raw
turn/usage/delivery/span/compaction arrays. HTTP/UDS schemas, native tool IDs, hook/config contracts,
and persisted workspace isolation are unchanged. The official runtime-operations skill and the
owning CLI/context-sidebar QA scenarios document these corrections.
The final review extends the terminal marker lock through journal reservation, preserving output
progress outside PTY writes. Text-only session errors now remain visible with their original detail;
empty errors and attributed stops retain their existing filtering. This changes Web presentation
only, with no new event fields, native tools, hook/config behavior, persistence, or skill contract.
Predicate coverage follows its library owner; the transcript-grammar scenario records the change.

## Marketplace catalog — one kind, plugin marketplaces as sources

PR636 CI repair: inventory OpenAPI now declares the existing HTTP/UDS workspace/profile selectors; generated clients, Web request/cache/hook ownership, CLI/site guidance and the official skill agree. Workspace-installed kit resources and skipped diagnostics remain visible instead of suppressing the section. Extension detail reads consume resource-qualified observed MCP health and passive auth state; real Settings probes publish observations without making extension reads launch processes. Dev candidates retain local-path provenance; published workspace installations read package network consent, while dev overlays retain their own consent. No migration, config, hook, extension SDK or credential-format change is introduced. Existing runtime/native/E2E and inventory/cache suites own verification; the current head still requires final gate and CI.

Final review refresh correction: the canonical HTTP/UDS/CLI/native catalog envelope gains optional `refreshing`, owned by the daemon flight lifecycle and independent of stale/error aggregation. Generated OpenAPI/Web types and API docs co-ship; Web follows pending work across mixed healthy/failed sources. No config, hooks, SDK extension contract, stored state, scope or secret changes. The existing service HTTP/SQLite integration and Web query suites own completion/backoff checks.

Task03 input recovery: the validated candidate manifest supplies `input_definitions` with missing IDs in `extension_inputs_required`. HTTP/UDS and native tools share acquisition error mapping; native partial updates retain `operation_error` with completed results. Generated OpenAPI/Web types, Web error adapters and the install guide co-ship. Clients retry the same scoped update; no second preview, source reconstruction, compatibility decoder, config change or persistence migration. Only absent declarations are exposed, never stored values or secret refs. Final input-dialog journeys remain with tasks09/10.


Owning spec: `.compozy/tasks/marketplace-catalog/_spec.md`; Pedro's explicit 2026-09-12 Marketplace-only hard-cut authorization is recorded in ADR-005/007. This amendment supersedes the previous one-release translations, dual feeds and v0.6.0 removal plan. It is an approved implementation contract, not a claim that branch cleanup is finished. `hardcut-removal-plan.md` records observed code and owning tasks.

- **Preserved boundary:** existing extension packages, IDs, versions, artifact bytes/digests, manifests, supported acquisition/update refs, lifecycle APIs, installed records, enablement, provenance and credentials. Manual MCP definitions/auth and installed local/ClawHub-origin skills continue loading. Pedro explicitly authorized disabling MCP declarations embedded in installed ClawHub/SourceMarketplace skills on 2026-09-13; their files and provenance remain. Final extension removal retains baseline instance-binding/exclusive-secret cleanup with shared/manual protection and rollback. User-state migrations remain lossless; only derived old-kind projection rows have ADR-001 deletion approval.
- **Native/CLI/API:** one Marketplace catalog/source contract. Remove old kind/grouped-search/MCP-install/remote-skills acquisition routes on HTTP and UDS, old CLI flags/arity/verbs and native kind arguments. Regenerate schemas/digests/OpenAPI/help. Preserve current extension and manual Settings operations; no translation or success stub. Installed-skill tools stay local.
- **Extensibility/config:** keep real input validation/readiness/rollback, manifest auth, digest consent, owner-qualified tokens/DCR/vault, scope isolation and plugin grammar adapters. Remove requested install runtime_name, manual-MCP-vault import and owner-less extension management aliases added for the old installer. Automatic sticky runtime names and internal runtime lookup remain. Remove obsolete Marketplace config consumers; the config owner archives removed values once without changing unrelated settings. No compat package or shim telemetry.
- **Feeds/Web/Docs:** only v3/extensions.json and v3/marketplaces.json; no root v2 publication, semantic adapter or reader fallback. Preserve existing extension distribution. Remove Web kind redirects/tab adapter; Browse/Installed/detail remain. Site uses one schema and current docs; release notes list removed Marketplace surfaces. Official skill updates follow the same contract. Historical design boards/review reports do not override the amended spec.
- **Workspace/data:** retain source/ref-qualified joins, scoped installation/input/override ownership, migration integrity, manual-owner backfill and isolation across profiles/workspaces. These are new-product safety requirements, not dispensable compatibility debt.
- **Evidence/delivery:** current UI checkpoint 220a59082 includes complete snapshot reads, cancellation-before-invalidation, consent, batch pending exclusion and truthful errors; its redirect contract is now superseded. Tasks01/02/05 own hard-cut removal; task05 no longer depends on task04 old-installer parity. Tasks09/10 own final QA/visual/state-preservation walks; make/heavy gates and review remain final-only under session instructions. No task is completed by this documentation amendment.

Task05 core hard-cut checkpoint (2026-09-13): HTTP/UDS registrations and core grouped/kind handlers, remote skill services/packages, generic MCP/skill detail DTOs and slug/name fallback joins are removed. Canonical extension joins use source/ref identity; exact installed detail uses installed_name only. Refresh has no kind selector and returns sources[]; CLI, Web, OpenAPI and generated site API co-ship. The daemon registers only the extension feed. Existing lifecycle suites now exercise extensions, and real local v3 feed/package HTTP/UDS/CLI parity passes. Config archival and remaining domain Kind/Store/decoder removal are still task05 work; task02 owns publisher/site-guide cleanup. Final QA remains09/10.

Task05 decoder checkpoint (2026-09-13): runtime decoding and projection now accept only the extension v3 schema. Retired MCP/skill launch parsers are deleted; the shared input grammar remains. File and HTTP source roots both address v3/extensions.json, with no root fallback; catalog validation also requires v3/marketplaces.json. Existing extension entries/package bytes are untouched. Focused source and real HTTP/SQLite failure-preservation suites pass. Remaining Kind service/store signatures are the next task05 cut. The copied testdata/v2decoder still has a production publisher import and remains a mandatory task02 deletion with its v2 publication paths, not a supported runtime decoder.

Round-3 incorporation: task01 → task05 → task02 → task03 → task04 is now explicit. Task05 owns all retired Kind/source/DTO/CLI/tool paths, including hand-written --runtime-name/schema strings and public core/daemon owner-less diagnostics; preserve discovered-resource execution. Task02 owns v3 publisher/site/fixtures after that cleanup. The actual schema is 00110 projection/provenance/inputs/overrides (task01), 00111 secret-binding identity/active state (task03), 00112 owner keys and 00113 installation attachments (task04). IT-016 owns the complete v109 upgrade; IT-021 owns attachment update/detach/rollback. Typed input/MCP persistence boundaries and digest-pinned pre-install inspection are retained with explicit owners. Canonical listing slugs are derived while existing feed acquisition refs and installed update provenance stay intact. Baseline CLI bare-ref selection is preserved; only its branch-added duplicate preflight loop is consolidated. Stored retired Marketplace locations keep their layout and render normal not-found with Back, without a redirect/hydration alias.

Task05 first implementation slice: install/preview reject the removed runtime_name field, CLI and native schemas no longer advertise it, and automatic allocation/rollback remains. Inputs reject manual MCP vault imports without altering stored credentials. Settings GET/auth and diagnostic lookup require an extension owner; manual defaults and discovered ResourceID execution remain. Focused HTTP/UDS Settings, CLI, daemon, secret isolation and real SQLite publication evidence is in marketplace-catalog/memory/task_05.md. Remaining Kind/source/config/acquisition removals are pending; final QA remains09/10.

Concrete documentation owners: task05 rewrites RELEASE_NOTES.md's pending translation/runtime-name promises and skills/compozy/references/tools-and-skills.md; task02 rewrites catalog/README.md and removes packages/site/content/docs/skills/marketplace.mdx. These are pending implementation co-ship targets, not claims that those runtime surfaces have already been removed. The incorporation record names all thirteen findings and the corrected baseline attribution for B-035.

PR #624 review follow-up: Marketplace mutation settlement cancels in-flight reads before canonical invalidation, so an initial search started before installation cannot suppress the authoritative installed-state reread. Server filters, workspace query keys, pagination envelopes and installed counts retain their owners. No native tool, CLI/HTTP/UDS schema, hook, extension, configuration or persisted-data change is needed; the official skill and site install instructions remain valid. ET-009 and the existing Marketplace acquisition E2E own this Web cache behavior. Evidence is recorded in `docs/qa/reports/2026-09-10-qa-execution-unblock/pr-review-resolution.md`.

## Issue 595 — Goal lifecycle and attention

Owning delivery: [PR #601](https://github.com/compozy/compozy/pull/601). Detailed regression and runtime evidence: [focused QA report](../qa/reports/2026-09-10-issue-595-goal-lifecycle.md).

- **Native tools:** Existing Goal control/read, session stop/removal, and Loop cancellation surfaces keep their IDs, schemas, and authorization. Run terminal state and quarantine govern Goal status. Stopping a session cancels its session-origin Goals; failed cancellation remains retryable in the existing stop settlement receipt.
- **Extensibility and hooks:** No hook, SDK, configuration, or registry shape changes. Cancellation uses the existing aggregate and durable cleanup outbox. Catalog Loop lineage and window dismissal retain their semantics.
- **Workspace data isolation:** Binding adoption validates workspace, task, control, phase, session, handle, and epoch. Session Goal cancellation reads immutable profile/workspace scope. Existing receipts preserve session/runtime identity across restart. No schema migration or historical record deletion.
- **Official CompozyOS skill:** `skills/compozy/references/loops.md` documents cancellation, orphan recovery, context ownership, and bounded supervision freshness.
- **Web/Docs:** Session badges, Goal strip, Tasks, and Loop detail consume corrected backend projections; no client-side badge clearing. The Goals guide and GL/LP/RT QA slices accompany the change. Canonical lifecycle suites and focused CLI/API/Web runtime walks own validation; remaining delivery gates run in CI.

## Merged PRs 596, 597, 599, 600, and 601

The [main-branch remediation report](../qa/reports/2026-09-10-merged-pr-ci-review-remediation.md)
owns the follow-up audit: captured terminal creation scope, stale-navigation
rejection, explicit title-disclosure action names, public session imports, and
review/CI disposition. Existing native, persisted, configuration, and official
skill contracts remain unchanged.

## Issue 602 — Embedded private endpoint verification

- **Native tools:** Gateway status/audit, CLI and HTTP/UDS keep their IDs, DTOs and authorization. Existing provider causes gain safe failure classification; only a core-verified route becomes advertised.
- **Extensibility and hooks:** The connectivity endpoint wire contract adds optional `verification_address` for a bounded loopback TCP relay. Go/TypeScript SDKs co-ship through codegen. Omission retains existing behavior; public proof rejects the field. No config, hook or manifest permission changes.
- **Workspace data isolation:** Provider transports remain global gateway runtime resources, owned per tier and torn down before the node closes. No persisted schema or data migration. Public addresses exclude the relay; endpoint identity comparisons include it.
- **Official CompozyOS skill:** Runtime Gateway guidance explains embedded private proof and safe diagnostic classes.
- **Web/Docs:** Existing Gateway views consume provider causes without new UI state. Tailscale and extension-authoring guides describe transport, proof and recovery. `RT-connectivity-provider-route` owns the affected scenario. TLS, nonce, redirects, tier binding and public outbound policy retain their owning gateway suites; provider tests cover relay lifecycle.

## Issue 603 — Effective Dream health reporting

Owning evidence: [focused QA report](../qa/reports/2026-09-10-issue-603-dream-health.md).

- **Native tools:** `compozy__memory_health` reports the same scoped Dream role state as CLI/HTTP/UDS health and role diagnostics. Existing IDs, descriptors, schemas, authorization, and error fields are retained.
- **Extensibility/hooks/config:** No new keys, hooks, SDK behavior, or background work. Role configuration and provenance stay owned by the existing resolver; Dream execution eligibility is unchanged.
- **Workspace data isolation:** Health passes its selected workspace and context to role status resolution. Unscoped API/Settings reads use the global role rather than aggregating unrelated workspaces. Memory catalog/profile ownership is unchanged; no persistence or migration changes.
- **Official skill:** `skills/compozy/references/memory.md` explains both opt-ins and diagnostic-only reads.
- **Web/Docs:** Memory health/Settings consumers receive corrected existing fields. No rendering or interaction change. The Memory System guide and MS-011 describe the truth table and same-scope comparison.
- **Compatibility:** Public wire shapes and user state are unchanged; this corrects a boolean projection with no deprecation or migration.

Issue #603 delivery also pins the site preview install command to the repository's Bun 1.4.0 with `--frozen-lockfile`: the preview image previously ignored the newer lockfile and installed unverified dependency versions. This affects dependency installation only; no runtime, wire, configuration, or user-data contract changes.

## Issue 605 — Mixed reasoning and tool work groups

- **Native tools:** No IDs, schemas, descriptors, CLI, HTTP or UDS changes. The Web projects existing reasoning and tool parts into one ordered work segment.
- **Extensibility and hooks:** Tool registration, MCP, extensions, hooks, bridge progress and config remain unchanged. Deliberate terminal tools retain their separate interactive rows.
- **Workspace data isolation:** Group anchors and disclosure state remain local to each message's timeline store. Persisted transcript, session/workspace keys and SSE contracts are unchanged; no migration or recovery action is needed.
- **Official CompozyOS skill:** No update required: public agent operations and protocol semantics are unchanged.
- **Web/Docs:** Timeline projection, work entries, group identity/equality, turn folds, and find reveal consume the widened internal entry union. The virtualizer already estimates work from entry count and measures actual expanded DOM. RT-048 and RT-055 own the updated behavior; canonical projection, thread/navigation and scroll suites plus rendered QA verify it. Public site documentation has no changed API or operational instructions.

## Issue 606 — Durable notification acknowledgement

- **Native tools:** no native IDs, tool descriptors or CLI verbs change. Additive operator HTTP/UDS
  `GET /notifications/attention` and `POST /notifications/attention/acknowledge` routes expose the
  notification read/acknowledgement contract. Existing task decisions, task triage, presence and
  session attention-summary surfaces keep their meanings.
- **Extensibility and hooks:** no hook, bridge preset, delivery cursor, SDK or configuration changes.
  Acknowledgement does not emit source completion or approval events.
- **Workspace data isolation:** exact occurrence receipts belong to a profile and actor. Home
  snapshots bind workspace/global scope plus profile lens; bell snapshots contain all workspaces and
  source profiles, with receipts belonging to the selected destination profile. Bulk writes only
  accept IDs captured in that snapshot, commit atomically and are idempotent. New occurrences race
  safely outside old snapshots. Task inbox triage filters the task candidates; raw escalations keep
  their existing lifecycle semantics.
- **Compatibility:** migration 109 adds receipt and snapshot tables without rewriting source data.
  Snapshots expire after 24 hours; receipts persist. Old databases migrate through the canonical
  schema generator. New overview fields are additive; the Home attention count now means unread
  occurrences. Existing runtime/session/task status and decision APIs are unchanged.
- **Official CompozyOS skill:** the native-tools reference documents the operator-only API, exact
  snapshot acknowledgement and separation from source actions.
- **Web/Docs:** bell, title count and Home use server receipts, show mutation errors, and invalidate
  both corresponding caches after settlement. Individual controls do not activate their row.
  Notification preset docs distinguish inbox acknowledgement from delivery configuration. Updated
  bell/Home/title QA scenarios record the new contract. SQLite, overview and existing API/component/
  browser suites own coverage; broad local gates and rendered labs are deferred to CI by explicit
  user instruction for this delivery.

## PRs 607–611 — Main integration remediation

The [integration report](../qa/reports/2026-09-10-pr-607-611-integration.md) records all five guarded squash results, first-round review dispositions, unpublished notification-worktree fixes and CI regressions. Approval receipts follow meaningful approval transitions; profile deletion removes owned receipts and snapshots. Continuous prose retains search indices, and window opening uses the same snapshot revision for identity lookup and command admission. Public wire/config/native-tool shapes and underlying source-state actions remain unchanged. Existing profile, observer, API, transcript and window-manager suites own verification, with delivery gates and rendered journeys in CI under the operator's explicit override.

## Issue 615 — Hide internal Goal queue rows

- **Native tools and CLI:** `compozy__session_inputs_list`, `compozy__session_inputs_clear`, and `session input list|clear` share the store's operator population with HTTP/UDS. `compozy__session_input_cancel` uses the protected remove path; `compozy__session_input_replace|promote` retain their ownership checks. Goal-owned rows are omitted from queue lists and `queue.entries`; direct remove rejects Goal IDs. Existing replace/promote ownership restrictions remain. Goal controls and dispatcher selection retain their own paths.
- **Extensibility/hooks/config:** Extension `sessions/inputs/list` receives the same filtered rows; mutation protections are shared. No DTO, tool ID, hook, config, or SDK shape changes.
- **Workspace data isolation:** The query remains session-scoped behind existing workspace authorization. Clear atomically cancels and traces only public queued inputs; dispatching rows and current-generation queued Goals carry forward to the new input generation so Goals remain eligible. Stale queued Goals are not revived. Goal fencing/terminal state is untouched; no schema migration or user-state loss. Attachment retention uses the same list; Goal prompts carry no attachments.
- **Official CompozyOS skill:** Runtime operations and extension-authoring references describe the internal Goal exclusion and dedicated lifecycle controls.
- **Web/Docs/compatibility:** Generic owner attribution remains for other actors; Goal-owned strip fixtures become agent-owned. This restores the pre-beta.23 public queue contract after #557 removed the owner filter, without a DTO change or compatibility shim. RT-019 owns the focused clear/list/dispatch QA; RT-059 receives the queue-strip expectation.

## Issue 613 — Stopped-session queue reads and deletion recovery

- **Native tools / public surfaces:** HTTP and UDS `GET .../sessions/:id/prompt/queue` now read persisted stopped sessions using the normal session identity lookup. No route, DTO, native tool ID, schema, CLI flag, or mutation authorization changes. Missing sessions and storage failures retain their errors.
- **Extensibility / hooks / config:** no hooks, extension contracts, provider configuration, or runtime startup behavior changes. Reading a queue does not bind or resume a provider.
- **Workspace / profile isolation:** route/profile guards and persisted session owner resolution remain authoritative; Web query keys retain workspace and session identity. Deletion cancels the whole session detail query prefix, suppresses queue observers while pending, removes it after success, and invalidates it after failure because stopping can precede rollback.
- **Compatibility / recovery:** additive read behavior; no migrations or data shape changes. Deletion now retries a pending stop receipt through the existing stop lifecycle instead of permanently rejecting each retry after the dependency recovers. Still-failing settlement preserves its error, stopped history and attachments. Existing pre-commit rollback and durable post-commit tombstone reconciliation remain intact. Failed deletion is logged with its session identity and underlying error; Web displays the returned error instead of discarding it.
- **Official skill / Web / docs:** runtime operations reference documents stopped queue reads and safe retry. Session controls and runtime observers use lifecycle-aware queue polling and stop interval retries for terminal responses, including older daemons returning `session_not_promptable`. Backend failures remain visible. QA owners: RT-014 and RT-020; existing session manager, query, mutation, route-control, daemon Goal E2E, and browser session-hardening suites.
- **Evidence boundary:** the reported host DELETE 500 lacks a response body and was not replayed on user data. Read-only status/history/Loop inspection does not establish its cause. Source tracing identified a reproducible recovery trap: `stageSessionDelete` rejected pending stop settlement without retrying it. Existing stop tests demonstrate the `ErrRecoveryPersistence` path; the deletion suite now exercises failure and retry with and without manager restart. CI owns disposable stopped-session/Goal deletion and rendered browser evidence. Local gates/builds/broad tests/labs are explicitly deferred by the user; scoped formatting and diff inspection precede commit. The issue is incomplete until the deletion failure is reproduced or the exact external reproduction limitation is documented with CI results.

## Session list bulk actions

- **Native tools:** None added or changed. Bulk actions are Web client fan-out over existing per-session stop, archive, unarchive, and delete operations; tool IDs, HTTP/UDS routes, and DTOs remain unchanged.
- **Extensibility/hooks:** No hook, extension, bridge, or configuration changes. Each mutation retains its existing cache and lifecycle behavior.
- **Workspace data isolation:** Selection is transient and local to each list instance. Every mutation reuses the host's workspace-scoped per-session routes. Selection is pruned on every catalog update and cleared on scope/Archived changes; all-workspaces groups offer no selection because row actions are unavailable there. No persisted data or migration changes.
- **Official skill:** Checked `skills/compozy/references/runtime-operations.md` and session delete/archive references. They document CLI/API lifecycle operations, not selection in the Web sessions list, so no bulk note or contract change is required.
- **Web/Docs:** The shared list, row, selection bar, lifecycle hook, and all existing delete-dialog hosts support selection and sequential batches. The Checkbox primitive renders its existing indeterminate state. `ET-web-session-list-bulk-actions` owns new QA coverage, with an impact flag in `ET-web-session-sidebar-threads`. Checked `packages/site/content/docs/sessions/lifecycle.mdx`: no sidebar-delete instructions require updating. `COPY.md` has no session-list label registry. Canonical unit/component suites, Storybook builds, and the daemon-served `session-bulk-actions.spec.ts` own automated verification; the controller owns visual parity against the unchanged design board.

PR #619 review remediation preserves the same surface and isolation contracts: editable controls retain text-editing shortcuts, a one-session bulk failure exposes its daemon error and retry, failed targets beyond the five-row preview remain named with their errors, and selection derives from current catalog membership before catalog/selection-store-driven pruning. The existing list/dialog/lifecycle suites own regression coverage; CI owns the final integration run.

## QA workspace hook dispatch identity — 2026-09-11

BUG-20260911-workspace-hooks-not-dispatched: workspace declaration scoping now uses the registered workspace ID, matching actual session, task-run and window hook payloads. The durable directory identity is not changed. The owning canonical daemon integration fixtures distinguish both IDs, dispatch real hook subprocesses and verify a foreign task workspace does not execute the hook.

Native compozy__hooks_* and CLI/HTTP/UDS hook management retain their schemas and restart-required lifecycle; effective matcher IDs now agree with workspace info and execution payloads. Config-backed, agent and skill declarations share the corrected scoping function. No database, config syntax, provider auth, public route or DTO changes. Resource projection rebuilds the config-owned binding snapshot on restart/reload using the registered scope; existing ownership and permission filtering are retained.

Web consumes the effective hook catalog unchanged. Official skills/compozy/references/extensions.md documents the existing registered-ID contract; site hook declarations already use public ws_ IDs. GL013 requires fresh public admission-race replay after repair; task-run, window and watched-skill integration cases are adjacent checks. No test fixture replaces the real Cursor acceptance walk.

The HTTP/UDS hook catalog handler now resolves alias/name/path input to ResolvedWorkspace.ID as the native hooks tool already does. The canonical core/hooks_test.go fixture keeps different registered/directory IDs and rejects the wrong query identity before the correction (workspace-hooks-catalog-red.txt). The existing registration-refresh unit fixture now queries by the same registered ID; its earlier durable-ID filter no longer represented the public catalog contract.

## Built-in open-design extension

- **Native tools:** adds extension-owned `ext__open_design__lint_artifact`; no `compozy__*` IDs or
  core CLI schemas change. Its typed paths input, original findings output, file digests, and
  read-only/read-risk descriptor publish through the existing provider and tool invocation surfaces.
- **Extensibility and hooks:** boot reconciles the new bundled extension and its declared profile;
  it uses the existing managed-install lifecycle unchanged. Two agents, three explicit skills,
  two curated design references, and one opt-in native Loop are added. An isolated, tool-capable
  critic returns a typed verdict; a second native lint confirms file digests before fail-closed
  completion. The review skill supplies explicit per-run limits through existing config_overrides;
  no loop-engine changes are needed.
  All guidance and lint code is maintained locally, with no upstream download or sync. No
  hook/config keys, sidecars, viewer, custom capture service, or artifact registry are introduced.
- **Workspace data isolation:** HTML belongs to the active workspace under `docs/design/`.
  The linter consumes daemon-authenticated workspace context, never a caller-supplied root, opens
  artifact components without following symlinks, rejects special files, and limits input/output
  and process lifetime. Designer instructions prohibit production-code changes as a design side effect.
- **Official CompozyOS skill:** `skills/compozy/references/extensions.md` documents profile resources,
  design/review behavior, Node/browser prerequisites, and locally maintained guidance.
- **Web/Docs:** existing profile, session, extension inventory, and Loop inspector surfaces expose
  the resources. Existing agent catalogs and session pickers bind their reads to the selected
  profile, allowing this profile to be used through the normal session workflow. Existing agent
  definition mutations, conflict refetches, and edit drafts preserve that profile identity; pending
  mutations update only their original profile cache. OpenAPI and the generated Web client now
  describe the seven optional profile query selectors already supported by these handlers.
  Definition mutation lookup reuses the effective catalog: extension AGENT.md files retain digest-
  checked customization at their effective source and can be duplicated into authored definitions.
  Package-owned agents cannot be deleted individually; the response directs operators to disable
  the extension. Internal package ownership is preserved at the catalog projection.
  Named-agent Soul/Heartbeat read, validate, write, delete, history, rollback, status, and wake
  routes accept 14 additive optional profile query selectors; CLI transport already forwards the
  global selector. The Web includes Profile in their queries, mutation variables, and editor identity.
  History and rollback filter by the existing persisted winning source path; session status/wake
  validates the persisted Profile and agent. No state shape or request body changes.
  The existing Marketplace bundled catalog, detail route, search, sitemap, and build inputs include
  Open Design alongside Spec Cycle. No new viewer or Web component is introduced. The new extension guide and ET-open-design scenario own
  user guidance and runtime/visual QA; RT-077 owns authored-context Profile editing. Package tests
  retain original lint cases plus local correctness regressions and resource compilation.
- **Compatibility:** additive built-in resources and tool namespace, no persisted user-data schema
  or public replacement. Profile query documentation is additive; existing handler semantics remain
  unchanged for default-profile authored definitions; non-default Soul/Heartbeat operations now
  resolve the selected source and history. Existing extension AGENT.md customization remains
  supported, and duplication leaves the original unchanged. Individual package-owned deletion is
  explicitly rejected. Existing bundled install policies preserve edits across unchanged-bundle
  restarts; a bundle upgrade can replace its managed files. Authored sidecar protections are unchanged.

### PR #625 remaining review findings and main rebase

The existing Open Design audit also covers body-level custom-property inheritance and exact slide
theme tokens in the linter; its tool ID, schemas, file isolation, and generated bundle owner are
unchanged. Missing or whitespace-only Heartbeat wake sessions now fail shared HTTP/UDS validation
with 400, matching the existing required `session_id` contract. Profile-bound session authorization,
source-specific history, and the authorized session identity from main remain intact. No config,
hook, database, official skill interface, or generated API shape changes are needed. Web provider
selection and editor validation were extracted without changing behavior. RT-077 and ET-open-design
record the public replay; the remediation report inventories every review source and its disposition.

The post-push continuation also normalizes equivalent theme selectors, excludes supported global
token declarations from raw-color counts, and scans nested structural emoji. These corrections
remain within the same native linter contract and workspace boundary; ET-open-design records the
public replay. No Web, hook, config, persistence, or official skill surface changes are required.

The following linter-only continuation preserves custom-property importance and recognizes icon
containers with delimiter-aware names across non-void tags. The same tool/schema/isolation audit
and ET-open-design scenario apply; no additional surface contract is introduced.

## Issue 623 — Structured native authentication probes

- **Native tools / CLI / HTTP / UDS:** existing provider status/probe and pre-start
  admission share the top-level JSON `loggedIn` verdict. False requests native
  login; invalid/missing/non-boolean/duplicate verdicts remain unknown. Exit zero
  and absence of a classified error are required for success. Unknown admission
  remains fail-closed. No native IDs, routes, or DTO shapes change.
- **Extensibility / hooks / config:** no new configuration or hook contracts.
  Existing text probes retain their vocabulary, with negative/error evidence
  preceding positive text. Structured output retains only its boolean verdict;
  unrecognized structured output is represented as an empty object, avoiding
  identity-derived substring classifications and disclosure. Local and prepared
  sandbox runners sanitize before bounding; API/CLI projection also sanitizes
  injected runner results. Native login execution is unchanged.
- **Workspace / profile isolation:** native credential ownership, operator-home
  policy, prepared executable identity, pre-start cache keys, and workspace/profile
  resolution remain unchanged. No schema, persisted-state migration, or host
  credential change. Previously collected support bundles are not rewritten.
- **Official skill / Web / Docs:** the agent definition reference and provider
  configuration guide document direct JSON support. Web consumes the same state
  and safe probe payload without UI changes. RT-026 owns the targeted replay;
  [the QA report](../qa/reports/2026-09-12-issue-623-claude-auth.md) records evidence
  and platform boundaries. Cursor/Codex output shapes and overlay discovery remain
  outside this fix.

PR #632 prefix remediation remains within the same projection boundary: bracket
log labels retain text compatibility; warning-prefixed JSON is reduced to its
verdict, and recognized prefix errors retain their safe recovery classification.
No additional public, config, persistence, or Web contracts change.

## Issue 626 — Zsh startup directory fidelity

- **Native tools:** terminal open/write/wait/read retain their IDs and schemas. Zsh user startup
  files see the original ZDOTDIR state and subsequent startup-file changes; authenticated markers
  still load after the interactive rc. No daemon authority or journal grammar change.
- **Extensibility/hooks/config:** existing `terminal.shell_integration` controls injection. No new
  key or hook. User `.zshenv`, `.zprofile`, `.zshrc`, `.zlogin` and `.zlogout` retain their ordering;
  unset versus set ZDOTDIR and its export attribute survive the temporary startup routing.
- **Workspace data isolation:** private per-process shim files remain ephemeral and cleanup-owned.
  User startup files are sourced without rewriting them. Child shells inherit the user's environment,
  not the marker nonce. An early child entering the shim from a global startup file restores the
  user directory/export state and bypasses parent marker injection. Temporary directory metadata
  is bound to the current private shim and removed before user files run; stale daemon metadata
  cannot select child routing. Profile/workspace ownership is unchanged.
- **Compatibility:** internal startup fix with no database, wire, CLI, or config shape change;
  no migration or recovery command. Bash, fish and disabled-integration paths are unchanged.
- **Official skill:** terminal operation guidance and structured interfaces remain valid; no skill
  resource edit is required for this transparent configuration fidelity fix.
- **Web/Docs/QA:** Web Terminal uses the corrected daemon PTY path without renderer changes.
  `ET-terminal-shell-config-fidelity` includes startup redirection, plugin loading and nested shells.
  The real-zsh PTY replay and platform limits are recorded in the linked QA report.

## Issue 628 — Nested raw terminal input

- **Native tools:** `compozy__terminal_write`, `compozy__terminal_request_input`, CLI respond,
  and HTTP/UDS/WebSocket input retain their schemas and authorization. Unix ordinary raw input
  no longer emits automatic hidden-input markers. Explicit redaction remains accepted for no-echo
  canonical and raw readers, and rejects echo-enabled input at admission and delivery.
- **Extensibility/hooks/config:** no new configuration, hook, SDK, or capability. Existing input
  events retain trusted redaction/length metadata. Process identity no longer guesses secrecy.
- **Workspace data isolation:** no database or layout migration; existing session/profile/workspace
  checks and journal reservation remain authoritative. Previously redacted recordings stay intact.
  Ordinary raw input is now journaled as ordinary input; raw secrets require explicit redaction.
- **Compatibility:** public shapes and error codes remain; the internal PTY interface adds an echo
  query to separate automatic classification from explicit hidden-input admission. Windows retains
  console echo behavior. No public removal or deprecation shim is needed.
- **Official skill:** terminal input-request guidance documents canonical detection, explicit raw
  secret entry, and the limit that application-rendered input cannot be hidden by termios.
- **Web/Docs/QA:** existing Terminal rendering consumes the corrected stream without component or
  layout changes. Terminal safety and recording docs explain the same limits. The affected
  `ET-terminal-redaction-boundaries` and `ET-terminal-agent-handoff-input` scenarios gain raw-mode
  cases. Canonical PTY, session input/recording, and real HTTP/WebSocket integration suites own
  regression evidence; changes do not affect Unicode counting or shell environment setup.

Task05 MCP installer removal: deleted mcp install and POST /api/settings/mcp-servers/install across transports, Settings, contracts and generated consumers. Current extension acquisition and manual MCP Settings/auth remain; the real manual-secret/executor integration passes. Official skill and MCP/vault docs are current, and retired MCP install QA scenarios link final replacement walks. Evidence and remaining removals are in marketplace-catalog/memory/task_05.md.

Task05 remote skill acquisition boundary removal: deleted CLI search/install/update/remove and HTTP/UDS lifecycle routes, DTOs and Web adapters/hooks/mocks. Local skill loading, provenance, creation/exposure and session attachment containment remain; filesystem containment moved to fileutil with its existing security cases. Generated contracts/CLI/site API and official skill co-ship. ET-web-marketplace-skill-install is retired. The old Kind remote-discovery service/packages and config migration remain pending in task05; final walks stay09/10. Focused evidence: marketplace-catalog/memory/task_05.md.

Task05 canonical discovery consumers: native marketplace_search and CLI search now read the one-catalog API; native kind and CLI --kind/two-argument info fail validation. Canonical browse/detail reject obsolete kind queries. Native boot no longer creates a remote skill-acquisition service. CLI pagination/scope/source fields, generated help, native descriptors, official skill and the CLI QA scenario co-ship. Old kind/grouped routes, refresh response and domain/config removal remain task05; evidence is in marketplace-catalog/memory/task_05.md.

Task06 client plugin loading: existing extension CLI/HTTP/UDS and native install surfaces now accept Claude/Codex/Cursor manifest directories through grammar adapters. Package bytes, trust gates, extension identity, manual MCPs and scoped credential ownership are preserved. Unsupported client commands/agents/hooks emit client_component_ignored; none become executable hooks. Nested manifest paths retain the package root for resource delivery, updates and removal. Provenance and the shared ExtensionPayload expose the detected layout; OpenAPI/TS consumers are regenerated. Official skill and extension docs describe the accepted grammar. No config or database shape changes. ET-agent-plugin-marketplace-install is untested for the new behavior; task10 owns the remaining live/visual walks. Focused archive/SQLite/HTTP lifecycle evidence is recorded in marketplace-catalog/memory/task_06.md.

Task05 documentation closeout: the configuration reference now removes active registry/base_url examples and root-feed fallback promises. Marketplace CLI examples use the canonical one-argument info and no kind flag. The migration guide and release notes list removed CLI/API/native acquisition inputs and preserved extension, manual MCP and installed-skill state. Retired QA rows stay skipped with replacement journeys linked; current namespace/search rows remain untested for final09/10. At this checkpoint, the installed-skill MCP authorization field remained active pending the task05 consent decision. The later Task05 embedded MCP retirement entry supersedes this status: the field is retired and archived, and embedded Marketplace-skill MCPs stay disabled. Task02 still owns v3 publisher/site conversion and the obsolete standalone skill-store guide.

Task02 publisher cut: compozy-catalog publish emits only v3 extension/preset feeds and verified package artifacts; the production v2 semantic adapter and copied decoder are deleted. Validation reads only v3 and always compares feed inputs with the packaged manifest. Existing extension entry metadata and artifact bytes are preserved by the canonical publisher suite. The 17 package definitions now compare launch/auth/input/default-scope behavior with an immutable pre-feature fixture, independent of root MCP feeds. No daemon config, native tool, credential, workspace or installed-state shape changes in this slice. Site kind consumers/root assets and the remaining task02 docs/schema obligations are still pending; existing final09/10 QA ownership remains.

Task02 site data and docs cut: the public catalog reads the single v3 extension/preset schema, uses direct /marketplace/<entry_id> routes, and removes Kind unions, root feed imports/outputs and the old standalone skill acquisition guide. Search and sitemap use current entry identities. Installed skill provenance stays documented in the local skills guide; its MCP consent allowlist was unchanged at this checkpoint pending the task05 decision. The later Task05 embedded MCP retirement entry supersedes that status; the hook allowlist remains active. Existing extension install refs/artifacts, bundled resources and bridge setup remain preserved. Official extension authoring guidance already covers inputs/auth/default scope. No additional native tool, workspace, credential or database change in this slice. Site UI integration and its focused checks are in progress; ET-site-marketplace-catalog and MS-marketplace-catalog-live-config retain final09/10 live QA ownership.

Task03 input ownership naming: requires_env bindings and optional expected_digest remain current supported extension behavior. Reader/helper comments now name those mechanisms directly rather than marking them legacy. No public DTO, config, persistence, runtime behavior or QA contract changes in this editorial/refactor slice; focused binder, lifecycle, readiness and SQLite input suites pass. Public scoped-install propagation remains pending in task03/04.

Task03 managed acquisition scope: MarketplaceInstallRequest carries the existing InstallationScope into registry persistence. Actual archive/SQLite install/update cases prove exact attachment retention (including created_at) and package/row cleanup for a nonexistent profile. Empty scope retains existing global/all-profiles installation. No public DTO/native tool, config, credential, generated client or Web change yet; daemon request/binder/status propagation remains pending. This reuses migration00113 attachment authority and creates no new storage shape.

Task03 public install scope: CLI install/preview, HTTP/UDS InstallExtensionRequest and the native
extensions_install schema now forward scope/workspace_id/profile to the existing attachment,
input binder and status owners. Explicit CLI profile overrides COMPOZY_PROFILE; omitted operator
profile preserves all-profile attachment, while agents stay in their trusted workspace/profile.
Input schemas and docs accept only owned vault:extensions references, removing the retired manual
MCP import promise. OpenAPI, Web DTOs, native catalog, CLI help and official skill co-ship. No
config, hook, SDK extension protocol or database shape changes. ET-extension-published-source-installs
is untested for final09/10. Manifest default_scope selection, scoped updates, workspace runtime and
UI remain task03/04 work; this slice proves explicit install selectors, not those remaining outcomes.

Task03 manifest defaults: explicit selectors and trusted agent scope retain priority. Operator installs
without selectors use the manifest servers' common default_scope; mixed defaults and missing workspace
context fail before managed writes. The staged installer accepts the final scope at Commit, avoiding
reacquisition or mutable setters. Local packages use the same resolver; updates retain attachments.
Owning daemon/archive/SQLite tests include default workspace, explicit override, mixed defaults and
failure cleanup. Generated scope descriptions and the existing final09/10 QA inventory co-ship.

Task03 scoped updates: shared HTTP/UDS DTOs, native extensions_update, CLI update and Web mutation
data carry scope/workspace/profile. The binder prepares/commits/rolls back the selected cell; package
and workspace locks remain held through publication/rollback. Existing attachments and other cells
are preserved; package bytes remain shared. Batch selection filters to installed scope/profile, and
named batches now process every distinct name. Cross-workspace agents cannot mutate global/inherited
attachments. No database, config, hooks or extension SDK shape change. Owning generated contracts,
CLI help, official skill and final09/10 QA scenario co-ship. The obsolete --runtime-name and marketplace
--kind examples are removed from the install guide. UI recovery and same-origin reinstall remain open.


Task03 runtime input publication: each profile loads its own durable input cell. Unconfigured
profile projections omit packaged MCP servers without aborting publication for configured profiles.
No input inheritance, credential copying, public DTO, hook, config, database or extension SDK change.
Real daemon CLI installation, HTTP/UDS readiness/settings and restart coverage lives in the existing
extension distribution integration suite. Web readiness keeps the current missing_inputs contract;
install guidance and ET-agent-plugin-marketplace-install cover isolation and restart for final task10.

Task03 update origin and rollback: removed the opportunistic curated trust lookup for direct
registry updates and stopped overwriting their recorded installation origin. HTTP/UDS, CLI and
native update use the shared lifecycle; no DTO, config, hook, extension SDK or database shape change.
Real daemon integration covers retained typed values, inactive/reactivated inputs and publication
failure compensation; the owning vault integration covers second-write install cleanup. The
IT020 storage-failure expectation uses the existing `500` contract, with `422` reserved for input
validation. Site/official skill and ET-extension-published-source-installs carry the final task10
walk. Workspace attachment publication remains task04; this evidence uses the global/default cell.

Task04 explicit workspace-profile startup: the manager now preserves both attachment selectors
when starting an installed profile runtime, using the existing startup/rollback and stop owners.
Real SQLite/subprocess tests cover boot, tool/log access, restart, archived-profile suppression,
and exclusion from global/foreign-workspace reads. No native-tool/HTTP/UDS DTO, hook or config
shape changed. The existing install guide describes the corrected scope behavior; official skill
selectors remain accurate. ET-extension-published-source-installs assigns the daemon walk to
final tasks09/10. All-profile workspace startup and package-wide MCP allocation rollback remain
task04 work; this focused fix does not claim those paths or final Web/QA delivery.

Task04 all-profile workspace runtime: scopedExtensions now owns published workspace and profile
instances while devExtensions retains development-overlay identity. Boot uses active attachments
and defers to persisted overlays; unlink restores published workspace instances through the same
startup owner. Restoration does not start processes while the manager is stopping. Profile grant
metadata is resolved using the actual instance ceiling instead of copying the base runtime's
broader grant. Existing SQLite/subprocess and development lifecycle suites cover startup, restart,
scope exclusion, default overlay restoration and shutdown interaction. Public DTOs, native tools,
hooks, configuration and stored data shapes are unchanged. Install docs and the final09/10 scenario
are updated; named-profile overlay transition concurrency and package-wide MCP rollback remain
task04 integration work before backend/data handoff or final delivery.

Task04 named-profile overlay transitions now retire affected workspace/profile processes within
the existing startup transaction. Activation failure restores their previous definitions;
unlink restoration failure reinstates the development link, base runtime and profile runtimes.
Workspace coordination serializes profile startup/invalidation with the transition. Supervisors
remain bound to their original runtime object, even if a replacement reuses a numeric generation.
Real SQLite/subprocess tests cover both transitions and injected source-activation failures;
existing concurrency, startup rollback, shutdown and generation-fencing suites remain the owners.
Install docs and the final09/10 scenario reflect the behavior. No new public DTO, native tool,
hook/config key, migration or compatibility path. Package-wide MCP allocation rollback is still
task04 work; these runtime results do not claim final UI, QA or CI delivery.

Task04 package allocation compensation: updates, batches and published reinstalls hold exclusive
package access across workspace operations. Instance-only operations retain workspace isolation.
Update rollback removes only newly created allocations for that package across every workspace
and profile after package/input restoration succeeds; existing allocations/overrides and other
packages survive. Install/dev snapshots remain workspace-scoped. This reuses the repository's
weighted semaphore pattern and adds no public surface, migration, hook, config or compatibility
adapter. HTTP/UDS/CLI/native updates share this lifecycle; official skill selectors stay accurate.
The install guide and ET-extension-published-source-installs describe final task10 acceptance.
Focused race evidence lives in marketplace-catalog/memory/task_04.md; full IT016/021 and UI remain open.

Task04 complete migration fixture now starts at v109 with3 extension/17 MCP/1 skill catalog
rows and installed package files, enablement, scoped env/header bindings, token/DCR rows and
vault bytes. The normal stream applies00110–00114; repeated opens preserve exact installed
state and authority. A subsequent HTTP refresh from a custom base path loads20 checked-in v3
entries without classifying unrelated installations. Existing owner/attachment suites retain
their detailed validation and cleanup invariants; the combined fixture reuses credential seeding.
The IT016 generation reference is corrected from1 to0, matching fresh source initialization,
existing store tests and immutable00110; generation fencing is unchanged. No SQL history,
public interface, hook, config, native tool, extension SDK or UI behavior changed in this slice.
Final task10 still owns the live upgrade/operator journey; focused receipts are in task04 memory.

Task04 public MCP addressing now rejects allocated runtime-name aliases even with an explicit
extension owner, at both Settings/auth resolution and native diagnostic lookup. Logical manifest
name plus owner/scope remains the public identity; internal discovered-resource execution is
unchanged. No DTO, generator, database, config or hook change. Existing Web queries already pass
published.name and explicit owner. Install docs, official tools-and-skills reference and final10
scenario co-ship. This removes a remaining alias prohibited by ADR008; full IT021 remains pending.

Task04 OAuth refresh now reuses the exact target's persisted client registration after validating
its definition, resource, issuer, scopes, auth method and secret expiry. The previous refresh path
required a login callback and could register another client; the executor lacked that callback,
so expired extension tools disappeared from discovery. Removed the unused internal redirect option.
No public route/DTO, config key, hook, SDK or database shape changed. HTTP/UDS Settings and discovered
tool execution share the existing owner and scope boundaries. The official skill and install guide
describe refresh without another login; final10 owns the corresponding UI journey. Focused real
daemon/SQLite/encrypted-vault evidence covers manual plus extension registration, exchange, refresh
and logout; full IT021 override/update/detach acceptance and task04 UI remain open.

Task04 GET detail follow-up removes the remaining explicit-owner runtime alias in
`internal/api/core/settings_mcp_collection.go`; the existing HTTP/UDS handler suite retains local,
inherited and sibling-scope checks using logical names. Real daemon IT021 now also verifies
override storage without package writes, owner-less manual edits, manual runtime-name refusal,
override/name preservation through package update, a second same-name extension, and sticky names
after manual removal. No wire/schema/config change; prior documentation already states this
contract. Scoped attachment update/restart/detach acceptance remains open.

Task04 published attachment lifecycle now adds a missing scope on same-origin reinstall without
rewriting unchanged package files. Scoped removal detaches only its selected installation; final
removal uses managed package retirement. Published and development workspace resource snapshots
share the existing runtime projection, so published workspace MCPs receive their own inputs and
allocations. Package locking covers selection, mutations and compensation. Allocation retirement
and the established removal event payload commit together; a failed event restores attachments,
enablement, inputs and allocations. Existing native/HTTP/UDS surfaces use this lifecycle; no new
DTO, route, config, hook, SDK or database shape. Other installations, manual credentials and dev
unlink remain protected. Install docs and the official tools-and-skills reference co-ship; final
QA09/10 owns the installed-management UI walk. Task04 UI implementation remains pending.

Task04 frontend data now exposes a Settings MCP controller and reusable manual/extension editors.
Manual definitions retain existing Settings serialization; extension writes contain only explicit
env/headers/url overrides. Selection keys include owner and exact scope. Authorization polls its
captured definition independently of page selection. Existing adapters and Query invalidation own
HTTP/UDS mutation envelopes; no new backend, wire, config, hook, schema or SDK changes. The Settings
route and Marketplace/Settings presentation remain the next UI slice; final09/10 owns visual QA.
Canonical editor-model, mutation, authorization and Marketplace-hook suites verify these boundaries.

Task04 presentation integrates Server details and Installed authorization with the prepared exact-owner
controllers, restores /settings/mcp and Settings window navigation, and limits extension edits to
overrides. Manual definitions keep their separate editor/removal path. Shared StatusDot gains its
existing semantic success tone for truthful runtime status. No additional native, HTTP/UDS, config,
hook, workspace storage or SDK contract changes. The install guide explains these entry points;
J-mcp-authorize-repair and ET-web-marketplace-mcp-authorize-installed now target the current routes
and remain untested for final09/10. UI integration and focused checks are still in progress.

Task07 package-cache foundation adds verified content-addressed files under a configured cache root.
Put stages and syncs approved bytes before publication, Open re-verifies the held file, and Sweep
preserves supplied projection/installation pins while evicting older unreferenced blobs. Existing
fileutil owns no-follow and bound publication/removal. Real-file race tests cover interruption,
corruption repair, cancellation, capacity, pins, symlink refusal and readers surviving eviction.
This is an internal foundation: source fetching/projection/install composition is still pending,
so there is no new callable CLI/HTTP/UDS/native surface, config, hook, SDK, Web or installed-state
change yet. Task07's existing audit will expand when those consumers are wired.

### Task07 source document reader foundation

The plugin-source owner now normalizes acquisition refs, decodes bounded marketplace documents with
per-plugin diagnostics, and reads root or `.claude-plugin/marketplace.json` through held directory
handles without following symlinks. Existing registry installers and extension behavior are unchanged.
The public-source/config/daemon composition remains assigned to task07/08; no new routes or native
tools are exposed by this checkpoint. Canonical coverage: pluginsource reader_test.go (origin identity,
metadata/source decoding, local document selection, size/cancellation and confinement).

### Task07 GitHub acquisition foundation

Plugin marketplace documents resolve to an exact GitHub commit and are fetched through the existing
registry client without ambient token/cookie use, within one 10-second deadline and existing bounded
retries. New repository read/archive methods retain the existing network and response ownership rules.
The shared archive finalizer also removes its spool when response cleanup fails. Public routes, config
composition, install/cache consumers and final QA remain owned by task07/08/09/10. Owning validation is
the registry/github and pluginsource race suites; this is not a final gate/QA delivery claim.

### Task07 owned Git checkout acquisition

The registry Git client now offers an owned checkout with verified commit identity and reuses its clone
acquisition for existing archive downloads. Failed acquisition releases the complete temporary tree;
archive callers still receive the same gzip format. New source composition will use the checkout parent
under the marketplace home. Focused registry/gitsrc race tests, lint and Windows compilation pass;
live Git source acquisition and public source integration remain pending in task07/final QA.

### Task07 canonical package tar

Raw package tar and existing gzip archives now share the fileutil serializer. All raw tar limit consumers
use the renamed internal errors directly. The serializer refuses a file replaced by a symlink before
reading, preventing external bytes from entering a marketplace package. Existing gzip bytes, limits
and cancellation remain covered by the same suite; no extension package/state migration is introduced.
Scoped race checks pass. Final gate still owns baseline formatting/coverage gaps and integrated QA.

### Task07 raw package installation boundary

Explicit application/x-tar downloads now pass through the same registry digest, extraction safety,
manifest/content validation and publication pipeline as gzip downloads. Canonical raw package bytes
are verified before extraction and retained as the archive digest in the result. Existing gzip behavior
is covered by unchanged suites. Public Marketplace install/source composition is still pending task07/08.

### Task07 checkout-to-cache capture

CapturePackage now creates the canonical digest-addressed package from a confined checkout path,
excludes Git metadata and publishes through the verified cache before releasing source bytes. The
acquisition suite proves cache reuse after checkout deletion and refuses traversal/symlink/over-budget
inputs. The source resolver, projection and install-lifecycle consumers remain pending task07.

### Task07 pinned GitHub repository snapshots

The existing registry extractor is now available to source acquisition without requiring an extension
manifest at the root of an entire marketplace repository. GitHubSource acquires one exact revision,
verifies its marketplace document matches the fetched document and exposes an owned snapshot for
relative package capture. Failure and Close remove the snapshot and download spool. Extraction safety
remains owned by registry; no second extractor or internal compatibility alias was introduced.

### Task07 Git and folder source snapshots

Git and folder sources now implement document acquisition and snapshot ownership alongside GitHub.
Git snapshots require a full resolved commit and use the existing isolated Git client; a focused test
executes real local Git operations with only the remote transport replaced by a fixture. Folder Close
preserves operator files and rejects document changes before package capture. Source/config aggregation
and lifecycle consumers remain pending; final live QA and delivery gates are not claimed.

Task05 embedded MCP retirement (2026-09-13): retired skills.allowed_marketplace_mcp from config/Settings/HTTP/UDS/CLI/Web and archived its values atomically through the existing config owner. SourceMarketplace skill MCP declarations are disabled; local skills, content/provenance, manual MCPs/credentials, extension execution and hook policy retain their owners. Wire artifacts, official skill, config guides, migration/release notes and ET013 co-ship. Real-file registry integration, config archival/reload, HTTP/UDS rejection, CLI validation and focused Web tests pass; memory/task_05.md owns exact receipts. Prior pending-consent statements are superseded. Final user journeys remain09/10.

Task07 source runtime composition: the daemon composes configured plugin readers, the existing manifest inspector, the package resolver and a home-owned cache. Feed refresh flights read v3 presets with bounded HTTP/file acquisition; operator enablement follows normalized origin, and an atomic derived preset cache restores registrations offline. Full refresh includes newly discovered enabled presets. Hot configuration retains the existing source generation fences and cancellation owner. Public wire contracts are unchanged in this checkpoint; plugin install routing, cache sweep/availability and source-management surfaces remain task07/08. The configuration guide documents this discovery behavior; final QA remains09/10.

### Marketplace plugin acquisition continuation (task07)

`POST /api/extensions` and install preview accept `source: marketplace` with the listed digest;
HTTP/UDS and native extensions_install use the same daemon/lifecycle owner. Update resolves persisted
origin and keeps publication, input, attachment, credential, and rollback behavior. Missing cache plus
unreachable source returns503 source_unreachable. Web action data selects the source union from origin;
OpenAPI, TS, native catalog, site sources docs and official extension skill co-ship. CLI source-index
selection and source-management UI remain task08-owned. No hook or manual MCP policy changes.
QA: ET-agent-plugin-marketplace-install and CH-agent-plugin-marketplace remain pending task10 live walk.

Task07 cache completion: service-owned refresh flights and daemon plugin install/preview/update/inspection
hold packages through publication. Sweep reads current projection and installed-provenance pins after
those holds release, retains every pin and reports capacity pressure. Browse/detail expose local blob
availability; blocked detail retains projected contents without reacquiring. No public DTO, schema or
manual-state change. Refresh, eviction, budget and acquisition mismatch logs use existing structured
logging, separate from canonical notifier events. Task10 owns the remaining live/visual QA.


Marketplace task08 sources: experimental HTTP/UDS source list/add/preview/toggle/remove/refresh,
CLI sources commands and aggregate failure semantics, read-only compozy__marketplace_sources.
Runtime owns global comment-preserving config edits, source-name retention, loader preview and
refresh diagnostics. Native tools and Web share source payload conversion; generated OpenAPI/TS
and tool catalog co-ship. Web adapters/query envelopes preserve global order and detailed errors.
Existing extension acquisition refs keep priority; explicit marketplace: CLI refs select plugins.
No hook/bridge SDK change; manual MCPs, installed skills, extension lifecycle/credentials/rollback
remain protected. Source UI and final QA scenarios are task08/task10; API docs use the existing
OpenAPI-generated marketplace page rather than introducing a duplicate hand-maintained API reference.

Task08 catalog Settings co-ships GET/PATCH /api/settings/marketplace, global catalog URL/TTL/timeout
editing through the existing Settings apply owner, and generated lifecycle metadata for live source
changes. CLI config set marketplace.plugin_sources.<name>.enabled uses the source mutation owner.
Source API errors retain suggested_name/retained_by/checked in CLI structured output; invalid source
input exits 2. Catalog section view data preserves authoritative source order/counts independently
of query matches. QA acquisition/parity journeys and source scenarios now follow the hard cut;
existing extension instance removal keeps baseline exclusive-secret cleanup and shared-state safety.

Marketplace final-review continuation: optional ExtensionPayload description and installation_profile
co-ship through the existing OpenAPI/TypeScript/SDK generator. Description comes from the manifest;
installation_profile identifies a persisted attachment, separately from the viewing profile. No SQLite
shape changes. Missing optional attachment metadata does not invalidate a runtime snapshot; genuine
read failures still propagate. Native install/update use the existing workspace selector and accept
the approved Marketplace source, mapping to HTTP/UDS workspace_id through the common authorization
boundary. Installed detail links preserve the captured profile/workspace; global and workspace axes
remain independent. Web, installed docs and the owning QA scenario include authorization feedback,
partial batch completion, local descriptions and scope. Existing extension lifecycle, manual MCPs,
installed skill provenance, hooks and credential ownership remain under their original owners.

Session-context implementation closure (2026-09-12): the turn query hook shares `use-session-context.ts`; confirmed receipt data uses AgentEvent's existing optional payload with isolated clones, preserving the public `delivery` JSON field. Lazy CreateAccepted retains startup ownership. All selected scenario verdicts pass after runtime and opaque-ID repairs; the feature QA report is `docs/qa/reports/2026-09-12-session-context.md`. Cache migration 00110 and owning generated contracts co-ship. Native tool IDs, hook contracts and workspace isolation remain as audited above.

Marketplace integration with main64b36b4cf: main's cache-token migration00110 is retained byte-for-byte. The unpublished Marketplace SQL payloads move unchanged from110–117 to111–118; projection/input/auth/attachment/discriminator ownership does not change. Prior receipts retain their historical numbering. Canonical v109 upgrade and main token-cache preservation tests both run against the combined stream; the generator owns the combined Atlas checksum and SQLC/OpenAPI outputs. No runtime fallback, data reset or edited migration from main is introduced.

Marketplace final repair addendum: installed-name detail uses optional exact-origin catalog enrichment for current trust/installability/update metadata while preserving installed contents and offline access. MCP override commit/rollback invalidates volatile observed readiness. Shared HTTP/UDS handlers and Settings publication own these behaviors; no new config, migration, native tool ID, or credential-retention rule is introduced. QA owners are passive update discovery and the existing real MCP publisher integration.

Catalog curation follow-up: the maintainer retired Repository Orientation from the official feed.
The canonical sources and generated v3 feed now contain19entries. Web, site, CLI, HTTP/UDS and
native Marketplace discovery consume that feed; their contracts, config, hooks, official skill and
workspace state are unchanged. Previously published package bytes and installed copies are retained.
The existing publisher/runtime-source suite verifies absence and preservation of the remaining entries.

Marketplace PR636 single-review remediation: the existing source synchronizer now applies the
retired Marketplace skill-MCP rule during dynamic resource publication and aborts boot on failed
reconciliation. Installed skill bytes/provenance, local declarations, manual MCPs and extension
resources remain protected. Auth config validates client-secret ownership before resolution;
manual user references from released config retain access to their own persisted keys, while
shared and environment references remain explicit. Profile lifecycle enumerates manual and
extension-owned profile/workspace-profile secret prefixes, re-encrypts renamed ciphertext with
its new identity in the existing transaction, and includes those credentials in deletion previews.
No public CLI/HTTP/UDS/native IDs or database shape changes accompany these corrections. Web
Settings and profile lifecycle actions consume the same runtime boundaries; official skill commands
remain current. Plugin inspection/classification/loading share one securely read manifest and
resolve package data paths before loading components. Owning runtime, Vault/SQLite lifecycle and
manifest suites supply focused evidence; affected scenario additions require final live re-walks
and heavy gates remain assigned to current-head GitHub CI.

Marketplace source mutations now serialize canonical overlay writes and restore rejected changes,
including original comments or prior file absence. Catalog source membership and its in-memory
publication commit under the same lifecycle lock. Failed add/disable/remove operations retain the
prior catalog snapshot; external overlay replacements are preserved with an explicit retry error.
Workspace extension hooks now use the effective profile/workspace projection. Persisted hook
bindings retain profile identity and workspace shadowing, including development packages without
hooks; reconstructed dispatch preserves these boundaries. Inventory hook IDs include the same
profile/workspace identity as published bindings. Existing CLI/HTTP/UDS/native operations and Web
controls consume these fixes; no new public route, config key or SQLite schema change is needed.
Focused real SQLite/reconciliation/subprocess suites passed. The existing source-management and
plugin-development QA scenarios include the affected public re-walks; current-head CI remains pending.

Marketplace review CI follow-up: acquisition and loading now share Agent Plugins unsupported-schema
error identity, preserving the existing HTTP/UDS 422 diagnostic and retained installed package on
rejection. Hook projection scope is cloned as one optional placement value; JSON/YAML keep the
top-level profile_id contract and the daemon codec retains private workspace shadowing. Owning
normalization, serialization, real SQLite publication and archive lifecycle suites verify these
boundaries. Empty optional Marketplace fixture fields follow the generated wire contract. Windows
config privacy is verified by the ACL suite; Unix alone asserts POSIX permission bits. No additional
public surface, config key, credential rule, migration, official skill or Web/docs contract changes.

PR636 public development re-walk follow-up: CLI dev/reload/watch now prepares supported Agent Plugins
source generations before calling the existing shared HTTP/UDS development handlers. The daemon
uses the same secure manifest selector for standard, Claude, Codex and Cursor layouts, retaining
authored identity and workspace containment. Native build behavior, tool IDs, DTOs, config,
credentials and storage shapes stay unchanged. Official skill commands remain valid without edits;
the site documents portable development preparation. The owning real SQLite lifecycle suite now
covers all four layouts through preparation and activation, including last-good reload behavior.

PR636 profile credential public re-walk follow-up: profile rename now updates exact owned Vault
references inside personal-profile config.toml and mcp.json files through the existing recoverable
folder finalizer. Preview counts include those configured occurrences; parser ranges preserve
comments, formatting, JSON keys, shared refs and other owners. Selected repository-folder renames
apply the same ref rewrite and report any remaining file repair in their existing per-folder result.
No credential value enters the journal, no schema/DTO/tool/config key changes, and Web/CLI/UDS keep
the shared profile lifecycle owner. Site profile lifecycle documentation owns the operator explanation;
official skill commands remain valid. Real lifecycle coverage loads both moved config formats,
resolves the resulting secret through Vault and repeats finalization without changing bytes.

PR636 Settings credential-replacement follow-up: reject foreign or daemon-managed OAuth client-secret
refs before definition commit and exclusive-secret cleanup. Reuse the existing Vault target policy;
HTTP/UDS/CLI now receive the existing validation error for the invalid mutation. Own/shared/env and
released user refs retain their established rules. No config/schema/DTO/tool IDs change. The canonical
Settings secret-write suite and public MCP authorization scenario own preservation evidence.

MCP repair follow-up: Settings determines pre-mutation existence from owner-qualified definitions without requiring successful auth/runtime probes. CLI/HTTP/UDS configuration application retains its existing validation, ownership and lifecycle contracts. Web can repair an invalid configured credential through the same Settings PUT; no schema, native tool ID, hook, official skill or workspace isolation change. The existing config-apply suite owns repair/addition classification and persisted definition evidence.

## Windows Gateway CLI private files — issue 532

- **Native tools and public surfaces:** existing CLI startup, `connect` commands and local
  Gateway credentials reuse platform-validated private files. No native tool ID, HTTP/UDS
  route, flag or wire schema changes. The fileutil opt-in private-file boundary retains
  exact Unix `0600`; Windows reads owner/DACL from the held no-follow handle. Other
  fileutil callers retain their existing permission policy.
- **Extensibility, hooks and config:** no extension, hook, bridge, provider or config-key
  changes. The existing OS keyring and encrypted credential format remain authoritative.
- **Workspace data isolation and compatibility:** no SQLite or persisted shape changes.
  Existing private files reopen; journals recover using existing commit/rollback logic.
  Scope-derived keyring identity stays unchanged. Unsafe Windows ACLs fail explicitly
  before reading/writing private bytes; no automatic ACL rewrite or state deletion.
- **Official skill:** `skills/compozy/` commands and runtime contracts remain valid; no new
  agent operation or skill procedure is introduced.
- **Web/Docs and QA:** no Web component or behavior changes. Gateway security documentation
  explains the platform policy. `RT-gateway-remote-cli-profile` owns the Windows persistence
  slice, verified by native CLI processes and real OS keyring use in GitHub CI. Existing
  owning transaction/credential suites and Windows fileutil ACL tests cover rejection and
  recovery. All gates/builds/tests/QA are assigned to current-head GitHub CI by user override.

First-review remediation preserves an unsafe existing destination's bytes and ACL instead of
replacing it. The same no-follow directory handle validates the destination before publication;
Windows ACL tests assert both the specific rejection and unchanged security descriptor. Unix
lock/journal tests assert the precise private-permission error. Newly created files retain their
explicit mode initialization under restrictive Unix umasks; existing files are never chmod-repaired.

Windows CI preparation: pin SQL and Atlas checksum files to LF in `.gitattributes` so
Git cannot convert embedded migration bytes on checkout. No released migration or checksum
bytes change, and runtime integrity validation remains enabled. The first native Windows
fileutil ACL suite passed; the CLI seed refused converted migration bytes before test execution.

Windows CI also exposed missing `FILE_READ_ATTRIBUTES` on the existing removal handle.
Gateway credential deletion and journal recovery now request that right for their existing
handle-based type/reparse checks. The canonical atomic-removal suite runs in the Windows
job alongside Gateway recovery; no safety check or test assertion was removed.

## Issue 673 — ACP provider full-access preference

- **Native tools / CLI / HTTP / UDS:** existing session and agent reads report the effective ACP
  mode; no tool IDs, routes, commands, or DTO fields change. A narrower session permission policy
  drops an inherited unrestricted agent mode at start and on later runtime changes; explicit
  unrestricted session selections are refused. A preference newly enabled after session start is
  also refused on a restricted prompt runtime change.
- **Extensibility / hooks / config:** `[permissions] provider_full_access` is an opt-in, operator-owned
  TOML setting. It maps to Codex `agent-full-access` and Claude Code `bypassPermissions` for new
  `approve-all` sessions. Existing defaults remain when it is false; unsupported ACP providers
  report a resolution error. Agent-authored ACP mode options retain precedence. Explicit `yolo`
  and `auto` modes are also treated as unrestricted at the session permission boundary.
- **Workspace isolation / compatibility:** no stored schema or migration changes. CompozyOS native
  tool policy, workspace sandbox selection, and operating-system permissions still apply. The
  provider-native command sandbox may be removed inside those boundaries when explicitly selected.
- **Web / docs / official skill:** no new Web control or skill command. Site configuration and
  permissions guides document the option and its limits. `RT-provider-full-access-mode` owns the
  live Codex/Claude walk; the previous Codex-only probe and focused Go suites are recorded there.

## Reported issue batch — 657, 659, 663, 665, 666, 675, 676, 677, 678, 679, 682

Owning delivery: branch `fix/reported-issues-657-682`; real-runtime evidence and remaining
verification are tracked in `docs/qa/reports/2026-09-29-reported-issues.md`.

PR #686 review remediation keeps the same audit owner. Managed delivery rechecks selected index
state before staging and records its own staged proof for recovery; deterministic safety refusals
are terminal, completion releases the session fence first, and unreadable journals remain intact
while unmatched interrupted SQL receipts fail without effects. The daemon preserves running
receipts on failed directory inventory and retries inventory failures or temporary SQLite
BUSY/LOCKED under its owned shutdown lifecycle; successful recovery stops polling and concurrent active controls remain intact.
Live applying installer identity survives its deadline, Linux discovery compares all versioned installations and retains an
unversioned fallback, and MIME registration has bounded subprocess cleanup. ACP forced stop
verifies PID/start identity; SQLite callbacks reject active same-database reentry and preserve
request diagnostic context. Facets documents its existing parent/root/resumable filters through
generated OpenAPI consumers. Web blocked-query retries retain only blocked hashes, unused facets
are disabled, search is debounced with scope-fenced previous rows and disabled stale actions, and
request client IDs reuse the existing browser cryptography boundary. No config, hooks, capability
IDs, SQLite shape, or permission boundary changes; journal additions preserve existing records.
The official worktree reference and generated CLI example require the actual reviewed scope.
The existing packaged Electron shell suite owns a real sixty-minute catalog request-rate
regression using public session/Loop activity and unchanged fixed budgets. Desktop CI retains
its current-head/runtime/client receipt on success or failure; no local runtime is launched.
CI exposed duplicate shell terminal-facet polling alongside live stream reconciliation. The
shell now uses the shared live clock for healthy reads, retains visible disconnected polling
fallback and retries failed facets reads at the existing thirty-second error interval even with a
live stream. Native public surfaces, configuration, persisted state and official skill contracts
remain unchanged.

- **Native tools / CLI / HTTP / UDS / SDK:** worktree exit plans and commits add explicit reviewed
  paths and a content fingerprint; managed delivery uses validated session identity, a durable
  intent, checkout fencing and exact draft-PR reconciliation. Existing whole-worktree commit
  behavior remains available. Session catalog reads add an opt-in count-free continuation while
  ordinary clients retain exact totals. A separate scoped metadata facets read owns exact chip
  and group counts, including pending terminal approvals. Web catalog rows use bounded count-free
  pages with explicit continuation, Unicode-aware title/agent search and preserved navigator ordering.
  Dock selection uses the existing creation order through a bounded one-row page; an explicit click
  resolves current server truth before selecting create or open and allows retry after a read failure.
  Deliberate new window opens use the serialized command's current revision; ordinary semantic
  identity lookups retain their revision fence against duplicate windows.
  The separate unread-notification title channel retains bounded background polling and error
  backoff while automatic session catalog and summary reads pause when hidden.
  Workspace detail reads explicitly request the operator's
  aggregate profile view; server workspace and agent authorization remain authoritative.
  Aborted presence requests retain the shared cancellation status. Forge contracts add optional
  branch, base, commit and draft evidence; old extensions remain usable for ordinary exit actions,
  while managed delivery requires proven identity. Generators co-ship the affected consumers.
- **Extensibility / hooks / config:** ACP control stages have bounded deadlines and session/new
  gets a bounded fresh-process retry after verified cleanup. Prompt and clarification lifetimes
  retain their existing owners. Task authoring emits escaped YAML title scalars, keeps H1 aligned,
  and validates through the existing importer. An unhandled permanent invalid-input action failure
  closes the Loop before automatic generation succession; authored correction routes and allow-fail
  retain their existing precedence. Skill and native-tool failures carry safe phase
  diagnostics that distinguish resource/registry failure from SQLite event-write contention.
  No credential, authored resource content or raw claim token is added to diagnostics.
  Local SQLite writer admission waits with context cancellation before reserving a pooled connection
  and before the unchanged external-BUSY retry budget. Durable delivery terminal receipts use the
  same owner; internal waiting cannot exhaust SQLite attempts before acquiring admission.
- **Workspace data isolation / compatibility:** session and worktree identities remain scoped to
  their registered owner; a delivery fence applies only to the exact checkout. Existing SQLite,
  config and session history are preserved. Appended catalog indexes upgrade the global database
  (migrations 00123 and 00124) without changing or deleting rows. Migration 00125 widens the
  persisted worktree exit-operation action constraint to include managed `deliver`, preserving
  existing operations and the active-operation uniqueness rule. Recovered child adoption requires the exact parent, workspace,
  node receipt and current authored child inputs, including the original optional typed
  `inputs.reviewed_worktree` JSON-string proof using the existing DSL input type.
  The registered worktree owner independently verifies its
  scoped HEAD, branch, content and index fingerprint; absent or changed proof still reruns.
  Expired updater operations settle through the journal owner; live executor and irreversible handoff protections
  remain. Linux installation detection follows the executable/running authenticated shell;
  desktop scheme registration launches that executable directly with URL arguments.
- **Web / docs / official skill:** catalog event wakes coalesce, preserve dirty work after in-flight
  reads, back off errors and defer hidden-window refetches. Global-null scope enables the canonical
  all-workspaces read while an unresolved project stays disabled. Requests carry a bounded client ID in
  daemon logs. Session navigation retains abort cleanup and authoritative scoped lookup. Official
  worktree guidance and affected site/CLI references explain selective scope and managed delivery;
  authoring references agree with the strict importer. Existing scenarios gain the changed public
  acceptance walks. Test, live-runtime, platform and current-head CI receipts remain separate
  claims in the owning report and PR; implementation alone is not delivery evidence.

## Issue 689 — Loop reconciliation and result persistence under SQLite contention

- **Native tools / CLI / HTTP / UDS:** existing Loop and task reads converge after an action
  returns even when SQLite temporarily rejects terminal writes. The daemon retries persistence
  while retaining the result; a transient SQLite persistence error does not become a transport failure that
  re-executes a side-effecting tool. Tool event summaries and action lease heartbeats use the
  same cancellable persistence retry boundary. No command, route, DTO or tool ID changes.
  Pending terminal writes reserve their existing ownership in the task service and retain the
  original command timestamp; automatic lease recovery excludes those reservations. Explicit
  ownership changes still invalidate the claim token. Shutdown allows a bounded settlement grace.
- **Extensibility / hooks / configuration:** extension tool invocation and post-call hooks run
  once. Only the subsequent event/result write is retried. Automation claim failures use
  capped exponential backoff, preserving the original fire identity. Existing scheduler clocks
  and daemon lifetimes own waiting and shutdown; no new operator setting is needed.
- **Workspace data / compatibility:** global migration 00126 adds reconciliation indexes
  without changing rows. Candidate discovery is read-only and starts from live execution records
  or unsettled tasks. Each orphan repair rechecks terminal status under its own transaction.
  Provenance repair runs after readiness until successful, with conditional per-record writes
  that preserve concurrent metadata edits and select the latest coordinator per task, breaking
  timestamp ties by run ID. Empty heartbeat retention avoids writer admission.
  Existing profile/workspace filters, claim tokens and ownership fences remain authoritative.
- **Web / docs / official skill:** existing Web views receive the corrected persisted task/Loop
  state; no Web component or public skill syntax changes. The official `skills/compozy/` commands
  remain valid. Acceptance and verification are recorded in
  `docs/qa/reports/2026-10-03-issue-689-sqlite-contention.md` and the affected terminal-settlement
  and automation scenarios. Related issue 678 is addressed only for shared contention paths.

## Native task filter error classification (2026-10-02 QA)

- Native `compozy__task_list` now preserves task-domain validation as `tool_invalid_input` / `schema_invalid` through its existing error mapper. HTTP/UDS native invocation and the CLI share this dispatch.
- Extensibility, hooks, configuration and workspace isolation are unchanged; no persisted shape or migration. The accepted task filters and official skill contract remain unchanged.
- Web task catalogs are unaffected. QA owner: `ET-native-workspace-scope-isolation`, bug `BUG-20261002-native-task-filter-error`; the dated report retains the hosted observation and fresh public replay.

## Native hook dispatch repair (2026-10-02 QA)

- Native tools now execute configured typed pre-call, post-call and post-error hooks at registry dispatch. Public CLI/HTTP/UDS invocation and hosted MCP share the repair; configuration keys and DTOs stay unchanged.
- Hook input patches retain the canonical workspace and immutable tool metadata, then pass the existing schema, workspace policy and approval gates. ACP observations do not repeat native lifecycle dispatch.
- Active session hook runs and lifecycle events use the existing session-owned recorder. No storage migration, workspace data movement, new worker or process owner is introduced.
- The internal HookRunner contract and its consumers change together. External MCP/extension registry backends retain their existing behavior; this adapter handles native tools only.
- Official skill impact is documented in `skills/compozy/references/native-tools.md`. Web hook/session views consume the same existing audit records. QA owner: `ET-native-workspace-scope-isolation`; bug `BUG-20261002-native-hook-dispatch-missing` and the dated report retain replay evidence.

## Settings search focus repair (2026-10-04 QA)

- Web Settings connects its advertised `/` search shortcut to the existing document keyboard
  boundary, scoped to the active visible Settings window. Fields, dialogs, modified chords and
  already-handled keys retain ownership. Shared listing-search consumers are adjacent canaries.
- Native tools, HTTP/UDS/CLI contracts, hooks, extensibility, config and workspace data isolation
  are unchanged. No persisted shape or migration; the official `skills/compozy/` contract is
  unaffected. Product wording and shortcut labels remain unchanged.
- QA/docs owner: `MS-web-settings-takeover-redesign`, bug
  `BUG-20261004-settings-search-shortcut-inactive`, and the 2026-10-02 untested report. Owning
  navigation-suite regression proof and fresh Chrome replay are required before verification.

## Help-tip dismissal preserves editor drafts (2026-10-04 QA)

- Shared Web UI Tooltip/Dialog composition gives an open descendant tooltip the first Escape,
  including hover while a sibling field retains focus. The nearest dialog defers its dismissal
  through Base UI's public event API; the tooltip keeps its existing dismissal lifecycle.
  Peer dialogs remain independent, and a subsequent Escape can close the enclosing dialog.
- HelpTip opts out of the trigger's click-to-close policy because its existing click handler opens
  explanatory content for touch. Touch activation retains the open lifetime across compatibility
  mouseleave events; outside press, blur and Escape still dismiss it. Generic Tooltip triggers
  retain their current click policy.
- Native tools, HTTP/UDS/CLI contracts, hooks, extensibility, config and workspace data isolation
  are unchanged. No persisted shape, migration or official `skills/compozy/` change is needed.
- QA/docs owners: `MS-web-modal-help-tips` and `MS-web-entity-modal-shell`, bug
  `BUG-20261004-help-tip-discards-draft` and `BUG-20261004-help-tip-vanishes-on-tap`.
  The existing shared HelpTip suite owns stable pointer activation, draft/focus and
  dialog-isolation coverage; real task and adjacent editor replays verify the production bundle.

## Compact Settings choice layout (2026-10-04 QA)

- SettingsChoiceGroup reuses the owning Settings window container breakpoint for its columns,
  so permission cards stack with compact navigation. No new token, primitive or selection state.
- Native tools, CLI/HTTP/UDS, hooks, extensions, config keys, workspace/profile data and official
  `skills/compozy/` contracts are unaffected. No persisted shape or migration.
- QA/docs owner: MS-web-settings-takeover-redesign and
  BUG-20261004-settings-choices-ignore-window. Matched reference/browser captures own reflow
  evidence; the existing choice-group suite owns keyboard and RTL selection.

## General idle-timeout save and display (2026-10-04 QA)

- Web General Settings parses canonical compound Go durations through the existing Settings
  duration helper. A successful save releases only its acknowledged draft after the mutation's
  canonical refetch; newer or differently scoped drafts survive. The save bar can settle cleanly
  without erasing a pending user edit, and reload reflects the persisted cutoff.
- Native tools, CLI/HTTP/UDS DTOs, hook and extension contracts, config keys, restart behavior and
  timeout enforcement are unchanged. User state, workspace/profile data and official
  skills/compozy/ contracts need no migration or update.
- QA/docs owners are MS-web-settings-takeover-redesign and adjacent MS-025, with
  BUG-20261004-settings-idle-timeout-display. The existing General route suite owns display;
  the existing General page-model suite owns save reconciliation and pending-edit preservation.
  A fresh real-browser save/reload/restore walk confirms the production bundle.

## Settings launcher availability (2026-10-04 QA)

- The shared Web rail foot reads settings.general through the existing palette projection,
  so floating and compact Settings controls reflect the same availability as their dispatch.
  Local theme changes remain independent. No timer, command bypass or second readiness owner.
- Native tools, CLI/HTTP/UDS contracts, hooks, extensibility, config, workspace/profile data,
  persisted layouts and official skills/compozy/ behavior are unchanged; no migration is needed.
- QA/docs owner: MS-web-settings-takeover-redesign and
  BUG-20261004-settings-startup-false-offline. The canonical os-dock component suite owns
  missing/unavailable/available command transitions; fresh Chrome entry verifies the actual
  startup ordering and neighboring theme/launcher behavior.


## Settings explicit saves without a connection (2026-10-04 QA)

- Web Settings form mutations attempt transport immediately and settle through the existing error
  path, preserving draft/discard/retry control. General, Memory, Automation, Diagnostics,
  Extensions, Roles, Persona, Skills and Notifications share this explicit-save policy.
  Attention retains its gesture-owned request. Global QueryClient and other domain mutation
  admission/retry policies remain unchanged; there is no new queue, timer or retry layer.
  Rejected fetches at these Settings write adapters become the existing SettingsApiError with
  status zero, actionable save guidance and the original error as cause. Cancellation and HTTP
  validation diagnostics retain their identity; no shared API-client behavior changes.
- Native tools, CLI/HTTP/UDS DTOs, hooks, extensibility and config keys are unchanged. Public
  writes retain their validation and scope ownership. No stored config/schema migration,
  workspace/profile data movement or official skills/compozy/ change is needed.
- QA/docs owner: MS-web-settings-takeover-redesign and BUG-20261004-settings-offline-save-stuck.
  The existing Settings mutation suite owns offline settlement and explicit retry after
  reconnect; fresh browser error/discard/retry/reload walks verify draft recovery and restoration.

## Relative CLI workspace registration (2026-10-04 QA)

- The workspace add positional root is resolved against the invoking CLI directory before the
  existing create request. Absolute roots retain their behavior. The daemon still owns symlink
  canonicalization, home refusal and registration; the CLI adds no lookup or home-policy copy.
- Native tools, HTTP/UDS DTOs and validation, Web registration, hooks, extensibility and config
  are unchanged. No migration, workspace/profile data movement or permission change is needed.
  The official skills/compozy/ native registration contract is unchanged; site resolver guidance
  documents the CLI-relative versus transport-absolute input boundary.
- QA owner: RT-home-workspace-not-registrable and BUG-20261004-workspace-add-relative-path.
  TestWorkspaceAddBuildsRequest owns relative-root conversion and directory-resolution failure;
  fresh CLI/HTTP/UDS replay owns canonical refusal, project persistence and baseline restoration.


## Task execution switch labels (2026-10-04 QA)

- Web task creation connects the existing execution switches to their visible labels. The shared
  Switch and FieldTitle primitives, copy, draft values and task execution policy are unchanged.
- Native tools, CLI/HTTP/UDS routes/DTOs, hooks, extensibility, config, profile/workspace isolation,
  persisted data and official skills/compozy/ behavior are unchanged; no migration is needed.
- QA owner: MS-global-scope-no-workspace-work and BUG-20261004-task-execution-switches-unnamed.
  The existing task editor component suite owns name-based operation; a fresh browser walk
  confirms the real accessible tree, saved Global draft and adjacent project draft behavior.


## Global agent fleet visibility (2026-10-04 QA)

- HTTP/UDS GET /api/agents/catalog accepts an omitted workspace for the existing Global
  definition population. Profile resolution remains authoritative; server filters, facets,
  ordering and cursor pagination apply before the page cut. Existing workspace requests and
  cursor fingerprints retain their shape and behavior; Web cache keys retain profile identity.
- Session Manager and the durable aggregate accept Global breadth with an explicit profile
  read scope. Exact metrics count visible sessions by agent name across projects and no-workspace
  work, preserving live overlays and existing internal/archive exclusions. No schema migration.
- Web catalog, route preload, detail metrics and session rows accept resolved Global scope;
  unresolved scope still gates reads. No fabricated workspace, client filtering or totals.
  Existing project-required session mutations retain their admission rules.
- Native tools, CLI agent list/info, extension contracts, hooks and config keys are unchanged.
  No workspace/profile data movement occurs. The owning OpenAPI source, generated types, site
  agent guide and official skills/compozy/references/agent-definitions.md co-ship the additive read.
- QA owner: MS-global-scope-no-workspace-work and BUG-20261004-global-agents-project-gate.
  Existing core fleet, Session Manager, SQLite aggregate and route preload suites own the
  changed boundaries. The global-agents-* receipts record the completed Global/project replay,
  independent HTTP/UDS counts and cursor boundaries, reload persistence and owned-object cleanup.

## QA delivery diagnostics (2026-10-04)

- The bounded SWR 2.5.1 package patch preserves deferred focus/reconnect revalidation while
  preventing a DOM event from becoming the timer delay. It changes no API, native tool,
  extension/hook/config contract or persisted workspace data. Its removal condition and owning
  visibility/focus checks are recorded in the 2026-10-02 untested QA report.
- Component fixtures preserve their behavioral checks while settling asynchronous work and
  unmounting before shared state resets. UIProvider still verifies both OS motion preferences.
  Official skill and site content need no additional behavior change for these test repairs.
- Dependency patch edits now select all JS workspace validation in make gate, with full PR CI
  still required. The existing gate integration classification suite owns this delivery contract.
- The React SDK test configuration uses an explicit .mjs extension and both invocation
  paths follow it. This fixes the ESM-as-CommonJS loader diagnostic while preserving the
  SDK's published dual-module package. The existing renderer suite validates the runner.


## Loop catalog controls (2026-10-05 QA)

- Web keeps the existing search toolbar mounted during catalog loading and exposes the
  existing kind/category filters through shared filter chips. One route update commits
  all selected facets; the daemon continues to filter, sort, count and page results.
- Search uses the existing debounced draft/commit owner so pending navigation cannot
  replace new keystrokes. A selected category remains labeled when other facets exclude
  it; the UI does not fabricate a count for that selection.
- Native tools, CLI/HTTP/UDS DTOs, hooks, extensions and config are unchanged. Query
  workspace/profile isolation and persisted data retain their existing owners. No
  migration or official skills/compozy/ behavior change is needed.
- QA/docs owner: LP-001, BUG-20261005-loop-catalog-filters-missing and
  BUG-20261005-loop-search-loses-focus. The existing chip projection suite owns filter
  values; the existing Loop E2E suite owns focus across real daemon responses. The
  persona replay verifies counted Rows/Cards continuation and filters from server facets.

## Loop prompt cancellation (2026-10-05 QA)

- The daemon action adapter preserves the ACP canceled outcome as the existing safe cancellation
  failure. Run-agent output validation cannot restart a canceled turn as a schema-repair prompt.
  Measured usage survives the error. The real Manager stop and binding owners remain unchanged.
- Native loop_cancel and loop_node_cancel, CLI/HTTP/UDS cancellation, Goal command judges and Web
  Cancel run retain their current contracts. No tool ID, DTO, extension/hook/config key, persisted
  enum or schema changes. Workspace/profile authorization and owned-session isolation are unchanged.
- The official skills/compozy/references/loops.md cancellation contract already requires fencing
  new work and stopping owned sessions; this repair restores that promise. Site cancellation
  guidance remains accurate. QA owner: LP-003 and BUG-20261005-loop-cancel-leaves-worker-running.
  The canonical prompt-adapter suite covers the canceled outcome; existing run-agent and judge
  suites are adjacent canaries. A fresh Bruno Web cancellation replay supplies real provider proof.

## Loop worker stop attribution (2026-10-05 QA)

- **Native tools and public surfaces:** Session status/history through CLI, HTTP, UDS and native
  tools gain the additive stop reason `owner_released`. The cleanup relay uses it for automatic
  terminal, reseed and revoked-binding retirement; explicit stop/cancel remains user-requested.
  Existing IDs, routes, request shapes and historical classifications remain valid. OpenAPI and
  generated Web types co-ship from the enum source.
- **Extensibility, hooks and configuration:** No hook, SDK or configuration shape changes. Task
  and Loop outcomes retain their authority; retiring a worker does not assert success. Actual
  provider/process failures continue to take precedence over neutral retirement.
- **Workspace data isolation:** Existing cleanup identities and scoped ownership determine the
  session to stop. Retry/acknowledgement and first-writer cleanup metadata remain unchanged.
  The existing unconstrained persisted stop-reason text needs no schema migration or history rewrite.
- **Web and documentation:** The session status fold attributes the new reason to automatic
  retirement from either the resource or durable transcript, without an operator marker or false
  failure. The lifecycle stop-reason table and official `skills/compozy/references/loops.md`
  explain the distinction. QA owner: LP-003 and BUG-20261005-loop-worker-cleanup-user-canceled;
  canonical relay, lifecycle, node-cancel and Web status suites own focused coverage, followed by
  real successful/exhausted owner replays and an explicit-cancel canary.

## Loop terminal failure navigation (2026-10-05 QA)

- Web offers failed-step navigation only for an actual failure blocker with a node or gate
  reference. Budget exhaustion and stalling retain generic Inspect without inventing a failure.
- Native tools, CLI/HTTP/UDS contracts, extensions, hooks, configuration and persisted data are
  unchanged. Existing scoped run reads remain authoritative; no migration or isolation change.
- No official skill or site contract changes are needed. QA owner: LP-003 and
  BUG-20261005-loop-budget-phantom-failure-action. The existing LoopRunBriefing component suite
  owns action availability/navigation; a real exhausted/failed pair supplies the persona replay.

## Loop gate succession and progress bounds (2026-10-05 QA)

- The coordinator's initial rejected control plan uses the existing idle-generation
  finisher, preserving gate verdicts and explicit routes before terminal/successor
  admission. Successful control-only completion keeps its existing behavior.
  Gate-driven revise/next_generation checks the established
  repeated-blocker and failure terminal guard before creating another generation.
- Native loop_run/status/why and their CLI/HTTP/UDS/Web consumers retain the same tool IDs,
  routes, DTOs, terminal enums and configuration keys. This restores authored behavior;
  no compatibility shim, schema migration or historical run rewrite is required.
- Existing generation/gate hook dispatch and scoped workspace/profile readers remain the
  owners. No extension SDK or config shape changes. Stored output payloads continue through
  the existing hydration path; no new persistence or cross-workspace lookup is introduced.
- Site guardrail guidance and official skills/compozy/references/loops.md retain the same
  contract. Clarify initial in-body routing and repeated-blocker precedence there. QA owner:
  LP-003, LP-revise-repair-context and the two gate-routing bug records in the owning report.
  Existing coordinator suites own the invariants; real command-gate runs own replay evidence.


## Desktop restoration readiness and shortcut verification (2026-10-06)

- Web waits for existing window-manager configuration before exposing restored desktops,
  preventing a transient empty composer from delaying restored frames. Internal projection
  only: native tools, CLI/HTTP/UDS contracts, extensibility/hooks/configuration, workspace
  isolation and persisted layouts are unchanged. No migration or compatibility shim.
- Electron changes only the packaged test's native-focus precondition; production security
  and shortcut behavior remain unchanged. Official skills and public site documentation
  require no changes.
- QA owners: ET-web-desktop-shell-lifecycle (E2E-023) and
  ET-electron-session-copy-debug (E2E-034). Evidence and verification limits are recorded
  in `docs/qa/reports/2026-10-05-dependency-upgrades.md`.


## Loop-record navigation verification (2026-10-06)

Verification only: the existing Tasks E2E now observes the rendered Loop detail
before returning. Native tools, extensibility/hooks/configuration, workspace data
isolation, public Web behavior, docs contracts and official skills are unchanged.
No migration or release note is needed. QA owner: TA-web-tasks-calm-default-reveal.

## Terminal fixture verification (2026-10-06)

Verification only: the existing interactive CLI test peer answers required DA1
queries, and the alternate-screen fixture builds before entering the isolated home.
Production native tools, public surfaces, extensibility/hooks/configuration, workspace
data isolation, Web behavior and official skills are unchanged. No migration or
release note is needed. Existing terminal E2Es own the invariants; QA slices are
ET-terminal-cli-public-contract and ET-terminal-stream-resilience. Evidence and
remaining verification are in `docs/qa/reports/2026-10-05-dependency-upgrades.md`.

## Profile recovery guidance during registration retries (2026-10-06)

The Web client retains its last registration failure while a retry is in flight,
clearing it after success or rebinding the workspace/profile. Native tools, CLI/HTTP/UDS
routes and DTOs, hooks/extensions/configuration, persisted data and workspace/profile
isolation are unchanged. No compatibility adapter or migration is required. Official
skills/compozy and site contracts remain accurate; the release note explains the visible
repair. Owner: ET-profile-operations-recovery and the existing registration hook suite;
evidence: `docs/qa/reports/2026-10-05-dependency-upgrades.md`.

## SQLite commit acknowledgement (2026-10-06)

The shared write boundary checks cancellation after the existing mutation authorization fence,
then finishes COMMIT without caller cancellation, matching driver transaction semantics.
Successful writes retain their success acknowledgement instead of being retried as deadline
failures. Native tools, CLI/HTTP/UDS and Web consumers benefit without DTO, tool ID, hook,
extension SDK or configuration changes. Workspace/profile scoping and persisted schemas stay
unchanged; no migration, compatibility adapter or official skill/site rewrite is needed.
The roster read E2E now owns a cancellation-driven retry fixture; the separate two-second
node-timeout E2E remains unchanged. Owners: TestExecuteWrite, TestDaemonToolEventSink,
LP-run-read-agent-journey and ET-skill-view-actionable-errors.
Evidence is recorded in docs/qa/reports/2026-10-05-dependency-upgrades.md.

## Windows lifecycle and desktop text menus — 2026-10-10

Owner: branch `fix/windows-desktop-issues`; issues #717–#721, #698, #699.
Native tools and CLI/HTTP/UDS shapes are unchanged. Session list/status projections
read registered workspace roots without resolving runtime resources; create/resume
still use complete resolution. No timed cache or cross-workspace state is added.
Windows update locks keep process-owner metadata in `update.lock.owner`, following
the daemon PID sidecar convention; exclusive locking stays on `update.lock`.
Rooted writes request mutation access only to their target directory while keeping
handle-relative no-follow traversal. Session deletion retains the family lease and
directory capability, closes the descendant database handle for Windows renames,
and rebinds the same database identity and owner afterward. Tombstone cleanup
closes the database before directory removal. Bound tree removal acquires a write-capable
handle for the same directory identity and opens nested directories for mutation,
so Windows can flush each deletion without weakening durability checks. SQLite schemas and user data do not
change. The icon catalog accepts LF and CRLF source checkouts.

Desktop adds native editing/link menus, spelling suggestions, dictionary additions,
and multilingual spelling settings. Optional `spellcheck.enabled` and
`spellcheck.languages` fields extend `desktop-window.json`; its decoder accepts
existing files losslessly. Electron owns dictionary storage and macOS owns native
language selection. These are shell preferences, not daemon config or extension
contracts. Extensibility/hooks and official `skills/compozy/` are unchanged because
there are no new agent operations. Web custom menus remain renderer-owned; browser
behavior is unchanged. Operator docs cover the desktop preferences. QA owners are
APP-desktop-native-edit-shortcuts, ET-profile-identity-appearance-catalogs,
RT-session-delete-owned-history, and TA-daemon-lifecycle-command-guard; native
Windows evidence and packaged desktop evidence must be recorded before delivery.



## Bundled spec-cycle portability — issue #736 (2026-10-16)

Owner: `fix/issue-736-spec-cycle-skills`. The spec-cycle 0.5.1 instruction payload
replaces missing preflight/review dependencies with a language-neutral inline
self-check and optional available reviewer. Templates use the target project's
compatibility, design, vocabulary, and component authorities. Delivery/review
instructions and rebase helpers no longer require repository-only skills or paths.
All shipped skills, references, agents and loops in spec-cycle and open-design
were audited; connectivity/tailscale and forge/github ship no such resources.

Native tool IDs and schemas, CLI/HTTP/UDS, hooks, config, Web, workspace/profile
isolation and persisted user data are unchanged. SD-013: this repairs extension
instruction content without removing a public skill or changing authored task
shapes; no migration or compatibility shim. The nine-skill catalog stays stable.
The internal create-spec/create-tasks/final-verify variants remain separate under
`scripts/postinstall.sh`; the shared execute-task copy inherits the portable edit.
Official `skills/compozy/` and site API contracts stay accurate. The site review-and-fix example mirrors the corrected shipped Loop definition.

Owning checks: embedded spec-cycle product-contract suite, real materialization
and managed-install update, dependency closure, and installed shell helper
execution in a foreign Git repository. QA owner: `ET-spec-cycle-skill-bundle`.
Heavy daemon/provider-driven walks and full gates are CI-owned by maintainer
instruction; targeted checks do not establish provider-authored spec quality.






## Session attachment image previews — issue #738 (2026-10-16)

- Web composer and transcript images open an accessible, dismissible preview inside the
  session using the existing @compozy/ui Dialog. The transcript trigger no longer links
  the Electron/browser app window to the attachment bytes route. Close, Escape and
  backdrop dismissal return focus to the initiating control, including OS-window portals.
- Native tools, CLI, HTTP/UDS attachment routes/DTOs, configuration, extensions/hooks and
  the assistant-ui attachment runtime are unchanged. Existing workspace/session-scoped
  URLs remain authoritative; no new cache, persistence or cross-workspace read is added.
- SD-013 regime: internal Web composition only, with no persisted shape change, migration,
  public compatibility shim or removal window. Official skills/compozy/ and packages/site
  contracts need no update. QA owner: ET-session-attachment-paste-reload; the existing
  SessionThread suite owns preview behavior. Heavy delivery gates run only in CI by
  maintainer instruction; rendered evidence uses isolated Storybook, not a daemon lab.


Issue #738 follow-up: non-image attachment cards request a filename-preserving download,
with a separate browsing context as a fallback. The Electron navigation-policy owner now
rejects same-origin `/api` documents (including scoped attachment bytes and encoded paths)
while retaining SPA routes and the existing external-link policy. This is an internal
renderer/shell fix; native tool/HTTP/UDS/config/hook/skill contracts and user state do not
change. The existing desktop navigation-policy suite owns the additional guard; the
browser walk verifies TXT/PDF downloads without unloading the session.


## Issue #751 — subagent drill-in E2E readiness (2026-10-16)

Owner: `fix/issue-751-e2e-004-main`. Main CI run `38359736994` clicked the visible
queued card container before its roster supplied the child session to the UI;
the Playwright trace shows a static `role="group"` at `call@6196`, not an open
button. E2E-004 now targets the accessible `Open <title>` button for ordinary
and modifier clicks, waiting for the rendered navigation affordance. The
child-window, origin-divider, composer, return-to-parent and second-window
assertions remain intact. Owning suite: `web/e2e/__tests__/subagents.spec.ts`;
QA scenario: `ET-web-subagent-card` drill-in (E2E-004).

Product rule: a card without a confirmed child session does not navigate. The
existing UT-W16 wiring case now starts with a queued delegated card without a
child, confirms that clicking cannot navigate, then updates the live roster
cache and verifies ordinary/modifier navigation without reload or remount.
The existing live-tail suite owns `subagent_updated` delivery into that cache.

This changes test synchronization only. Native tools, CLI, HTTP/UDS, config,
extensions/hooks, workspace/profile isolation, persisted user state, Web
behavior, official `skills/compozy/` and site docs are unchanged. SD-013:
internal test code; no compatibility shim or migration. Heavy validation is
delegated to PR CI per maintainer instruction; no local daemon lab is started.

## Issue #747 — Goal origin identity after runtime binding — 2026-10-16

Owner: `fix/issue-747-goal-origin-profile`.

Goal admission now validates the immutable creation witness independently of the
session's mutable runtime provider. Logical creation records the configured
provider; the first prompt may bind another provider, and later prompts may replace
it. Those supported transitions must not invalidate the unchanged creation witness.
Creation-profile reference, policy digest, workspace, agent, active-session state,
caller lineage and store-transaction creation-digest checks remain enforced.

CLI `session goal`, HTTP/UDS Goal commands and native `compozy__goal_control` share
this correction. Their schemas, status codes and existing
`goal_origin_profile_unavailable` reason remain compatible. Failure logs add a
fixed `check` label plus workspace/session correlation IDs; they contain no profile
payload, provider command, prompt overlay, credentials or secrets. No SQLite shape,
config, user data, extension/hook contract or workspace ownership changes. No
migration or compatibility shim is needed under SD-013. Web benefits through the
same service without renderer changes. Official `skills/compozy/` already documents
immutable creation identity and per-run runtime selection; no skill or site API
reference update is needed. QA owner: `docs/qa/scenarios/GL-001.md`.

Validation uses the existing daemon Goal command lifecycle suite with real SQLite,
including cross-provider set/replace, invalid-provider rejection without Run
creation and immutable identity readback. The existing Session Manager lifecycle
suite also verifies logical creation with the agent default, initial binding to
another provider, process replacement, persisted witness retention and rejection
of an unresolved provider without changing the accepted process. Existing
managed-runtime borrowed-origin integration coverage, full gates and broad
end-to-end runs are delegated to PR CI per maintainer instruction.

## Issue #737 — Tailscale HTTPS browser origin forwarding (2026-10-16)

Owner: `fix/issue-737-tailscale-origin`, PR #743. The bundled provider uses an HTTP reverse
proxy after TLS termination, replaces client forwarding headers with its HTTPS scheme and
original Host, and rejects authorities other than its advertised endpoint. The private
verification relay remains TCP with the existing end-to-end TLS/challenge proof. Forwarded
schemes are trusted only by gateway-tier HTTP listeners from actual IP loopback peers;
foreign origins and mismatched ports remain forbidden. Device pairing/authentication remains
mandatory. No CLI verb/output, HTTP/UDS route/DTO, native tool ID, SDK/provider wire shape,
hook or config key changes. Workspace/profile ownership, stored data and credentials retain
their existing boundaries; no migration, compatibility alias or deprecation is required.

The existing Web pairing and module requests now pass same-origin checks; no React or visual
surface changes. Official `skills/compozy/` commands and gateway guidance remain accurate.
Site Tailscale docs explain the advertised URL and pairing response. QA owner:
`RT-connectivity-provider-route`, with focused socket/TLS/SQLite evidence and external-tailnet
limits in `docs/qa/reports/2026-10-16-issue-737-tailscale-origin.md`.

Provider health degrades only for listener/upstream dial failures; individual request errors
and client cancellation do not withdraw the route. Long-poll responses allow the 30-minute SessionWait maximum plus a one-minute header
settlement margin, while client writes retain renewed inactivity deadlines, including hijacked
WebSockets. Existing provider and HTTP middleware/pairing suites own these invariants.

## Issue #739 — Loop action claim ownership and recovery

The daemon retries SQLite claim persistence before executing an action. The task store applies
its existing daemon-owner settlement guard to lease release and block-and-release, preventing a
bound worker from clearing the claim while its provider continues. Force failure commits the
Loop node failure and canonical failure event with the task run, then publishes the terminal hook
that wakes its coordinator.
Terminal hooks recover profile identity from the owning task; sessionless mechanical/coordinator
runs have no terminal-session resource to release.

CLI and HTTP/UDS keep their verbs, routes and DTOs. Native `compozy__task_run_release` and the
session-bound block path now enforce the existing Loop ownership contract; ordinary agent-owned
leases still release normally. Extension terminal hooks retain their shapes and now receive the
owning profile. No config, schema, migration, generated contract, workspace boundary or Web
renderer changes. SD-013: lossless user state, stable public shapes and an authorization bug fix;
no compatibility shim or removal release is needed. Official skill:
`skills/compozy/references/loops.md`; public docs:
`packages/site/content/docs/autonomy/task-runs-and-leases.mdx`. QA owner:
`TA-loop-worker-exclusive-dispatch`; targeted real-SQLite evidence is recorded in the issue report.

## Issue #746 — Stable session-list sorting

- Owner: `fix/issue-746-session-sort-stable`. Shell sort adds `created` and `name`, defaulting only
  unset preferences to `created`. Explicit persisted activity/attention choices are retained; no
  state shape changes, migration, deletion, or compatibility shim. SD-013 regimes 1/2 preserved.
- HTTP/UDS `/api/sessions`, CLI `session list --sort`, and native `compozy__session_list` add `name`;
  existing `created` and all existing public defaults/orders remain unchanged. Name is visible-title
  Unicode lowercase ascending, creation time descending, ID descending. Opaque cursors retain version
  2 for existing sorts and add an optional name anchor bound to the query fingerprint.
- Settings shell DTO/OpenAPI/generated clients add both values; config validation/defaults and
  global-only persistence remain daemon-owned. No extensions, hooks, credentials, or isolation rules
  change. Filtering/profile/workspace scope still precedes ordering and the page cut.
- Web menu exposes four choices. The hierarchy preserves catalog order for nested children; no
  client sorting or activity-based fallback is added. All-workspace groups request the same sort.
- Official `skills/compozy/references/runtime-operations.md`, site config/CLI docs, and
  `RT-web-session-attention-sort` QA scenario co-ship. Targeted tests cover config overlays, real
  SQLite + active overlay pagination, Unicode/ties/search, menu selection and nested row stability.
- The first automatic title after a session's first turn is a rename boundary: Name may reposition
  the row once, whereas Created ignores title changes. Pointer overlays distinguish an absent sort
  from an explicit persisted value; serialized old defaults are preserved as explicit values.
- Heavy gates/whole-app QA are CI-owned by explicit maintainer instruction for this assignment.

## Provider catalog refresh failures — issue #740

The shared source-status projection adds optional `failure_reason` (`auth_required`,
`timeout`, or `refresh_failed`) for failed sources. CLI JSON/JSONL/TOON, HTTP/UDS,
native `compozy__provider_models_status`/`refresh`, and extension Host API reuse
this projection; generated OpenAPI and Go/TypeScript/Web contracts co-ship.
Existing `last_error` diagnostics and HTTP statuses remain compatible (SD-013
regime 2, additive). Human CLI and Web use calm guidance instead of subprocess
text. The session selector attributes discovery failures to their provider while
keeping other providers and cached/curated models usable. Settings reports the
same reason. No SQLite/config migration, hook, extension permission, or cache-scope
change; existing profile/workspace execution boundaries remain authoritative.
Official runtime skill references and the site model-catalog guide explain status
classification. QA: `RT-model-catalog-cold-open`; rendered Storybook evidence and
targeted suites are recorded in the issue PR. Heavy gates are CI-owned.
## Issue #750 — Queued inputs before prepared Goal prompts

- **Owner:** issue #750, branch `fix/issue-750-goal-queue-starvation`.
- **Cause and policy:** a Goal can prepare a durable prompt during an existing turn. Its older
  enqueue time allowed it to win FIFO over later admitted input at that turn's boundary. The unified
  selector now drains eligible public inputs before a prepared Goal, preserving interrupt,
  priority and FIFO ordering within a finite public batch. The first claim durably freezes its
  maximum admitted rowid; later arrivals follow one Goal prompt, preventing livelock. Queue mode
  never interrupts a long active turn; urgent guidance uses fenced steer or interrupt.
- **Native tools / CLI / HTTP / UDS:** queued `compozy__session_prompt` inputs, operator prompts and
  `prompt-reply:` wakes receive the same ordering. Existing queue/status positions and counts remain
  public-only. No IDs, routes, DTOs, command grammar, error codes or configuration keys change.
- **Goal / reply ownership:** the existing managed claim, budget checks, binding/control fences,
  work-turn accounting, reply-watch admission and atomic wake handoff remain authoritative. Public
  input turns do not consume Goal work turns. The selector reads persisted queue state on resume;
  the nullable batch boundary survives restart without an in-memory fairness cursor.
- **Extensibility / hooks / config:** existing synthetic wakes share the ordering; no extension SDK,
  hook payload, permission, provider or configuration changes.
- **Isolation / compatibility:** selection stays scoped to the exact session and current input
  generation. Profile/workspace admission and origin authority are unchanged. SD-013 public behavior
  bug fix with unchanged public shapes. Append-only migration 00137 adds one nullable integer
  boundary without backfill; Atlas/sqlc own the generated artifacts. Existing queue rows and user
  data survive migration and reopen; no public compatibility shim is needed.
- **Official skill / Web / site docs:** document ordering in `skills/compozy/references/loops.md`
  and the session messaging reference, plus the site's Goal guide. Web observes the corrected queue
  dispatch through existing session events; no React changes or visual evidence required.
- **QA / validation:** update RT-session-message-origin, RT-session-message-reply and GL-015.
  The existing managed-runtime integration suite owns deterministic real-SQLite admission, reply
  wake priority/deduplication and Goal state/accounting coverage. Heavy gates, full E2E and labs are
  CI-owned by explicit maintainer instruction; targeted race checks run locally. The existing
  global queue suite covers finite batches with concurrent admissions/reopen; the global migration
  suite covers retained queue state. The reported Needs-you badge comes from loop_run quarantine
  supervision, not queue backlog, and remains outside this scheduling fix.

## Issue 742 — Session message cards for real providers — 2026-10-16

Owner: branch `fix/issue-742-session-message-cards`; issue #742 (regression of #722).
`compozy__session_prompt` input, output, and errors are unchanged. Its transcript card part
(`data-compozy-session-message`, `transcript.UISessionMessagePayload`) keeps its shape and now
reads the recorded provider forms: Claude's streamed arguments and string `raw_output`, and
Codex's MCP `{server, tool, arguments}` envelope with a result that names no tool. A part is
projected only once the call names its target, so no part without `target_session_id` reaches
clients. The composer prompt stream folds each turn's events through
`transcript.SessionMessageCards`, matching the transcript entry.

User state (SD-013): the materialized transcript projection moves from version 2 to 3. Opening a
session database reprojects only the assistant entries that hold a `compozy__session_prompt` call,
following the #670 whitespace upgrade; the event ledger is unchanged and remains authoritative. The
upgrade runs once per session database, in one write transaction that records the version last, so
a rerun or an interrupted run reprojects the same entries from the ledger without duplicating or
dropping a card. As with #670, an older runtime treats a version 3 projection as incompatible
(ahead failure, explicit).

HTTP: every listener that serves the Web (local, private tier, public operator) sends
`Cache-Control: no-cache` for the SPA shell and unversioned public files, and
`public, max-age=31536000, immutable` for Vite-fingerprinted `assets/` files. Routes, DTOs, OpenAPI, CLI, config, hooks,
extension contracts, and native tool descriptors are unchanged, so the official
`skills/compozy/` and `packages/site` docs need no update. Desktop loads the shell with
`pragma: no-cache`, so a shell cached by an older runtime is skipped after an update. Web never
draws a raw data row for a session-message part it cannot name, and a call split across two
assistant messages by a queued prompt draws one card. Workspace isolation is unchanged: the
upgrade runs per session database. QA owners: ET-web-session-message-card and
APP-desktop-runtime-bundle-coherence.

## Issue #756 — daemon-owned verification session visibility

- Native tools, CLI, HTTP/UDS: public session catalogs omit `system` sessions whose immutable creation policy has `runtime_mode=verdict-only` when no type is selected; existing explicit `type=system` / `--type system` retains audit access. The filter applies to active overlays, durable pages, totals and facets before pagination. Direct ID/history reads remain available.
- Goals: judge creation carries the bound Goal session as informational provenance; ordinary Loop gates use their origin. No spawn governance is granted. The Goal disclosure provides an explicit, paginated verification-session audit with transcript links, coordinated by a session hook and refreshed through the existing catalog stream rather than fixed polling.
- Attention: verdict-only system sessions do not emit operator attention catalog events or contribute to default attention counts/bell candidates. Durable lifecycle events, hooks and owning work outcomes remain authoritative.
- Shutdown: completed/owner-released idle sessions ask the driver to close the process directly and verify exit; active turns and failed termination retain cancellation/escalation behavior.
- SD-013: no persisted shape change or destructive migration. Historical verdict-only system rows are filtered from their existing creation policy at read time. Public flags, routes, DTO shapes, hooks and tool IDs remain compatible; the intentional default population correction has an existing explicit audit selector. No config, extension SDK, permission or provider routing change. Profile/workspace predicates remain server-owned.
- Web/docs/official skill: Goal audit UI, Goal/session-list QA scenarios, site Goal guide and `skills/compozy/` runtime/Loop guidance co-ship. Heavy validation is delegated to exact-head PR CI per maintainer instruction; targeted local suites and rendered evidence are recorded in the PR.


Issue #756 system-session inventory: Loop/Goal judges (`loop_runtime_adapters.go`) force verdict-only/deny-all. Managed Loop/Goal workers (`loop_managed_binding_profile.go`), task workers (`task_session_bridge.go`), scheduler role workers (`task_role_sessions.go`), task reviewers (`review_router_create.go`), automations (`automation/dispatch_context.go`) and extension-created sessions (`extension/host_api_sessions.go`) also use system type and may require operator action; they remain visible. Heartbeat reuses its bound session; coordinator/spawned sessions use separate types; auto-title is already excluded by spawn role. Visibility therefore uses existing immutable `runtime_mode=verdict-only`, not type alone or a name heuristic. It is derived in bounded catalog projections; no stored shape changes. Judge lineage has no subagent spawn role, and the viewed-session path must not reveal it as a child/chip.

## Session row provider mark — 2026-10-16

Owner: branch `feat/issue-754-session-provider-logo`; issue #754.
Every session row in the shared Web list (window sidebar, sessions modal, nested
children, revealed subagents, all-workspaces groups) leads its sub line with the
provider mark of `runtime.effective.provider`, drawn from `providerKindIconRegistry`
in neutral ink. The row's accessible name and the mark's tooltip read `Provider · Model`
in the runtime selector's display names, from the same cached `/api/providers` and
`/api/model-catalog/models` reads (wire id where the catalog has none); the glyph is
not a tab stop and the tooltip also opens on the row's keyboard focus. A session that
has never bound a runtime renders no mark. The sub line now runs under the time
column, so the mark costs no attention word. Data comes from the existing list
payload and the catalog stream's `upserted` re-read, so continue, fork, and process
replacement repaint the mark with no per-row request. Web-only (internal regime):
HTTP/UDS DTOs, OpenAPI, CLI, native tools, hooks, extensibility, configuration keys,
persisted state, and official `skills/compozy/` are unchanged; no migration or
compatibility adapter is needed. Workspace/profile isolation is unaffected (the row
renders its own payload). No site documentation changes are needed. QA owner:
`ET-web-session-sidebar-threads`; automated owner: the `SessionList provider marks`
suite in `web/src/systems/session/components/__tests__/session-list.test.tsx`.


## Post-merge runtime selector repair — 2026-10-16

Owner: `fix/main-ci-after-merges`; main CI run 38936400681; originating PR #745.
The Web runtime selector keeps provider discovery guidance in a bounded scroll region
so multiple failures cannot collapse the model list or intercept model clicks. All
provider guidance and keyboard/model/reasoning behavior remain available. Sidebar
Storybook catalog fixtures move unchanged into a helper to satisfy the source-size
limit after #758/#759. Internal Web-only changes: no native tool, CLI, HTTP/UDS,
hook/extensibility/configuration, persisted-state, workspace/profile-isolation,
official skill, or site documentation contract changes. QA owner:
`RT-model-catalog-cold-open`; regression owner: the rendered `ProviderAuthRequired`
story plus the existing session provider override E2E journeys.


## Session-list connection warnings — issue #767 — 2026-10-16

Owner: branch `fix/issue-767-false-disconnected-banner`; issue #767.
The window sidebar used the composer transport guard, which immediately reports reconnecting
(`waiting-reconnect`, or `connecting` with a retained live timestamp) as disconnected. It now
reuses the existing 2-second transport-feedback grace. The sessions modal's catalog owner waits
10 seconds across reconnect attempts before reporting stale, clears on open/valid events, and
cancels its timer on teardown. Disabled/connecting/loading states are not connection failures.
Superseded catalog reads keep TanStack cancellation semantics; actual query failures stay visible.

- Web: sidebar and sessions modal only; no new polling, query, dependency, or retry path.
- Native tools, CLI, HTTP/UDS DTOs, hooks, extensions, config and official `skills/compozy/`: unchanged.
- Workspace/profile isolation: existing scoped keys, stream URLs and generation fences remain authoritative.
- User state/migrations: none. Public compatibility: unchanged. Site docs: no public contract change.
- QA: `ET-web-session-sidebar-threads` and `ET-web-sessions-catalog-modal`; targeted hook regressions,
  real local frontend walkthrough and rendered browser fault-injection evidence. Heavy gates run only in CI.

## Issue #766 — background native subagents and the composer subagents control

Owner: branch `fix/issue-766-subagent-status-indicator`; issue #766.

- Runtime: a Claude Agent/Task call that runs in the background returns a launch receipt at once.
  The ACP layer lifts claude-agent-acp's PostToolUse marker (`_meta.claudeCode.toolResponse`
  `status: "async_launched"` / `isAsync: true`) and stamps it on that tool result; the session
  layer also reads the launch input `run_in_background: true`. The receipt no longer settles the
  provider-native row: it stays `running`/`working`. claude-agent-acp holds the prompt response
  until every background subagent of the turn has settled and reports each outcome only to the
  model, so the turn's non-canceled `done` completes those rows with `result: null`. Native tool
  events are now ingested on the persistence path (when the event is recorded) instead of the
  prompt-delivery pump, so ingestion and the `done` handling run on the goroutine that settles the
  turn, in ledger order, whatever a slow prompt consumer does. Canceled turns, parent stops and boot
  recovery still settle them `interrupted`. Foreground calls keep settling on their result.
  Codex's own collab subagents are still not recorded as provider-native rows (unchanged).
- Native tools, CLI, HTTP/UDS: `compozy__subagent_status`, `compozy session subagents`, and the
  subagent routes keep their shapes; background provider-native rows now read `running` until the
  turn ends and then `completed` without a result. The `subagent.settled` hook fires at that later
  point with the same payload shape. Session events gain an optional `provider_tool_async` field on
  the launch result (additive, omitted otherwise).
- Persisted state (SD-013): no SQLite schema change or migration. Rows written before this change
  that settled on a launch receipt keep their recorded status and result; they are settled history
  and are not rewritten from prose. The event-ledger field is additive and older readers ignore it.
- Web: the composer toolbar adds `SessionComposerSubagents` after the context ring and before the
  attach button — a quiet icon while nothing runs, the subagent avatar's live dot plus the live
  count while subagents work — and a `@compozy/ui` Popover that hosts the inspector's roster rows
  (`SubagentRoster`, extracted from the inspector section and shared). The inspector section stays:
  the inspector is closed by default, and the sidebar chip and transcript group "and N more" land on
  it. The roster hook gains `coldRead` so an always-mounted host reads only the stream roster until
  the session reports subagents or the popover opens.
- Workspace/profile isolation: unchanged; rows stay scoped to their parent session and workspace.
- Official skill and docs: `skills/compozy/references/native-tools.md`, the site subagents guide,
  `COPY.md` Subagent Terms, and QA scenarios `ET-web-native-subagent` and `ET-web-subagent-card`
  co-ship. Automated owners: `TestClaudeAgentSubagentContract`, `TestNativeSubagentEventFromStored`,
  `TestSubagentNativeLifecycle`, IT-020 `TestSubagentNativeDaemonIntegration`, and the
  `SubagentComposerControl`, composer-placement, and composer-control wiring web tests.

## Daemon idle cost and Goal liveness — issues #762, #763, #764, #765 (2026-10-16)

Owner: branch `daemon-cpu-attention`.
- #763 Goal liveness: the Goal executor reports its bound session through the new liveness-only
  action port (`loop.ReportActionLivenessSession`). The action heartbeat uses that session's activity
  as evidence, so a working Goal no longer raises `silence` or a false session `needs-attention`. It
  binds no `task_runs.session_id` and adds no confirmed-death resume for Goal segments. Persisted
  false `silence` flags clear on the next evidence through the existing path. For every action
  node, evidence now requires session activity newer than the last observation or an in-flight
  tool, and a detected stall removes it. A session that stays alive without new activity therefore
  still reaches its silence window instead of renewing liveness from a stale timestamp.
- #762 hosted MCP: the projection stream (`/internal/hosted-mcp/projection/stream`, UDS) calls
  `HostedService.StreamProjection`. Without an authoritative generation (always today, because native
  availability carries none), it reuses the bind's last projection for at most 1s unless the daemon
  projection epoch advanced (dispatch, catalog, settings). One-shot `Projection` reads stay fresh. The
  wire payload, digest and SSE events are unchanged. Native tool availability flips reach agents
  within about 1s instead of 100ms.
- #764 usage reads: `session.Manager.Compactions` reads only compaction, compaction-fired, usage and
  done rows instead of the whole history, and returns early when a session has no compaction marker.
  This lowers the cost of `/usage` and `/usage/turns` for large sessions. Markers are read after the
  usage rows, so a compaction appended between reads cannot lend its usage to an earlier one. The attention bell's
  per-workspace inbox fan-out is unchanged and stays open on #764.
- #765 session WAL: the writer keeps its PASSIVE checkpoint every 128 writes. Once it has been idle
  for 1s after writes, it checkpoints and truncates a WAL above 16MB, letting readers delay that
  idle-only truncation by at most 200ms, and retries a deferred truncation with 1s–30s idle-gated
  backoff. Truncation never runs inside a write burst, so it adds no writer stall there.
  `store.CheckpointTruncateConnection` exposes the existing busy-aware TRUNCATE on an acquired
  connection.
- SD-013: no persisted shape, migration, config key, CLI, HTTP/UDS DTO, hook, extension SDK or
  native tool change. Workspace/profile isolation is unchanged. Official `skills/compozy/` and
  `packages/site` need no update; behavior only becomes accurate (no false attention) and cheaper.
  QA owner: `TA-action-run-liveness`.


## Terminal background progress — issue #774 — 2026-10-17

Owner: branch `fix/issue-774-terminal-workspace-stall`.

- Runtime: PTY output is always drained independently of viewer ACKs. Existing bounded ACK/drop
  queues, demotion, GAP, snapshot and replay remain. Removed internal Group wait coordination.
  Preserve ATTACHED before overflow GAPs, and emit replay demotion events without reacquiring
  the session lock.
- Web: writable and read-only browser attachments use the existing drop flow; hidden, suspended,
  minimized and stale renderers cannot pause the process. Input rights and resize votes remain
  controlled by attach mode. Obsolete browser ACK bookkeeping is removed with all consumers.
  Render and snapshot-tail buffers are bounded at 1 MiB or 1,024 frames; overflow requests a current snapshot
  without throttling the PTY. Input stays gated through recovery, including pending replay.
  Repeated server queue trims merge undelivered GAP ranges and byte counts.
- Native tools/CLI/HTTP/UDS: `terminal_read` and `terminal_wait` observe background progress. Existing
  `flow=ack` clients remain accepted with bounded queues; no request/frame/DTO shape changes.
  Canceled terminal requests are classified as 499 using the existing `api_error` envelope.
- Hooks/extensibility/config: no new hook, SDK shape, setting, permission, dependency or timer.
- Compatibility/user state: no persisted layout, workspace-file or SQLite changes, no migration.
  Profile/workspace authorization and retained history bounds remain authoritative.
- Official `skills/compozy/`: existing detach/closed-browser process-lifetime guidance remains true;
  no native invocation contract changes. Site documentation needs no changed command or shape.
- QA: `ET-terminal-stream-resilience` owns workspace-switch, hidden-view and recovery checks.
  Evidence is tracked in `docs/qa/reports/2026-10-17-issue-774-terminal-workspace-stall.md`.

## Issue #782 — hung-turn watchdog and silent idle runtime release (2026-10-17)

Owner: branch `fix/silent-idle-session-reclaim`; issue #782.

- Runtime: `session.supervision.quiet_after`/`stop_grace` become a hung-turn watchdog. Silence
  accrues only while a turn is in flight and waiting on the agent; an idle session (no turn in
  flight) or a turn blocked on a pending permission/clarify request never warns or stops for
  inactivity, and a quiet warning clears when the turn ends. The in-flight path is unchanged:
  `session.supervision_warning`, the stop ladder with cause `inactivity`,
  `session.supervision_stopped`, `stop_reason: "timeout"`/`stop_detail: "inactivity"`, task
  recovery, Loop death-resume and reply-wake. A new idle runtime release stops the agent process of
  an idle session with no work signal, no unknown source, no pending interaction, and ACP
  `session/load` support after `session.supervision.idle_release_after`. The session stays
  `active`, `runtime.status: "unbound"`, keeps transcript and ACP session id, and the next prompt
  from any surface rebinds through `session/load`, falling back to bounded transcript replay, or
  binds a newly selected route with the transcript. An unclean daemon exit while released boots the
  session `stopped`/`shutdown` with detail "daemon exited while the idle session runtime was
  released"; a later prompt resumes it.
- Native tools, CLI, HTTP/UDS: no new tool or route; session describe/status/resource fields keep
  their shapes. `runtime.status: "unbound"` on an active session now also means a released
  runtime, and `supervision.quiet_warning` appears only during in-flight turns.
- Extensibility/hooks/config (SD-013, additive): new key `session.supervision.idle_release_after`
  (duration, default `30m`, zero or positive, `0` disables), readable/writable through config
  get/set and `compozy__config_*`. A release dispatches no `session.post_stop` hook; the
  process-level `agent.stopped` hook fires as for any runtime replacement. Inactivity stops, and the hooks that follow them, now happen only for
  in-flight turns. No persisted schema change or migration; the released shape is the existing
  active/unbound metadata.
- Workspace/profile isolation: unchanged.
- Web: the window-level quiet warning notice ("Quiet for … This session stops in …", Stop now) is
  removed; a quiet in-flight turn adds a muted "quiet for …" segment to the working status line.
  Released sessions render as ordinary idle sessions. Historic inactivity stops keep "Stopped after
  … · no work for …".
- Official skill and docs: `skills/compozy/references/runtime-operations.md`, `native-tools.md`,
  `loops.md`, `tasks-and-orchestration.md`; site `sessions/lifecycle`, `sessions/health`,
  `sessions/events` (stale `runtime_warning`/legacy-key text corrected), `sessions/orchestration`,
  `agents/heartbeat`, and `configuration/config-toml`. QA scenarios `RT-session-native-stop`
  (supervision branch rewritten, idle-release branch added, re-walk required) and
  `RT-session-message-reply` (step 11).

## Settings "Pause idle agents after" drives idle runtime release (2026-10-17)

Owner: branch `fix/settings-idle-release-control`, stacked on #787; issue #782.

- Runtime: unchanged. The Settings → General control that wrote the unenforced
  `session.limits.timeout` now writes `session.supervision.idle_release_after` (restart-required
  under the existing `session.*` lifecycle rule).
- HTTP/UDS (SD-013 regime 2, additive + deprecate N→N+1): `SettingsGeneralConfigPayload` gains
  optional `idle_release_after` (Go duration, zero or positive; omitted on PATCH keeps the current
  value; always returned on GET). `session_timeout` keeps its required shape and its meaning
  (`session.limits.timeout`), is marked `deprecated` in OpenAPI, and a PATCH carrying a non-zero
  value returns `Warning: 299 compozy "... use idle_release_after; removed in v0.5.0"`. Delete
  target v0.5.0: the `session_timeout` DTO field, its decoder/encoder, and the Warning header.
- Config (SD-013 regime 2, deprecate N→N+1): `session.limits.timeout` stays readable/writable
  through `config get/set` and `compozy__config_*`; a non-zero value logs a load-time
  deprecation warning. Delete target v0.5.0: the key, `SessionLimitsConfig`, its overlay, CLI and
  tool-surface entries. No persisted schema change or migration.
- Native tools/CLI/hooks/extensions: no shape change. Workspace/profile isolation: unchanged.
- Web (regime 3): row label "Pause idle agents after", test id
  `settings-page-general-idle-release-input`, presets Never/15m/30m/1h/4h/1d plus the configured
  value as-is; E2E selectors and the settings transport spec follow the new field and key.
- Official skill and docs: `skills/compozy/references/configuration.md` (new Idle Session
  Settings section), `runtime-operations.md`; site `configuration/config-toml`,
  `sessions/lifecycle`. QA scenario `MS-025` (re-walk required for the renamed control).


## Issue #760 — Session messaging for long orchestrations

- **Owner:** issue #760, branch `fix/issue-760-session-messaging-delivery`.
- **Cause and policy:** a real 10-executor run showed queued agent messages never reaching long-turn
  targets, agents outranking the operator, one turn per message, a hop limit that measured chat length,
  and guidance that taught the failing paths. The queue is now operator-first with separate caps and a
  real `queue_position`; agent steer never interrupts; `supersede`, batched dispatch (up to 8) and
  promotion to steer after `queue_promote_after` apply; hops count forwarding only and a per sender→target
  rate budget replaces depth as the flood guard, and a reply wake restores the sender's own hop so
  sequential orchestration never accumulates; `in_reply_to` and a reply-watch TTL make replies explicit,
  and an explicit answer never releases the sender's reply watch (the completion wake still fires).
- **Native tools / CLI / HTTP / UDS:** `compozy__session_prompt` gains `supersede` and `in_reply_to`,
  and its descriptor text explains `mode` and `notify_on_complete` (catalog fixture updated). New typed
  error `message_rate_limited` (HTTP 429); the native tool returns the same detailed message as HTTP
  (limit, window, retry delay). `compozy session prompt` gains `--from-session`, `--in-reply-to`,
  `--supersede`; origin stamping is opt-in, not automatic (`--from-session auto` or an id; inside a
  managed session without the flag it prints a stderr hint and stays operator input) so existing
  scripts keep interrupt, slash commands and operator priority. `--in-reply-to` and `--supersede`
  without a sending session are refused (CLI error; HTTP 400 and native tool `invalid_request`). Identity is a local trusted
  session-ID header: no spoof protection beyond local operator trust. Operator promote of agent rows is
  allowed (edit still `input_agent_authored`). OpenAPI and generated web types co-ship. All additive.
- **Extensibility / hooks / config:** new `[session.messaging]` keys `rate_limit_messages`,
  `rate_limit_window`, `reply_watch_ttl` (default 24h, `0s` never expires) and
  `queue_promote_after`; no hook, extension SDK or permission change; origin gains `in_reply_to`.
- **Isolation / compatibility:** all reads and rate counts are scoped to the exact sender and target
  session; no cross-workspace change. Append-only migration 00138 (with the Atlas/sqlc
  artifacts) widens the reply-watch outcome check (adds `expired`) and the session-input queue schema
  (`origin_class`/`origin_session_id` with lossless backfill, per-sender steer index), copying `rowid`
  so Goal batch cutoffs keep their meaning; existing rows survive. Boot recovery also returns steers
  staged before a restart to delivery (agent steers to the queue, operator steers dispatchable). SD-013: public additions only, behavior fixes inside the
  experimental-free messaging contract; no shim.
- **Official skill / Web / site docs:** `native-tools.md`, `runtime-operations.md` and
  `tasks-and-orchestration.md` carry the queue-vs-steer guidance and supervisor/worker protocol; the
  `cy-orquestrate-issue` skill and executor prompt use the native tool with an orchestrator ID and a
  milestone-only reporting protocol. Web adds the In reply chip, No reply outcome, grouped inbound
  cards, Steer on agent queue rows and attention reasons; site orchestration, config and CLI prompt
  pages and COPY.md §Session Message Terms updated.
- **Review remediation:** promotion runs `input.pre_submit` and only injects messages whose runtime
  matches the live turn; the admission fingerprint includes `supersede` and `in_reply_to` (omitted when
  unset, so older receipts replay unchanged); reverting a reserved promotion reopens its admission;
  Web reply links are keyed by peer session plus message id.
- **QA / validation:** RT-session-message-origin (steps 9–16), RT-session-message-reply (12–13) and
  ET-web-session-message-card.md updated; deterministic regressions run on real SQLite in the owning suites. Heavy gates are CI-owned.


## 2026-10-18 merged-PR review follow-through

- Native tools, extensibility, and hooks: no new ID, DTO, permission, or hook.
  ACP terminal commands use the existing actor ownership to receive the configured
  agent niceness. Human and system terminals retain inherited process priority.
- Config: existing `daemon.load.agent_niceness` now reaches agent-owned terminal
  groups; managed Goal submissions use the existing background admission gate.
  A cancelled admission neither begins durable submission nor calls the driver;
  failed admission retains queued work and reselects with the existing retry path.
- Runtime state and isolation: no schema change. Goal event and cleanup relays
  drain healthy full batches immediately, stopping on failure until another wake.
  Workspace/profile ownership and durable acknowledgement rules are unchanged.
- CLI: ACP consent timeout no longer expires a post-login status probe. Provider
  tests retain exact platform-specific executable checks. The promoted-field
  literal flagged by Greptile compiles with the repository's current Go toolchain;
  no behavioral fix is needed for that language-level finding.
- Official skill and Web/Docs: configuration reference documents agent terminal
  priority, managed Goal admission, full-batch drain, and the 2s fallback sweep.
  The source provider-removal release note now lists `agy` and 15 current providers;
  generated release documents will be refreshed by the release workflow. No Web
  control or generated API contract changes in this follow-through.
- QA: `MS-daemon-host-load-governance`, `MS-background-role-fallback`, and
  `RT-agy-acp-provider` carry the added boundaries. Focused real-process and
  canonical lifecycle suites provide slice evidence; the broader host saturation
  journey is not claimed as complete.


CI follow-through 2026-10-18: the release full-integration runners install ripgrep
through the same Ubuntu-only setup used by preflight, so the existing product
language guard runs instead of exiting 127. Desktop E2E uses the Go harness's
20000–29999 port range and per-process reservations instead of released client
ephemeral ports. No production API, CLI, config, or timeout changes; the existing
cold-start/deep-link scenario owns end-to-end verification.

SDK review follow-through 2026-10-18: Go generation preserves all distinct successful response
shapes and exposes their HTTP status for variant selection. Registry transport metadata chooses
an explicit HTTP URL in HTTP-only Go examples. Node close signals its retained child process
handle and waits for exit, preventing a second home lookup from stopping a replacement.
The experimental compatibility notice names this release rather than an incorrect future version.
No daemon wire schema, permission, native tool ID, configuration, migration, or workspace boundary
changes; Go/Node clients, generated samples, package docs, site docs, and the source release note
co-ship. RT-sdk-go-golden-path and RT-sdk-node-lifecycle own the added QA boundaries.

SDK codegen boundary follow-through: the registry adapter supplies domain enum wire metadata
to the leaf Go generator. Generated clients and samples remain identical; no runtime behavior,
public contract, native tool, hook, config, data-isolation, or QA journey changes. The existing
boundary check and Go codec suites own verification of this internal dependency correction.

The terminal manager priority contract lives in its Unix-tagged suite, preserving every
real-process assertion while keeping POSIX-only introspection out of Windows test compilation.

Transport-parity follow-through: browser rate-limit probes use the app-access identity
endpoint. The existing real HTTP/UDS credential journey explicitly retains diagnostic-route
denial, local-process privileges, origin isolation, and revocation. No production policy is relaxed;
ET-app-token-browser-access carries the previously documented status/identity distinction.


## 2026-10-18 stop escalation persistence and termination share a phase deadline

- Native session stop, CLI, HTTP, and UDS retain their existing IDs, DTOs, caller scope, and
  cancellation policy. Slow history writes no longer create a false stop failure after exit proof.
- Escalation persistence retains the existing termination-phase context. Its initial one-second
  observation wait still reserves time for the physical stop action; the receipt settles under
  that same phase deadline before finalization. Cooperative, forced, and kill budgets are unchanged.
  Real persistence failures and exhausted phase deadlines remain visible.
- Hooks, extensibility, config, and workspace/profile isolation are unchanged. Event and metadata
  ownership stay scoped to the same session; no schema or migration is needed.
- Web controls and the official skill's phase timings remain unchanged. The source release note
  explains the corrected stop/delete behavior; RT-session-native-stop owns the delayed-history
  and blocked-persistence QA boundaries. Existing lifecycle and real ACP/SQLite suites verify them.

The prompt-event observer also snapshots the mutable session type under the session lock before
adding recovery guidance. Pre-stop hook context updates can now overlap a queued turn's final
events without a data race; recovery actions, event payloads, and public contracts are unchanged.
The existing origin-delivery and lifecycle suites own concurrent stop/prompt coverage. The
daemon receipt-fence test intercepts the current idempotent append boundary, the full integration
job builds the app SDK before running the published Node quickstart, and the browser shortcut
journey awaits the reopened sidebar before checking its toggle. These validation repairs preserve
the existing hop-limit, public-package, and keyboard behavior assertions.


## 2026-10-18 palette action selection during ranking refresh

- Web: opening an action panel commits the current row selection in the keyboard/pointer event.
  A simultaneous recents or pins update can reorder the catalog without dismissing that panel.
  Untouched highlights still follow the top result, and removing the selected target still closes
  its panel. Existing palette surface tests own both separate and simultaneous updates.
- Native tools, hooks/extensions/config, persisted data, workspace/profile scope, and official
  skills have no contract change. No migrations or generated clients are affected.
- ET-palette-action-panel and ET-editable-shell-shortcuts carry the focused QA impact. The real
  Herdr E2E-016 journey verifies editable activation, the sidebar chord, and the Escape ladder.


## 2026-10-18 background WAL maintenance yields to lifecycle writes

- SessionDB passive checkpoints use the existing 200 ms WAL maintenance budget while waiting
  for database family guards. An idle checkpoint cannot monopolize the recorder's writer and
  expire a queued terminal event. A deferred idle pass retains the existing retry/backoff path;
  foreground write failures and shutdown drain errors are still returned.
- Public stop/termination deadlines, native tools, HTTP/UDS/CLI shapes, hooks/extensions/config,
  official skills, and workspace/profile ownership are unchanged. No migration is needed.
- RT-session-native-stop records the held-family-guard boundary. The canonical passive-checkpoint
  suite reproduces a starved terminal write before the fix and verifies durable history afterward;
  the existing lifecycle/delete suites verify the consuming behavior. Windows CI remains the
  platform delivery check for the reported failure.


The terminal profile E2E now waits for the existing selection API's successful persistence
before reloading the concrete terminal deep link. An optimistic switcher label cannot prove
that write completed. ET-terminal-profile-segmentation records this validation-only correction;
profile selection, input authorization, MCP keepalive, and timeout contracts are unchanged.


## 2026-10-19 runtime selector model list issues mark — issue #827

- Web: the runtime selector no longer renders catalog status or per-provider model list guidance
  inline under the provider chips. A warning mark ("Model list issues") appears in the search
  header before refresh only when problems exist; its nested popover lists the catalog-wide
  message first, then each listed provider's message in provider order. Rail filters and search
  no longer narrow the guidance. `catalogStatus` narrows from `ReactNode` to `string | null`;
  every caller already passed text except the session composer, which now passes its message.
- Native tools, CLI/HTTP/UDS shapes, hooks/extensions/config, persisted data, workspace/profile
  isolation, official skills, and site docs are unchanged. No migration or codegen is needed.
- QA owner: `RT-model-catalog-cold-open` (issue #827 impact note). Regression owners:
  `runtime-selector.test.tsx` "model list issues" (content, ordering, nested Escape/outside
  press, focus return) and the rendered `ProviderAuthRequired` story (nested dismissal plus the
  healthy-model hit target from #745/#768).


## OpenCode v1/v2 model discovery — 2026-10-18

Owner: workflow `opencode-model-discovery` (Tasks 01–03 implement; Tasks 04–05 verify live legs). Spec `_spec.md` plus ADRs 001/002 in `.compozy/tasks/opencode-model-discovery/` own version dispatch, shared invocation, and origin handling.

- Discovery probes the selected OpenCode installation with `--version` once per actual refresh (shared 10s/configured deadline, no retry/fallback, no durable version) and runs exactly one catalog method: v1 `models --verbose` through the existing parser, v2 `api --standalone GET /api/model?location[directory]=<workdir>` through a minimal typed decoder (enabled-only rows, exact `providerID/id` identity, explicit-false vs unknown tools, validated limits/variants, ignored settings/costs/location; malformed/empty generations fail wholly, never echoing raw output). Explicit discovery commands/endpoints, disabled discovery, opaque-wrapper guidance, and overlay explicit-path requirements are unchanged.
- The hashed execution fingerprint embeds the resolved absolute executable, prefix arguments, command origin, and hashed assignments (no secrets, version, or install state); a changed selector partitions rows while prior rows stay stored. Expected-fingerprint mismatch fails the refresh before execution; previous-context/stale transfer is denied only across OpenCode selectors, preserving established stale behavior for other providers.
- Installation-switch remediation (2026-10-19): the OpenCode adapter supplies an explicit write-time retention policy, including custom provider IDs with an explicit discovery command. The same policy prevents cross-invocation stale transfer and survives provider-wide refresh snapshots and staged/batch publication. The store retains the current partition plus the seven most recently refreshed siblings per source/provider/scope/profile/workspace, including empty failure partitions, and removes unreferenced execution contexts. Only cached discovery history is evicted; configured models and curation are unchanged. The existing SQLite/executable-fixture integration suite verifies successful A-to-B discovery followed by failed discovery on A: A keeps its own stale rows and last-success timestamp while B stays fresh; a new invocation cannot borrow either generation. Other adapters retain existing pruning, and profile/workspace read isolation, native tools, public surfaces, hooks/extensions/config, Web, site, and official skill contracts are unchanged; no migration is needed. QA owner: `MS-live-model-release-refresh`.
- Installed-first default: the inherited OpenCode command becomes `opencode acp`; only genuine absence of a native executable selects the existing npm prefix (`npx -y opencode-ai@latest acp`) for discovery and ACP, explicit/npm-only commands keep their selector, and a present-but-non-runnable executable reports a permission error instead of not-found. Without an explicit status command, OpenCode readiness derives from that launch identity (source `provider_command`; executable presence remains unknown auth). No new config key, schema, or credential state: only the built-in default value and its derived readiness change.
- Review remediation (2026-10-19): the settings provider read payload gains the additive read-only `command_inherited` flag and the Web editor omits an untouched inherited command on save, so a round-trip save cannot author the builtin default and the npm fallback survives (an edited or authored command still writes through, keeping explicit pinning). Windows npm shims (`opencode.cmd`/`npx.cmd`) derive for discovery, a failed OpenCode refresh keeps the prior invocation partition rows stored, discovery runs under the provider command's private `VAR=value` assignments like the session launch, and a pre-start hook command rewrite no longer changes the accepted-route identity native resume matches. Review polish (2026-10-19): `command_available` resolves the same inherited/npx launch identity the start path uses, and the remaining advisories are comment, test-shape, and QA-evidence cleanups with no further behavior change. Generated OpenAPI/SDK artifacts co-ship the payload field; no schema, config, or layout change.
- Permission follow-up (2026-10-19): Settings command availability uses the existing subprocess executable resolver so a non-executable native OpenCode preserves its permission error; only `exec.ErrNotFound` permits the inherited npm fallback. The provider-list suite covers wrapped permission/relative-path errors and a real non-executable native file with executable npx. Web consumes the corrected `command_available` value; native tools, HTTP/UDS shapes, hooks/extensions/config, workspace isolation, persisted data, site docs, and the official skill are unchanged. QA owner: `MS-web-settings-providers-redesign`.
- SD-013: no schema/config/DTO/route/tool/key/migration change; the 2026-10-18 selector browsing follow-up and the OpenCode label/sort metadata below are the only Web changes and alter no persisted state (regime 1: persisted rows, curation, and intent survive transitions/reopen; regime 2: same provider/source IDs, commands, flags, routes, DTOs; regime 3: `parseOpenCodeModelRows` renamed to the explicit v1 name with all callers, independent default discovery-command choice removed for the automatic path).
- Web/site/tools/hooks/extensions/config lifecycle/workspace isolation: unchanged consumers read the same catalog result; no new operation or guidance ships here. Task 03 co-ships `providers.mdx` default-command references, official-skill guidance, and the `RT-model-catalog-cold-open` / `MS-live-model-release-refresh` scenario updates with real first/restarted-prompt proof. Fixture-based discovery/refresh evidence must not be claimed as live vendor compatibility; V-001 live legs (v1, v2, npm-only, private-service lifecycle) remain for Task 05.
- Task 03 (2026-10-18): IT-002 passes via `go test -tags=integration ./internal/session -run TestManagerIntegrationOpenCodeInvocation` (native v1/v2 first+restarted prompts, explicit selector/account, incompatible-model rejection with zero prompts, native startup failure with untouched npm canary, npm-only prompt). E2E-001 passes in the daemon-served browser lane (focused `--grep "OpenCode"` plus full spec file 3/3 on re-run; stop-mid-turn + re-prompt fresh bind, CLI/HTTP/UDS effective parity, `calls.log` marker agreement). Guidance: `providers.mdx` command row + versioned discovery/installed-first launch paragraph, `model-catalog.mdx` versioned discovery sentence, skill refs `native-tools.md`/`runtime-operations.md`. Evidence: `.compozy/tasks/opencode-model-discovery/evidence/task_03/`.
- Selector follow-up (2026-10-18): the development catalog already advertised 92 live OpenCode v2 models, but an explicit curated set containing only a deprecated model left every row `curated=false`. The shared Runtime selector now applies curated browsing only to All models; a provider chip exposes the full already-authorized catalog, like search. No config/curation mutation, discovery change, native tool/CLI/HTTP/UDS contract, hook/extension shape, persisted state, or workspace/profile/account isolation change. Site and official runtime-operations guidance co-ship. The existing selector component suite owns empty/mixed curation, provider isolation, selection and ranking; the OpenCode browser journey adds retired curation metadata for both native-major fixtures. `RT-model-catalog-cold-open` and `MS-live-model-release-refresh` own the replay.
- Selector verification: component suite 104/104 (91 before the metadata cases); provider-override daemon-served browser suite 4/4 (v1→v2 exact selection/first/restarted prompt included); live v2 picker 92/92 available models enabled with keyboard/focus intact. Race-enabled modelcatalog/providerexec/session plus IT-002 pass. Lint repairs retain behavior, extracting only existing replay preparation; vendor v1/npm/platform limits remain in the [QA report](../qa/reports/2026-10-18-opencode-model-discovery-task05.md#selector-follow-up--2026-10-18).
- OpenCode list metadata (2026-10-18): only `opencode` model rows show their native provider prefix in muted text after the model name; its catalog groups sort by native provider then display name ascending. Blank/null/missing provider identities omit the text without throwing or dropping the model. Exact selection IDs, pinned recents/favorites, all other CLI labels/ranking, catalog scope, and availability stay unchanged. Native tools, CLI/HTTP/UDS contracts, hooks/extensions/config, persisted data, workspace isolation, site, and official skill have no impact: presentation only. The existing selector suite and v1→v2 browser journey own the regression; `RT-model-catalog-cold-open` owns QA.

## Open-design library prototyping target — 2026-10-20

- **Native tools:** none added or changed. `ext__open_design__lint_artifact` keeps its ID, schemas, and `docs/design/` HTML boundary; library prototypes are linted through rendered evidence HTML under that directory.
- **Extensibility and hooks:** the bundled extension adds the `open-design-setup` skill and its recipes reference. The `open-design-review` Loop gains an optional `target` input (`auto` default, `html`, `library`); the designer output adds required `target` and optional `source_paths`/loopback-only `preview_url`; completion additionally requires the requested target and at least one source path for library results; critic blocking issues may cite prototype sources. No hook, config key, or loop-engine change.
- **Workspace data isolation:** prototypes live in the active workspace in a project-owned environment recorded at `docs/design/prototyping.md`. Setup changes the repository only after user approval; the Loop never changes the environment. Preview URLs are restricted to loopback in the Loop schema. Prototypes must not call product APIs.
- **Official CompozyOS skill:** `skills/compozy/references/extensions.md` documents the two targets, the setup skill, the record, and the Loop `target` input.
- **Web/Docs:** no Web change. The site guide `extensions/open-design.mdx` adds the library prototyping section and the updated resource count. `ET-open-design` step 7 owns the library-target QA walk (passed 2026-10-20 on three projects).
- **Compatibility:** additive. Existing HTML requests, artifact paths, lint calls, and Loop invocations without `target` behave as before (`auto` follows the skill, which defaults to HTML without a record).

## Issue #872 — Session message formatting and editing

- Web: preserve authored soft line breaks in user prose/list items; keep both message action rows visible; expose the existing conversation rewind as Edit message with an explicit draft/conversation consequence.
- Native tools and HTTP/UDS/CLI: reuse the existing fenced rewind and prompt submission contracts; no schema or tool ID changes.
- Extensibility, hooks, configuration: unchanged.
- Workspace/profile isolation and user data: unchanged; rewind remains daemon-authoritative and archives the discarded suffix without undoing file/tool effects. No migration.
- Official runtime skill: existing rewind contract remains accurate; no skill changes.
- Docs/QA: update RT-conversation-rewind and RT-session-transcript-whitespace; browser suites cover authored layout, persistent controls, and Stop/edit/resend.

## Provider usage — topbar usage mini-app, `[provider_usage]`, `compozy provider usage` — 2026-10-21

Owner: `.compozy/tasks/provider-usage/` (`_spec.md` Part II §Impact Analysis, ADR-001…005, exploration in
`analysis/`). Implementation slices cite this entry and update only the bullets they change. Every public
surface below is documented **experimental** (SD-013 regime 2 exception) until the history follow-up
promotes it.

- **Native tools:** additive `compozy__provider_usage_list` (read-only, cache only, no network) and
  `compozy__provider_usage_refresh` (mutating, always background intent, caller profile, waits up to 15 s),
  toolset `compozy__provider_usage` (sibling of `compozy__provider_models`); catalog and digests regenerate.
  No existing tool changes.
- **CLI/HTTP/UDS:** additive `compozy provider usage list|refresh` (refresh sends `explicit`); `GET
  /api/provider-usage`, `GET /api/provider-usage/providers/{provider_id}`, `POST /api/provider-usage/refresh`,
  `GET /api/provider-usage/stream` (SSE `ready`, `provider_usage_changed`, both with `boot_id`), and
  `GET/PATCH /api/settings/provider-usage`. `explicit` is honored only for local operators. Foreign-origin
  app tokens may use the GETs and are denied refresh; no new token scopes. Usage codes use the flat
  `ErrorPayload`, profile codes the profile envelope. Generated OpenAPI, Go/TypeScript SDKs, tool catalog, and
  CLI reference co-ship. A provider-filtered read or `refresh <provider>` returns only those rows with
  `tray: null`; the envelope and settings response carry read-only `keychain_supported` (macOS daemon only).
  Settings PATCH accepts `collection_profile` (default `default`) independently of user/machine config scope; a local consent
  apply starts exactly one explicit collection for that profile, while gateway/agent requests stay background.
  Reload and unrelated settings mutations never seed consent; after restart, saved consent offers explicit
  Refresh. Unsupported provider/auth-mode pairs use the existing `no_collector` code.
- **Extensibility and hooks:** no hook event, manifest, Host API, extension SDK, or MCP sidecar change; alert
  hooks are deferred with history.
- **Config:** `provider_usage.enabled` (true), `provider_usage.refresh_interval` ("5m", 1m–1h),
  `provider_usage.providers.<id>.enabled` (true), `provider_usage.providers.claude.keychain_access` (false,
  darwin only). User/machine scope; workspace config fails to load and profile overlays reject the root;
  live apply; additive (ladder (a)). `config set` accepts `keychain_access` only under `claude`; agents'
  native config tools may write the other three keys but are refused `keychain_access` (operator-only
  consent). Deleting a custom provider removes its companion usage override in the same write.
- **Workspace data isolation:** no SQLite migration, tables, or workspace files; snapshots are in-memory and
  keyed by `(profile, provider, route fingerprint)`, fenced by an in-memory credential identity; aggregate
  profile reads are rejected; no credential, digest, account ID, or raw payload in any output. CompozyOS reads
  provider credential files read-only; the Codex CLI may renew its own login (ADR-002), file store only
  (`keyring`/`auto` → `unsupported`). The macOS Keychain is read only on explicit local-operator intent; the
  token stays in memory, bound to Claude's account evidence, and is dropped on re-login, logout, consent
  revocation, or indeterminate evidence. A missing Keychain item reports `signed_out` (`auth_missing`);
  only a real OS denial reports `keychain_denied`, retained until another explicit action. Expired Claude
  credentials retain owner evidence and same-owner last-good values as stale; Keychain expiry offers refresh,
  while file expiry directs the operator to sign in through Claude. Bound-key
  replacements are checked against freshly resolved secrets without adding secrets to public fingerprints.
  File-backed reads recheck local ownership when file metadata changes and discard mismatched snapshots
  before returning; replacement collection runs in the background without a Keychain read.
  Removed targets cancel only their own flights; deleted profiles close subscriptions and clear credentials.
  Profile events reconcile through one coalescing worker with bounded resolution and joined shutdown.
  Replaced eligible routes collect promptly after invalidation. New targets added after the startup tick
  receive a first background collection immediately; targets discovered during startup share its jitter. Scheduled resolution uses the scheduler's
  owned cancellation context, so disable and shutdown cancel blocked profile/credential reads.
  A failed publication fence retains same-owner last-good values and retries only publication checks within
  the flight deadline, without repeating the upstream collection. If a concurrent resolution supersedes
  the captured epoch, the admitted flight recollects the eligible replacement instead of leaving it loading.
  Cancellation and removal still stop the flight. Reads cancel ineligible flights without
  waiting for cleanup; lifecycle reconciliation and shutdown own bounded joins. Explicit official ChatGPT
  origins normalize to the backend API before selecting the Codex usage path.
- **Official CompozyOS skill:** `skills/compozy/SKILL.md` router row; `references/native-tools.md` (two
  tools), `references/runtime-operations.md` §Provider Usage (verbs, routes, intent, statuses and recovery),
  `references/configuration-providers.md` §Provider Usage (keys, scope, settings route).
- **Web/Docs:** `web/src/systems/provider-usage/` (domain), OS tray slot, popover, overlay `usage`, Usage app
  (`/usage`), Settings → Provider usage section; `unsupported`/`disabled` rows fold into one closed trailing
  group in the popover and Usage app; Allow and the Keychain setting render only when `keychain_supported`. Site: `agents/provider-usage.mdx` tutorial (tray, popover,
  Usage app, Keychain consent, Codex store, support table, statuses, CLI, config, tools, routes),
  `configuration/config-toml.mdx` `[provider_usage]`, `tools/toolsets.mdx` row, generated CLI pages.
  The daemon owns initial consent collection; the Web invalidates its query and reserves refresh for
  later Refresh/Try again actions. Failed explicit refreshes show one error toast even if the cache reread
  succeeds; Allow retains its settings-owned error toast. Opening also refreshes first-fetch rows without
  an active flight. Cursor partial auto/API percentages do not imply a monthly total.
- **QA:** `APP-provider-usage-tray` (operator walk, journey `J-provider-usage`) and
  `ET-provider-usage-surfaces` (transport, profiles, app tokens, SSE) — both `untested` until the trailing QA
  pair walks them with real Claude and Codex logins.

## Desktop update lifecycle and one-action recovery — 2026-10-21

Owner: `docs/research/desktop-update-flow/README.md`; branch `fix/desktop-update-flow`.

- **Desktop:** verify the app archive, await native installer readiness, then let the installer
  own shutdown. Executable deadlines cancel stalled work; transient acquisition failures retry
  through the existing watcher. Rosetta app selection follows hardware while runtime-only
  archive selection remains unchanged. A failed handoff after cleanup starts drains that same
  cleanup before quitting, avoiding a windowless process that cannot receive another update.
- **CLI/HTTP/UDS:** existing verbs, routes, target ordering, and DTOs remain accepted. After
  validating the original request, a joint update on a proven desktop-owned runtime becomes
  one app operation; bootstrap installs the bundled runtime. CLI completion reads the observed
  daemon version and compares PID/start time with the pre-update discovery identity for the
  existing `daemon_restarted` field. Missing or unreadable pre-update identity leaves that
  flag false without blocking installation; final readiness validation remains mandatory.
  Explicit runtime-only and standalone/managed behavior is preserved.
- **Native tools:** no new or changed `compozy__*` IDs; host update remains CLI/HTTP/UDS owned.
- **Extensibility/hooks/config:** no configuration keys, hooks, SDK contracts, or dependency
  changes. The one-action product flow uses the existing update consent.
- **Workspace/user state:** no database, config, or journal schema change. Existing provenance,
  digest checks, process identity, leases, and installer fence remain authoritative. Test apps,
  caches, homes, and ports are isolated from the operator's installed applications and home.
- **Web:** a settled failed app update offers Retry update in the menubar and Settings while
  retaining its error; live operations and managed-runtime restrictions remain enforced.
- **Official skill/Docs:** `skills/compozy/references/desktop.md`, getting-started and operations
  desktop docs explain one bundled update and distinguish update retry from startup retry.
- **QA:** APP-app-auto-update, APP-update-recovery-state, APP-runtime-update-app-owned,
  APP-single-command-multi-target-update, APP-web-update-indicator, and APP-web-update-two-track.
  Packaged E2E-016/017 must check both app replacement and the running bundled daemon version.
  E2E-017 also induces a real filesystem cleanup failure and requires archived failure plus shell exit.
  Signed release delivery and upgrades from already shipped broken updater code remain distinct
  from local fixture evidence; the research report records these limits.


## Beta release review corrections (2026-10-22, PRs #887 and #893)

Transcript previews retain recorded output until live bytes are painted, constrain server resize
frames to the inline display height, and count terminal cells for recorded output. Grouped session
search hides the unfiltered header total. Native tools, extensibility/hooks/config, persisted data,
workspace isolation, and the official skill are unchanged. Web impact is covered by the existing
terminal surface, tool-call card, and sessions modal suites; the affected QA scenarios are updated.
Go integration fixture changes are formatter-only and preserve their existing assertions.

The HTTP and UDS integration runtimes now inject the same real profile manager as daemon bootstrap
and use isolated operator homes. Their existing automation and webhook assertions remain unchanged; this
repairs fixture wiring for the accepted User scope contract, with no public behavior change.

## Provider-confirmed Fast and reasoning — issue #914, 2026-10-23

Owner: branch `fix/issue-914-fast-reasoning-apply`; evidence and research matrix:
`docs/qa/reports/2026-10-23-issue-914-fast-reasoning.md`.

- **Native tools:** additive `ultra` acceptance for session prompt/runtime selection, queued-input
  output, agent/fallback authoring, Goal runtime, Loop runtime rules, and provider default-effort
  curation. Subagent targets already accept provider effort identifiers. Descriptor catalog regenerated.
- **HTTP/UDS/CLI and extensions:** requested values remain persisted unchanged. `runtime.effective`
  and prompt events project the latest provider-confirmed effort/speed. Later ACP option updates
  revoke stale applied Fast; unsupported speed does not populate effective speed. Extension host
  reads share this projection. Additive `runtime.requested` exposes persisted intent separately;
  OpenAPI, app clients, and extension TS/Go contracts are regenerated. CLI effort help and generated
  reference include ultra; existing speed outcome enums suffice.
- **Hooks/config:** existing runtime events/fields only; no hook IDs, config keys, permissions,
  authentication policy. Equal-selection prompts recheck observed controls. A healthy provider refusal
  is attempted once per new prompt without same-intent rollback or process replacement.
- **Workspace data isolation/user state:** no schema migration, paths, scopes, or ownership changes.
  Persisted `speed` continues to mean requested speed and matches `speed_resolution.requested`.
  Public enum widening is additive; no compatibility shims or delete targets.
- **Official skill:** agent effort vocabulary and runtime guidance explain exact model membership,
  provider acknowledgement, later revocation, and requested versus effective values.
- **Web/Docs/QA:** Web includes ultra and consumes model-specific efforts. Composer defaults now prefer
  requested intent when selected is absent, preserving intent across observation refetches. Goal prompt
  queueing also uses requested rather than applied runtime. Provider docs explain this distinction. RT-061, RT-session-prompt-runtime-transitions,
  MS-057, and LP-runtime-provenance-observation receive scoped QA notes. Browser and live Loop/Goal
  checks are outside the authorized minimal lab; source/focused automated evidence is labeled.

## Harness dogfood corrections (2026-10-23)

Owner: `fix/harness-dogfood-2026-10-22`;
[findings and dispositions](../research/harness-dogfood/analysis/summary.md).

- **Native tools / public surfaces:** forked and continued user sessions materialize the existing
  delegation ceiling after lineage refresh, including legacy resume. Governed-child restrictions
  and runtime authorization remain authoritative. No tool IDs, routes, input/output shapes or
  stable error codes are removed. Validation uses existing optional operator-safe detail fields;
  submitted values, unknown keys and arbitrary backend errors remain masked. `session_history`
  answer guidance selects its existing `type=agent_message` filter; full history and artifact
  continuation are preserved. Native descriptors and their generated catalog co-ship.
- **Extensibility/hooks/config:** successful hook dispatch logs move to DEBUG and gain available
  correlation IDs; failures/denials, persisted hook runs, events and metrics retain their meaning.
  Successful read access and empty sweeps move to DEBUG; mutations/repairs remain INFO and errors
  visible. Existing `[log]` controls restore detailed tracing; no config key/default or hook
  payload changes. No extension or SDK protocol change.
- **Runtime process ownership:** idle release/replacement uses an optional internal driver stop
  budget, forwarded by the ACP adapter; verified exit and pending ownership remain authoritative.
  Stopped hooks get their own bounded context. This is an internal contract, with no public timeout
  knob or state schema change. Lifecycle docs and `RT-session-native-stop` co-ship.
- **Workspace/user state:** no SQL/config shape change, migration or historical transcript rewrite.
  Derived lineage repair occurs through the existing session lifecycle persistence owner, within
  the session's workspace/profile. Source sessions and governed-child budgets remain unchanged.
  Investigation reads of the operator home were read-only; tests use disposable homes.
- **Official skill:** `skills/compozy/SKILL.md` distinguishes ordinary delegated provider work from
  daemon Task authority and still forbids native-capability bypass. Native/task references describe
  filtered answer retrieval and exact continuation rather than pasting full manuals or raw history.
- **Web/Docs/QA:** no Web rendering change; existing safe error details remain consumable through
  current contracts. Site subagents and logging docs co-ship. Affected subagent, continuation,
  native-call, reply and observation scenarios link the focused automated verification record.
  No new live-provider/browser verdict or measured model/latency improvement is claimed. Final
  local gate and exact-head CI are PR delivery requirements.

## Merge train CI fixture and readiness repairs (2026-10-24)

Main CI exposed two test-support defects. The marketplace HTTP projection fixture treated
the optional `compatibility.json` request as another catalog fetch and panicked by closing
its start channel twice. It now serves only its declared catalog paths and returns the
contractual 404 for absent metadata. Existing source isolation and no-retry assertions remain.

The runtime harness considered any successful status response ready, including the daemon's
intentional `draining` state during boot. It now requires `daemon.status = running` from HTTP,
UDS, and CLI before running scenarios, using the same readiness timeout and polling cadence.
The owning lifecycle suite covers draining, missing, and unknown status on each surface.
The failed automation scenario and its task assertions are unchanged.

Native tools, public contracts, hooks, extensions, config, workspace data, Web, and the
official skill are unaffected. Fixtures use isolated HTTP servers and subprocesses. Focused
race tests verify these support contracts; the unchanged daemon scenario and complete
integration shards remain CI-owned under the user's local-validation override.

## In-product reduced motion for content transitions — 2026-10-24

Owner: post-merge review A-972-01 of PR #972. The desktop shell publishes its effective motion
preference (client-local Appearance setting OR system preference) to the shared document CSS.
View-transition snapshots and CSS animations honor either preference without changing navigation,
deferred content identity, window geometry, or palette subscriptions. Skeleton sweeps stop entirely
and delayed reveals retain their delay under either preference, avoiding fast-load flashes.

- **Web/Docs:** Settings, Session and all shared content transitions use the same suppression;
  `docs/qa/scenarios/ET-web-ui-resilience.md` tracks the focused real-browser verification.
- **Native tools, extensibility/hooks/config, workspace isolation, official skill:** no wire,
  schema, persisted preference, authorization, SDK or `skills/compozy/` change. The DOM attribute
  is an internal rendering boundary and is restored when the shell unmounts.

## Deferred loading skeletons during desktop restoration — 2026-10-25

Owner: v0.4.1 release CI remediation. The Web window host defers app-specific loading
skeletons with the window body, so react-rnd measures restored frames before their
layout-heavy descendants mount. The existing lightweight pending indicator covers
that first commit; suspended bodies retain their app-specific, route-aware fallback.
Authoritative geometry, focus, routing, and peer convergence remain unchanged.

- **Web/Docs:** the existing E2E-023 performance envelope and OsWindow loading suite own
  verification. `docs/qa/scenarios/ET-web-desktop-shell-lifecycle.md` records the affected
  journey and local measurements. Public site documentation does not change.
- **Native tools, extensibility/hooks/config, workspace isolation, official skill:** no
  CLI/HTTP/UDS or native tool contract, schema, persisted layout, authorization, extension,
  hook, config key, SDK, or `skills/compozy/` change. This is client render scheduling only.

## Merge train archive recovery remediation — 2026-10-29

Owner: PR #1010 follow-up on main (reviews 4407700798, 4407700810 and 6485005842).
Workspace registration reads isolate filesystem inspection failures and retain recovery
operations; execution resolution still fails closed. Managed automation replacements
refused for archived targets pause the previous definition through existing enabled
overlays. Source intent and history remain intact; after restore/sync, explicit enable
resumes the updated definition. The Go SDK example generator uses the parameterized
workspace-list method, preserving the legacy no-argument method.

- Native tools, CLI/HTTP/UDS and Web share the repaired registration and automation owners;
  no new DTOs, routes, native IDs, configuration keys, hooks or extension contracts.
- Workspace isolation and persisted histories are unchanged; no schema migration.
- Official skill contracts remain unchanged. QA coverage is recorded in RT-008;
  the generated site SDK samples co-ship with their generator.
- Focused SQLite/runtime suites and the existing all-example Go type check verify
  these changes. Complete current-head CI remains the release gate.

Follow-up entry-point fixes (reviews 4407737369, 4407737376, 4407792174): session
stop routes may resolve a missing-root registration just like retained reads; other
mutations continue through runtime resolution. Native archive/unarchive bind registry
identity via Get, then pass through the unchanged workspace authorization seam.
Shared core behavior covers HTTP and UDS; Web uses those same routes. Native IDs,
DTOs, official skill contracts, hooks/config, and storage shapes are unchanged.
Existing handler, native binding and SQLite archive suites own the regression checks.

CI also caught four native workspace descriptors requiring an explicit workspace
although the existing binder inherits the caller workspace. Their shared input schema
now permits omission, restoring the established native contract; operator calls without
any scope still fail the handler's required-input check. Descriptor consumers regenerate
through codegen. No new fields or IDs, and no persisted-data changes.

## Merge train overview focus and CI follow-up — 2026-10-29

The workspace overview scroll owner now enumerates listbox options, preserving
workspace order after project context menus replace the compositional data-slot.
A real pointer drag strengthens the existing mobile mixed-removal E2E and reproduces
the pre-fix loss of focus. The subagent journey waits for its existing settled-turn
disclosure after returning to the parent: route identity precedes deferred history,
so a one-time zero-row count was not a readiness signal. All navigation assertions
and timeouts remain unchanged. The SDK compatibility test retains the exact legacy
method signature through an interface while complying with staticcheck.

Web/QA: RT-workspace-overview-command-tab and the existing worktree/subagent journeys.
Native tools, CLI/HTTP/UDS, hooks/config/extensions, persisted data and workspace
isolation are unchanged. No generated contract or official skill changes.

## Detached message edit acknowledgment recovery — issue #1017

- **Web:** after navigation detaches a replacement send, a lost acknowledgment transfers
  ownership to the existing unconfirmed Retry row. The edit hook releases its submitted
  files and discards only the matching saved draft, preventing a fresh duplicate submission.
  Definite refusals and a different newer draft retain their existing behavior.
- **Native tools / public surfaces:** no CLI, HTTP/UDS, native ToolID, DTO, or admission
  contract changes. Retry uses the existing message identity and idempotency key.
- **Extensibility/hooks/config:** no extension, hook, SDK, or configuration changes.
- **Workspace/user data:** recovery remains scoped to the original workspace/session;
  no persisted schema changes or migrations. Browser verification uses disposable homes.
- **Official skill / Docs / QA:** no `skills/compozy/` or public site changes needed.
  `RT-conversation-rewind.md` records the lost-ack navigation journey, owned by the
  existing stop/edit/resend Playwright test in `session-hardening.spec.ts`.

## 2026-10-29 — SQLite Unicode function registration ordering

- **Owner:** `internal/store/sqlite_unicode.go` registers the existing Unicode
  function during package initialization, before probes, migration readers, or
  normal runtime connections open. Lazy first-open registration could mutate
  the driver's function map while another connection iterated it. Registration
  failures retain the existing error path from `openSQLiteHandle`.
- **Verification owner:** the existing SQLite connection/recovery suite checks
  Unicode SQL on a direct connection; the existing parallel migration suite
  exercises concurrent connection openings under the race detector.
- **Public surfaces, native tools, hooks/config, extensibility, Web/Docs and
  official skill:** unchanged. This is internal driver initialization ordering.
  Workspace isolation and persisted data/schema are unchanged; no migration.

## 2026-10-29 — Project overlay focus handoff (#1035)

- **Owner / Web:** overview creation handoffs skip obsolete trigger restoration;
  shared Dialog and ContextMenu popups transfer focus before modal isolation.
  Existing owning suites and interactive stories cover focus entry/restoration.
- **Native tools / CLI / HTTP / UDS:** unchanged; no routes, DTOs or tool IDs change.
- **Extensibility / hooks / config:** unchanged; no new setting or hook.
- **Workspace data / isolation:** no persisted state or schema changes. Runtime
  verification uses a disposable home, socket, ports and project.
- **Official skill / Docs:** no public operational contract or `skills/compozy/`
  change. Affected QA scenarios and the dated overlay focus report track evidence
  and limits; no public site change is needed.

## 2026-10-29 — Session processes

Owner: accepted session-processes plan; branch `feat/session-processes`.
The additive public contract exposes attributed OS processes and a session summary,
identity-fenced termination, and explicit keep/terminate lifecycle choices. Omitted
policy keeps processes. The operator aggregate includes retained and missing owners;
its separate termination route does not bypass session-scoped authorization.

- Native tools: session process list and approval-gated terminate; stop/archive gain
  the same optional policy. CLI and shared HTTP/UDS handlers own matching operations.
- Web: process popover, lifecycle choices and the `processes.left_running` palette
  command; the frontend executor owns consumers and browser evidence.
- Hooks/events: `session.processes.terminated` audits explicit cleanup. No automatic
  orphan cleanup, turn-cancel cleanup or shutdown policy change.
- Workspace data/isolation: environment markers plus durable lineage observations.
  Additive migration 00157 creates `session_process_observations`; observations have
  no session foreign key so deletion preserves cleanup ownership. Boot revalidates
  exact PID/start identities; scans prune dead rows. Group inference requires live
  identity continuity. Unknown owners require matching daemon-home and profile
  markers. Process attribution uses `COMPOZY_PROFILE_ID`; `COMPOZY_PROFILE` retains
  its existing CLI profile-name semantics. Runtime/API scopes continue to enforce workspace and profile ownership.
  QA uses a separate daemon home. No existing schema history or user rows change.
- Official skill/site/QA: process inspection and cleanup guidance and a real-process
  lifecycle scenario co-ship with the implementation. No new configuration is needed;
  scan demand and shared snapshots bound background work.

Review hardening keeps ownership capture before lifecycle transitions, but makes scan failure
non-blocking for keep. Explicit cleanup rejects unsupported inspection before mutation and
outlives request cancellation with a bounded deadline. Native stop/archive enforce the same
policy and error classifications; the native response remains caller-bound while accepted
termination and its waited stop use an independent lifetime. Initial inspection failure logs and
retries without publishing retained rows; loading persisted observations still fails explicitly.
Group members receive individual identity-verified signals to exclude later joiners. Audit
failure does not skip remaining selected targets, and summary ports match the counted rows.
Observation updates persist current session/workspace/profile ownership across reloads.
Aggregate termination now enforces the selected mutation profile and retained-owner status.
Session process caches include the profile while invalidation reaches every profile variant.
Terminal cleanup treats a vanished or replaced identity after graceful close as completed,
without signaling a replacement process.
Runtime CI also exposed Stop racing an in-flight Goal prompt setup: the Manager now orders
durable Goal pause before that setup can settle as ambiguous. This preserves session Stop's
existing resumable-pause contract without new public surfaces or schema changes.

Contract checkpoint: DTOs, OpenAPI and generated SDKs land first to unblock the
parallel frontend. Runtime, API, native tools and CLI passed focused validation. The isolated lab verified
terminate, keep/restart, deleted-owner cleanup and native-terminal shutdown; its teardown
is clean. See `docs/qa/reports/2026-10-29-session-processes.md`. Current-head CI remains
the delivery gate. Frozen dependency installation also reconciles generated linter
and emoji data with the pinned toolchain; no dependency versions change.

## Workspace folders and totals footer — 2026-10-29

Issue #1044 adds root workspace (project) folders and a manual workspace order for All projects, plus
a sessions-sidebar totals footer. Persisted state: global SQLite tables `workspace_folders` and
`workspace_placements` (append-only migration 00156, additive, no backfill; existing users see no
workspace folders and the current name order; session folders and placements are untouched). The
`workspaces` delete trigger also clears placements; `workspace_placements` joins the user-scope
migration inventory. Public surfaces, all additive (SD-013): HTTP/UDS `GET|POST
/api/workspace-folders`, `PATCH|DELETE /api/workspace-folders/{folder_id}`, `PUT
/api/workspace-order/{folders,workspaces}`, `POST /api/workspace-order/move` (operator or
unrestricted agent; app tokens denied; one profile, `all_profiles` rejected); the catalog stream
adds kind `workspace_layout` (profile only) to `session_catalog_changed`, delivered to
`all_workspaces` subscribers. CLI: `compozy workspace folder list|create|rename|delete|reorder`,
`compozy workspace move`, `compozy workspace reorder`. Native tools:
`compozy__workspace_folder_{list,create,rename,delete,reorder}`, `compozy__workspace_move`,
`compozy__workspace_reorder` in the workspace toolset; naming follows the canonical `workspace`
term while UI copy says "project". Isolation: folders and placements are keyed by profile;
workspaces are global, so any registered workspace (or `@user`) may be placed; foreign folders read
as not found. The totals footer reads the existing exact session facets (no contract change). Hooks
and extension SDKs are unchanged. Official skill `references/runtime-operations.md`, site
`docs/sessions/index.mdx`, generated CLI docs, and QA scenario
`ET-web-session-folders-manual-order` record the contract.

Session-process review follow-up: operator aggregate cleanup resolves retained owners even when
profile selection rejects an archived/deleted profile. Archived labels map to stable IDs; deleted
owners use the ID already returned by the process list. Explicit identity fencing, retained-only
selection and profile isolation remain. Native archive terminate completes under a bounded
independent lifetime after cancellation precheck. No DTO, config, hook, schema, or extension
contract changes; Web batches already carry the listed owner selector. QA: RT-session-processes
and the 2026-10-29 session-processes report.


PR #1049 latest review batch: process observations gain `kernel_token` through additive global
migration 00158, preserving every existing row. Linux uses boot ID plus raw start ticks for retained
ownership across daemon restarts and a cached wall-time projection within a daemon lifetime. Public
process DTOs/native tool inputs remain unchanged; legacy observations keep exact-time matching.
Web stop/archive consult fresh profile-scoped details and delete subscribes to current details;
process stream reconciliation includes trailing reads. No hook, config, extension, or official skill
contract changes. Isolation remains enforced by owning profile/session; no cross-profile fallback.
Validation and scenario coverage: RT-session-processes and the 2026-10-29 session-processes report.

PR #1049 follow-up: ACP captures a kernel token at launch and passes it through internal session
snapshots to process attribution; the snapshot field is excluded from JSON. Public timestamps,
DTOs, storage, native tools, hooks, config and official skill contracts remain unchanged. Unknown
leader identity protects its group without authorizing ancestry. Linux clock initialization retries
failed reads. Legacy HTTP terminate cleanup survives client disconnect under a two-minute bound.
Web bulk detail failures become per-target failures without blocking readable targets or mutating
stale data; owner/profile scoping remains unchanged. QA: RT-session-processes.

## Kanban session drawer (#1052) — 2026-10-30

Owner: `feat/issue-1052-kanban-session-drawer`. A board card opens the window's own session in a
resizable drawer beside the live board instead of switching the window to List. Web-only; no native
tool, CLI/HTTP/UDS, DTO, hook, extension SDK, config key, or SQLite change, and workspace/profile
isolation is unchanged (the drawer resolves sessions through the same profile-enforced read as
List). Public surface, additive (SD-013): the session window route accepts `drawer=open`
(`/agents/<agent>/sessions/<id>?drawer=open`), persisted by the existing window-manager route
search and ignored by List; older clients drop the unknown key. User state: the browser-local
`compozy:session:sidebar:v1` entries gain `drawerWidth` (normalized, `null` default); entries
written before it read the default width, so no migration or schema bump is needed. `@compozy/ui`
`ResizableDrawer` gains `breakpointBasis`, `header`, `initialFocus`, `modal` and a function
`returnFocus` (internal regime; its one other consumer keeps the defaults). Official skill: not
affected (no agent-facing surface). Site `docs/sessions/board.mdx` and QA scenarios
`ET-web-sessions-board-drawer` and `ET-web-sessions-board-toggle` record the behavior.

PR #1049 integration with #1055 preserves the board drawer's archive-success notification and
presentation-specific panel controls alongside process-policy choices. Slow-stop deadline handling
retains explicit terminate cleanup across HTTP and native legacy/waited paths; the background wait
uses the configured session termination budget with a bounded settlement allowance and a separate
cleanup deadline. No new wire, storage, config key, extension/hook or official skill contract.
Existing profile/workspace ownership checks remain unchanged. QA: RT-session-processes.

### Session process review and restart readiness follow-up

HTTP archive/delete retain requested process cleanup across disconnect. Native and HTTP deferred
cleanup share a captured identity set, excluding resumed work. Unauthorized PID outcomes reveal
no host state. Web confirmation and detail invalidation preserve profile ownership. No migration,
config, hook or extension SDK shape changes. The existing official skill contract remains valid.
Restart operation readiness additionally requires open admission on the responding daemon; this
prevents a ready receipt from admitting work during boot/drain. QA evidence is in the session
process report and scenarios.

PR #1049 retry/cancellation follow-up: HTTP/native keep capture is bounded and cancellable;
native archive retains slow-stop cleanup, and delete requires an accepted-stop receipt while
preserving the shared subagent stop path. Deferred cleanup retries waits with frozen identities
and checks terminal PID/start on the actual handle before signaling. Web bulk delete retries
failed targets only and ignores stale dialog callbacks. No public DTO, config, hook, schema or
official-skill surface changes; existing owner/profile/workspace isolation remains in force.
QA scenarios and evidence: RT-session-processes and the 2026-10-29 session-processes report.

PR #1049 kernel-identity follow-up: terminal launch captures kernel start time/token for
native process cleanup; the token stays internal and existing public timestamp fields retain
their meaning. Web Retry restores process choices after a failed detail read recovers.
No schema, config, hook, extension SDK or official-skill changes; authorization and workspace
isolation remain unchanged. Evidence is recorded in the same QA report and scenarios.

Release 0.4.6 worktree dialog focus repair: the desktop creation boundary supplies the
persistent workspace menubar button as its final focus target after its opening menu unmounts.
The shared worktree dialog accepts the existing UI primitive finalFocus policy. Native tools,
HTTP/UDS, hooks, extensions, config, persisted data, workspace isolation and the official
CompozyOS skill are unchanged. Web QA: RT-worktree-web-create-adopt and the existing
real-Git mixed-removal E2E on menubar/overview surfaces.

## Shell-wait guard — 2026-10-31

Owner: issue #1122, branch `feat/monitor-over-shell-waits`. Native tools: `terminal_exec` and
`monitor_create` descriptions change and both gain `anthropic/alwaysLoad`; IDs and schemas stay.
Extensibility: the hidden `compozy __internal shell-wait-hook` verb is internal and undocumented;
extension `tool.pre_call` hooks are unchanged, and a guard denial precedes them. Config and data: no
key, DTO, route, or schema change, so there is no migration. Provider behavior changes for agents only:
foreground waits are refused when the session can call both tools, and input-only, verdict-only, Pi,
and policy-narrowed sessions are unaffected. Codex gets prompt guidance only for sandbox-allowed
commands: they reach neither the permission callback nor ACP terminal/create. Workspace isolation is
unchanged. Official skill and Web
docs: `skills/compozy/references/{terminal,native-tools}.md` and `sessions/monitors.mdx`. QA:
RT-session-monitor-wake step 10.

## Pull request monitor — 2026-11-02

Owner: `docs/prompts/20261102-1426_pull-request-monitor.md`, branch `feat/pull-request-monitor`.
Native tools: `compozy__monitor_create` gains `kind: "pull_request"` and `branch`, and `timeout_seconds`
widens to 86,400 (terminal monitors still refuse more than 21,600 at runtime); `monitor_list` and
`monitor_cancel` items gain `branch`, `fire_count` and `last_fired_at`. IDs are unchanged. There is no monitor CLI.
HTTP/UDS: the monitor payload gains the same three optional fields, additively; routes are unchanged.
Extensibility: the forge contract gains optional `reviews` on `ForgeStatusResponse`, including unresolved `threads`
with the commit each was opened on, and `reviews_unavailable` for a read that failed, in both SDKs. A provider that
omits `reviews` still serves checks. The provider-side `failed_names` limit rises from 5 to 64; the display cache and the
session payload still carry 5. Hooks and config keys are unchanged.
Persisted data: migration `00175` rebuilds `session_monitors` to admit the kind and adds `branch`, `repo_key`,
`pr_cursor`, `fire_count` and `last_fired_at`, keeping every row; review activity is not stored in
`forge_pull_requests`, which keeps its display semantics. Provider behavior: every open pull request refresh, display
refreshes included, makes one more forge read for reviews.
Workspace isolation: a monitor reads only its own workspace's origin, with the forge extension's credential, and runs
no agent-supplied command or URL. Stays-on: a `pull_request` wake never counts as `monitors_fired`, so it buys no check,
and instance rotation is deferred while one is active. Goals: an active monitor stays a work signal until its deadline.
Official skill and Web docs: `skills/compozy/references/{native-tools,terminal}.md`, `sessions/monitors.mdx`, runtime
envelope, shell-wait redirect. Web: composer popover and transcript divider labels only. QA: RT-session-monitor-wake
step 13.

## Stays-on agents and agent identity

**Owning spec:** `.compozy/tasks/always-on-agent/_spec.md`. Slices link to this entry and update only what they affect.

- **Native tools.** New `compozy__agent_instance_{create,list,get,pause,resume,archive,check,checks,check_ins,occurrence,reports,away,mark_seen,ensure_main}`, `compozy__agent_activity`, `compozy__session_pending_interactions` and `compozy__agent_memory_{add,replace,remove,search}`, `experimental` for one release. `compozy__agent_create` and `compozy__agent_list` gain identity and kind fields. Tombstoned `compozy__memory*` IDs stay retired.
- **CLI/HTTP/UDS.** `compozy agent instance …`, `compozy agent memory …`; `/api/agent-instances`, `/api/agents/{name}/memory`, `/api/agents/{name}/activity`, `GET /api/workspaces/{workspace_id}/sessions/{session_id}/pending-interactions?descendants=true`; `session.report` and `agent_instance.updated` SSE events; `facets.instances_needing_attention`; workspace archive gains an `instance` blocker. Agent, session, heartbeat and observe payloads gain additive fields. `GET /api/agents/catalog` gains `group=agent`. All additive, ladder (a). OpenAPI and `@compozy/client` regenerate per slice.
- **Extensibility and hooks.** AGENT.md keys apply to extension agents; no manifest change. `agent.heartbeat.wake.before` gains a cancel patch. New `agent.instance.*` events. `extensions/spec-cycle` Orchestrator declares `kind: stays_on`.
- **Config.** `agents.heartbeat.{triage_models,quiet_backoff_cap,max_interval,fatigue_limit,max_concurrent_triage}`, `agents.stays_on.{max_active_instances,approval_timeout,rotation_threshold,max_proposals,triage_timeout}`. `min_interval` and `default_interval` gain runtime meaning for active instances. No `[memory]` table.
- **Workspace data isolation.** `agent_instances` follows workspace scope guards. Agent-created instances pass `workspaceaccess`. User and extension agents share memory across workspaces by recorded operator decision (ADR-007); repository-defined agents keep their own. Stored under `$COMPOZY_HOME` with source scope. Session search stays within workspace access.
- **User state.** Append-only Goose migrations per outcome: new tables, additive columns, lossless heartbeat CHECK rebuild. No file rewritten on upgrade. Session permission fields persist in session metadata, with no `sessions` table change. Older daemons reject new AGENT.md keys; release note covers downgrade.
- **Web.** Agents list, one create screen, agent profile with activity, structured editors, sidebar and Kanban rows, identity on every slug surface, `agent` mention kind. New `AgentAvatar` in `@compozy/ui`, Blobatar dependency.
- **Docs and official skill.** `skills/compozy/references/` gains stays-on-agent and memory guidance; heartbeat docs corrected; site tutorial; `docs/_memory/glossary.md` gains Stays-on agent, On-demand agent, Instance disambiguation.
- **SDKs.** Hook events regenerate `sdk/go/contracts/hook_events_gen.go` and `sdk/typescript/src/generated/contracts.ts`.
- **QA.** Scenarios in `docs/qa/scenarios/` for instances, Kanban, proactive checks, rotation, approvals, memory, create screen and upgrade.

- **Review repairs.** Instance pages authorize before filling the visible page; report cursors require a successor. Dry-run digests are arrays of bounded, redacted summaries, and check-in reads retain bounded audit details. Monitor recovery honors persisted supersession. Restart recovery preserves admitted cadence; manual hook vetoes audit without an occurrence or cadence change. Extension-authored context and Web identities use their recorded profile/workspace. Native diagnostic reads batch provider availability per session. No additional compatibility shim or state migration is needed for these repairs.
- **Repair validation.** The User Memory editor accepts the explicit `@user` selector. Catalog publication includes personal and workspace profile definitions even without a skill registry, using canonical workspace IDs. Memory ownership follows the authored definition rather than a replicated visibility scope: user definitions share notes across projects, while repository overrides retain separate notes. API/native reads and startup projection use the same origin rule. Check-ins selects a placement belonging to the open definition when the definition itself is in User scope.

## Session linked work — 2026-11-02

Owner: `docs/prompts/20261102-1950_backend-task.md`, branch `proto/session-links`.

- Native tools: additive `compozy__session_link` and `compozy__session_unlink`, self-targeted through Scope. Worktree creation records an automatic link without binding.
- Root-review corrections: summary adds integer `pull_requests`; Needs you uses fresh decision facts; pending input only affects Idle/Done with open direct work; catalog search matches direct linked branches/PR numbers before pagination. Add/remove/candidate discovery deny app tokens; reads retain session-read access. Owning evidence: `docs/qa/reports/session-linked-work/backend.md`.
- HTTP/UDS/CLI: additive session links and candidate discovery resources; `session link` lists or adds, `session unlink` soft removes. Existing branch/PR fields retain their meaning.
- Extensibility: optional `forge/pr_search`, `forge/pr_read`, `supports_pr_discovery`, and PR title. Existing providers retain the required three methods. No hooks or config keys change.
- User state: appended migration 00177 creates session links and adds cached PR titles. Soft removal survives automatic refresh. Worktree identity is retained after removal.
- Isolation: session workspace/profile authorization precedes API access; lineage recursion stays within workspace/profile; writes validate session membership. Native tools cannot select another session.
- Web: generated clients include full items and catalog summaries. The following frontend task owns production UI, copy/glossary and live scenario verification.
- Official skill: native tools reference documents self-targeting, unlink and summary semantics.

## Session linked work — 2026-11-02

Owner: `docs/prompts/20261102-1950_backend-task.md`, branch `proto/session-links`.

- Native tools: additive `compozy__session_link` and `compozy__session_unlink`, self-targeted through Scope. Worktree creation records an automatic link without binding.
- Root-review corrections: summary adds integer `pull_requests`; Needs you uses fresh decision facts; pending input only affects Idle/Done with open direct work; catalog search matches direct linked branches/PR numbers before pagination. Add/remove/candidate discovery deny app tokens; reads retain session-read access. Owning evidence: `docs/qa/reports/session-linked-work/backend.md`.
- Round 2 candidate correction: number, #number and same-repository forge links resolve through the existing provider-neutral `forge/pr_read` path before normal search. Cross-repository links are refused. Existing DTOs, native IDs, CLI verbs, hooks/config, persisted state and official skill contract remain unchanged; Web consumes the resolved candidate without a frontend change. Evidence: `docs/qa/reports/session-linked-work/backend.md`.
- Review round: optional `head_repository` co-ships in forge candidates, Go/TypeScript SDKs and generated clients; foreign heads return provider-neutral `session_link_fork_unsupported`. Status follows the branch, and manually selecting a new PR replaces the stored number. No-origin/local-path repositories use a workspace-scoped local identity and no forge reads. HTTP/UDS/native/CLI IDs and inputs are unchanged; page 1 may carry one extra exact candidate. SQLite query/persistence fixes require no schema change. Web consumes daemon ordering and retains existing catalog upserts. Official native-tool documentation and QA scenario are updated; no hook/config change. Evidence: `docs/qa/reports/session-linked-work/backend.md`.
- HTTP/UDS/CLI: additive session links and candidate discovery resources; `session link` lists or adds, `session unlink` soft removes. Existing branch/PR fields retain their meaning.
- Extensibility: optional `forge/pr_search`, `forge/pr_read`, `supports_pr_discovery`, and PR title. Existing providers retain the required three methods. No hooks or config keys change.
- User state: appended migration 00177 creates session links and adds cached PR titles. Soft removal survives automatic refresh. Worktree identity is retained after removal.
- Isolation: session workspace/profile authorization precedes API access; lineage recursion stays within workspace/profile; writes validate session membership. Native tools cannot select another session.
- Web: generated clients include full items and catalog summaries. The following frontend task owns production UI, copy/glossary and live scenario verification.
- Official skill: native tools reference documents self-targeting, unlink and summary semantics.

## Spec-cycle QA remediation — 2026-11-02

The existing B1/B2 audit below owns the wider change. Removed action kinds now terminalize their
Loop run instead of repeatedly retrying into quarantine. Other failure quarantine stays unchanged.
Durable errors name the absent ToolID. Prompt errors for missing agents map to HTTP/UDS 404;
attachment refusals identify unavailable agents or the stored session state. No DTO, native ID,
hook, config, SDK, SQLite, or workspace file shape changes. Web consumes existing error envelopes;
the official skill needs no new operation. Upgrade scenario RT-upgrade-spec-cycle-hard-cut owns QA.
The unreferenced Batuta archive is removed after validating the generated catalog publication.

## Spec-cycle simplification B1 — 2026-11-02

Owner: `spec-cycle-simplify` B1; evidence: `docs/qa/reports/2026-11-02-spec-cycle/B1.md`.
Heartbeat adds `context.include: work_log` and read-only workspace work hints, without new native
IDs, CLI verbs, HTTP/UDS DTOs, hooks, config.toml keys or SQLite shapes. Canonical workspace
containment applies before reads; User/global scopes collect no file. Managed automation sync
preserves references to absent loops and fails locally on execution. Other validation errors
remain errors. No extension resources or user task files are deleted. The official skill and
Web source selector co-ship in B2/F1; release/scenario QA belongs to the integration slice.

- **Owning spec.** `.compozy/tasks/spec-cycle-simplify/_spec.md`. Slices link to this entry and update only what they affect.
- **Native tools.** `ext__spec_cycle__*` removed, a recorded hard cut. No `compozy__*` change.
- **CLI/HTTP/UDS.** No route or DTO change; removed loops fail with a not found error.
- **Extensibility and hooks.** `spec-cycle` drops `tool.provider`. Hooks unaffected. `HEARTBEAT.md` gains `work_log`.
- **Config.** No `config.toml` change.
- **Workspace data isolation.** The collector reads one file inside the workspace root and rejects paths outside it.
- **User state.** `.compozy/tasks` is untouched. New optional `.compozy/work-log.md`. Stored overrides of removed loops stay inert. No SQLite change.
- **Web.** Check-ins editor gains the `work_log` source; sample-name fixtures stay.
- **Docs and official skill.** Update `skills/compozy/references/{tools-and-skills,loops,agent-definitions}.md`, site loop examples, extension docs, migration guide.
- **SDKs.** Unaffected.
- **Catalog.** Batuta removed, regenerated through `cmd/compozy-catalog`, with a release-note block.
- **Repository tooling.** `scripts/postinstall.sh`, `.codex/scripts`, `CLAUDE.md`, and the authoring playbook change with the skill removal.
- **QA.** New scenarios for conductor, orchestrator, authoring, upgrade and merge gate; existing spec-cycle scenarios updated.


## Spec-cycle resource-only cut — B2 (2026-11-02)

Owner: `spec-cycle-simplify` B2; contract: `_spec.md`, `_dx.md`, ADR-001 through ADR-004 in the workspace-root spec directory.

- Native tools: remove the three `ext__spec_cycle__*` tools, their provider and import-pattern adapter; retain generic extension workspace authority checks.
- Extensibility: resource-only manifest; four self-contained agents, two skills, no loops, no tool provider. Hooks, SDKs and config shapes do not change.
- Workspace isolation: implementers own isolated worktrees; an unbound conductor uses absolute spec paths and one `_run.md` owner. User task files are untouched; B1 owns persisted-reference upgrade coverage.
- Catalog: delist Batuta through the publisher; installed copies are untouched. Keep historical archive bytes available, consistent with existing catalog delisting policy.
- Official skill: update resource inventory and agent-led delivery guidance in `skills/compozy/references/`.
- Web/site impact: F1 owns bundled catalog lists and site docs. I2 owns workspace skill removal, release notes, migration guidance and QA scenarios. QA-001/002 exercise prompt behavior after integration; this slice checks parsed resource contracts and real catalog publication.

Owning suites: `extensions/spec-cycle/embed_test.go` (UT-008, UT-009, UT-012), `cmd/compozy-catalog/main_test.go` (UT-013), daemon extension-provider/schema suites and bundled publication/boot-rebuild integration suites. Full gates and live journeys remain integration/CI responsibilities.

B2 repair round 2 (ASTRA-002): saved automation loading also defers missing-output-schema
errors on the same retired-tool node (review respond and result contracts). Other nodes and
independently malformed contracts remain strict. No wire, config, hook, SDK, Web, or official
skill contract changes; persisted definitions and workspace files remain untouched. IT-005
coverage extends the existing starter and daemon reopen suites; QA-004's
`RT-upgrade-spec-cycle-hard-cut` includes these saved shapes and the malformed control.

## Session linked work — 2026-11-02

Owner: `docs/prompts/20261102-1950_backend-task.md`, branch `proto/session-links`.

- Native tools: additive `compozy__session_link` and `compozy__session_unlink`, self-targeted through Scope. Worktree creation records an automatic link without binding.
- Root-review corrections: summary adds integer `pull_requests`; Needs you uses fresh decision facts; pending input only affects Idle/Done with open direct work; catalog search matches direct linked branches/PR numbers before pagination. Add/remove/candidate discovery deny app tokens; reads retain session-read access. Owning evidence: `docs/qa/reports/session-linked-work/backend.md`.
- HTTP/UDS/CLI: additive session links and candidate discovery resources; `session link` lists or adds, `session unlink` soft removes. Existing branch/PR fields retain their meaning.
- Extensibility: optional `forge/pr_search`, `forge/pr_read`, `supports_pr_discovery`, and PR title. Existing providers retain the required three methods. No hooks or config keys change.
- User state: appended migration 00174 creates session links and adds cached PR titles. Soft removal survives automatic refresh. Worktree identity is retained after removal.
- Isolation: session workspace/profile authorization precedes API access; lineage recursion stays within workspace/profile; writes validate session membership. Native tools cannot select another session.
- Web: generated clients include full items and catalog summaries. The following frontend task owns production UI, copy/glossary and live scenario verification.
- Official skill: native tools reference documents self-targeting, unlink and summary semantics.

### PR #1161 backend review corrections

Updates the Session linked work audit above. Native link/unlink metadata and risk inventories now include both existing mutating tool descriptors. HTTP/UDS routes and DTOs, CLI verbs, hooks, config and official `skills/compozy/` instructions retain their existing shapes. Legacy forge providers need only their original required methods; discovery methods remain optional. Automatic upserts enrich worktree identity while retaining provenance and unlink tombstones; no schema or migration changes. Link mutations wake the child and each ancestor within the same workspace/profile, with visited IDs bounding cyclic lineage. Web consumes existing catalog upserts to refresh rolled-up summaries. QA additions are in `ET-session-pull-request-link`; evidence and limits are in `docs/qa/reports/session-linked-work/backend-fixes.md`.

## Stays-on hardening

**Owning spec:** `.compozy/tasks/stays-on-hardening/_spec.md`. Slices link to this entry and update only what they affect.

- **Native tools.** New experimental `compozy__agent_skill_propose`, `compozy__agent_skill_reviews`. `compozy__session_approve` narrowed for stays-on callers. `compozy__goal_control` refuses `set` and `replace` on a main session. `compozy__tool_approvals_set` and `compozy__tool_approvals_revoke` are denied to stays-on lineages. `compozy__subagent_delegate` description updated. Automation trigger tools accept target `agent_instance`. `compozy__session_prompt` accepts `agent`; instance list reads peers.
- **CLI/HTTP/UDS.** `compozy agent skill review …`, `/api/agent-skill-reviews`, instance read fields, trigger target flag.
- **Extensibility and hooks.** `agent.instance.paused` covers daemon-set pauses. `session_approval` and `permission_rules` dropped from extension and marketplace definitions. `ext.*` and `webhook` can reach instances. Generated SDK contracts regenerate.
- **Config.** `agents.stays_on.unattended_turn_limit`, `[providers.<id>] reviewer_mode`, global and profile only. AGENT.md `permissions` values `approve-edits` and `auto`; new `session_approval` and `permission_rules`.
- **Workspace data isolation.** Skill reviews and events are workspace and profile guarded; trigger targets stay inside the trigger's scope. `session_approval` improves isolation by default.
- **User state.** Append-only Goose migrations: additive columns on wake state, new tables including paused runs, one lossless `automation_triggers` rebuild. No file rewritten on upgrade. Session permission fields persist in session metadata, with no `sessions` table change.
- **Web.** Pause copy, reports, permission editor, approval scope, hover card, review card, trigger target. No new page.
- **Docs and official skill.** `skills/compozy/references/` runtime, agent-definitions, loops, tools-and-skills (corrects line 260), new skill-authoring reference; site tutorials; glossary.
- **QA.** `docs/qa/scenarios/` for pause and brake, held wakes, approvals, permission rules, skill review, events, compaction; extend `MS-web-stays-on-reports.md` and `RT-session-monitor-wake.md`.
- **Final review corrections.** Daemon-originated tool approvals skip `permission_rules`; deny path rules match regardless of letter case; `approve-edits` and `auto` ask for edits without a contained location and for requests of kind `other` or no kind. `reviewer_mode` is always present on provider summaries (empty means no reviewer); mixed-case reviewer declarations cannot select a full-access mode. Automation event digests always admit the oldest event, and receipts report `policy_disabled` when effective heartbeat policy disables checks. Copilot declares no reviewer, so its `auto` falls back to `approve-edits`.

## Tailscale embedded node host routing — 2026-11-10

Fix for the bundled `tailscale` connectivity provider failing to establish on hosts whose internet
path is policy-routed away from the main-table default device (Cloudflare WARP, split-tunnel VPN).

- **Native tools.** Not applicable; no tool descriptor changes.
- **CLI/HTTP/UDS.** No verb, route, or DTO change. On affected hosts the provider now reaches the
  control plane instead of returning `503 gateway_provider_degraded`.
- **Extensibility and hooks.** Not applicable; no hook, SDK, or extension-definition change. The
  provider subprocess calls `netns.SetEnabled(false)` before creating its tsnet node, so the
  embedded node's control/DERP dials follow the host routing table instead of `SO_BINDTODEVICE`
  pinned to the main-table default device.
- **Config.** Not applicable; no new key. Silent device pinning is removed unless `ALL_PROXY` is
  configured, where the proxy keeps precedence and a warning is logged; tsnet exposes no dialer
  hook that could offer an opt-in `bind_interface`.
- **Workspace data isolation.** Not applicable.
- **User state.** Not applicable; no schema, migration, or file shape changes.
- **Web.** Not applicable.
- **Official skill.** Not applicable; `skills/compozy/` behavior is unchanged.
- **QA.** `docs/qa/scenarios/RT-connectivity-provider-route.md` records the policy-routed egress
  evidence and the verified private-tier walk: provider up/healthy, live advertised address, and
  a TLS `401 gateway_device_unauthenticated` at the pairing gate.

## MCP and extension hot activation, runtime MCP inventory — 2026-11-14

**Owning spec:** `.compozy/tasks/mcp-extension-hot-activation/_spec.md` (one PR, branch
`feat/mcp-hot-activation`). Slices S1–S9 update only what they affect; slice evidence lives in the
spec directory's `_s*-report.md` files.

- **Native tools.** New `compozy__mcp_list` and `compozy__session_mcp_list` (read) and
  `compozy__mcp_allow` (mutating, always requires operator approval) and `compozy__mcp_import`
  (mutating, approval per permission mode), all in the `compozy__mcp` toolset. `compozy__mcp_status.callable_discovery_note` points to
  `compozy__session_mcp_list`. `compozy__session_prompt` can return `session_mcp_reload_failed`
  (`retryable`, `client_message_id`, `provider_error`). Blocked calls carry repair messages
  (`source_disabled` waiting/removed, `mcp_auth_required`).
- **CLI/HTTP/UDS.** Additive: `compozy mcp list|allow|import`, `compozy session mcp`,
  `compozy mcp auth login --digest`; `GET /api/settings/runtime-mcp-servers`,
  `POST /api/settings/runtime-mcp-servers/{runtime}/{name}/import`,
  `PUT|DELETE /api/settings/mcp-servers/{name}/approval`,
  `GET /api/workspaces/{ws}/sessions/{id}/mcp`; auth begin `definition_digest`; Settings MCP items
  gain `approval` and `callable_in_sessions`; single-session payload gains `mcp_summary`; events
  `session.mcp_reloaded` and `session.mcp_changed`. Generated OpenAPI, TS/Go SDKs and CLI pages co-ship.
- **Extensibility and hooks.** Extension manifests, SDK and bridge unchanged; enabling an extension
  is the consent for its servers and tools. No new hook events; the two session events reach existing
  session-event consumers. Agent or skill sidecars under a workspace root are workspace records.
- **Config.** New `[providers.<id>] runtime_mcp = "load" | "off"` (live, next message; `off` only for
  `claude`, `copilot`, `qwen-code`, else `runtime_mcp_unsupported`). `tools.policy.external_default`
  keeps keys, values and default; its scope narrows to sources without consent. Behavior tightening:
  unapproved project servers no longer start during discovery or probes, and under `ask` they are no
  longer callable after a per-call prompt.
- **Workspace data isolation.** Approvals key on (profile, workspace, source, definition digest)
  and never cross projects or profiles. Session MCP reads and native list/allow/import resolve the
  caller's workspace and profile first. Runtime inventory reads the operator home plus the selected
  workspace root (Settings) or the session's own provider home and working directory (sessions);
  no secret value leaves the daemon.
- **User state.** Append-only migrations `00201_schema.sql` (`mcp_server_approvals`, starts empty)
  and `00202_permission_intent.sql` (idempotent lineage/instance-ceiling marker backfill). The boundary decoder for unmarked rows stays
  one more release and is removed in the release after next (SD-013 user-state regime). Copy writes
  Vault secrets and Settings files; runtime files are never written.
- **Web.** Settings → MCP servers and Marketplace → MCPs group servers by runtime with a filter,
  approval cell, Copy to CompozyOS dialog and runtime switch; Settings → Providers switch; MCP save
  toast says open sessions use it from their next message. S8 adds the composer MCP control and the
  transcript reload line.
- **Docs and official skill.** `skills/compozy/` `SKILL.md` routing, `references/tools-and-skills.md`
  (MCP Activation And Consent, Runtime MCP Inventory; removed the OAuth-only grant and "updates open
  hosted sessions" promises), `references/native-tools.md`, `references/configuration.md`. Site:
  new `docs/mcp/` section (overview, add a server, project servers, runtime servers); updated
  `configuration/config-toml.mdx`, `configuration/mcp-json.mdx`, `extensions/install.mdx`.
  Release note `.release-notes/mcp-hot-activation.md`.
- **QA.** New scenarios mapping E2E-001–E2E-011: `RT-mcp-hot-activation-next-message`,
  `RT-mcp-hot-activation-lineage`, `ET-mcp-signin-from-session-control`,
  `ET-extension-hot-activation-next-message`, `ET-mcp-project-server-approval`,
  `RT-mcp-hot-activation-pi-bridge`, `ET-runtime-mcp-inventory-copy`, `RT-runtime-mcp-switch`,
  `ET-session-mcp-control-states`, `RT-mcp-reload-failure-recovery`, `ET-cli-mcp-runtime-verbs`.
  QA impact notes on `ET-cli-mcp-authorize`, `ET-web-mcp-authorize`, `ET-web-mcp-authorize-manual`,
  `ET-api-mcp-oauth-endpoints`, `ET-web-mcp-status-matrix`, `RT-mcp-stdio-session-reuse`.

CI round 2 repairs retain this impact scope. Default-profile session reads select User/workspace
Settings overlays, config-source consent keeps logical names without resource IDs, and MCP reload
and change events carry durable turn identities. Reloads preserve the accepted provider command.
Failed discovery retains advertised views but disables execution until recovery; one hosted refresh
window shares its discovery listing. Invalid MCP definitions remain readable without auth probing.
The existing QA scenarios and official MCP references reflect these backend corrections; no new Web
surface, hook, config key, SDK shape or database migration is introduced by this repair.

Backend review fixes preserve this scope: consent checks the exact resolved transport definition;
agent policy bounds inherited authority while roots follow current native tools. Session list/status
reads degrade one failing MCP scope and share scope resolution within the request. Sign-out removes
local credentials without network access or an approval gate. Public definition digests use an
installation HMAC key in the private `mcp-digest.key` file; approvals and runtime inventory share it.
Runtime config symlinks resolve through the existing bounded regular-file reader, and inventory
caches are bounded. Hosted projection revisions remain opaque; activation and served receipts use
`Catalog.Digest` for the external tools actually installed. Missing initial list receipts do not
restart list-changed runtimes. Reload/receipt telemetry failures preserve successful operations.
CLI allow/import/session MCP support JSONL and TOON; changed runtime definitions have a distinct
Copy error. `_rf-backend-report.md` records focused evidence, including the real isolated daemon
HTTP/native/CLI read-surfaces check. No additional wire shape, hook/config key or migration is added.

## Failed delegation recovery tail (PR #1686)

Recovery upgrades the wake policy and queues the parent wake on a fresh bounded context after
terminal settlement. Native subagent status/delegate/wake behavior keeps its existing wire shape;
there are no new tools, hooks, extension/config keys, SDK types, or persistence migrations. Workspace
scoping and isolation cleanup remain unchanged. Web consumes the existing terminal/catalog events.
The official skill contract remains unchanged. Service coverage owns cancellation after settlement
and context-aware retry attempts. Release mode delegates all execution and QA validation to main CI.

## Release main-health: instance permission intent

The MCP hot-activation repair preserves stored permission intent when an agent creates an instance
in its own workspace. Cross-workspace creation freezes effective server/tool bounds, and both paths
validate against the caller's live authority. Native `compozy__agent_instance_create`, HTTP and UDS
keep their existing shape; there are no new tools, hooks, config keys, SDK fields or migrations.
Workspace/profile isolation and explicit lists remain bounded. Web and the official skill use the
existing instance and lineage contracts. The existing `TestInstanceNativeCreateJourney` owns exact
runtime/persisted ceiling equality; the approval transport fixture explicitly inherits the workspace
paths before narrowing its permission level. Main CI owns validation in release mode. The affected
QA scenario is `RT-mcp-hot-activation-lineage`; no local verification or runtime lab was run.

## Release main-health: canceled authority reads

Canceled session reads retain an empty effective MCP server set without logging an operational
authority failure. Other resolver failures still warn with session/profile/workspace correlation.
No native tool, CLI/HTTP/UDS shape, hook, extension API, config, schema, official skill or workspace
isolation contract changes. Web navigation and deletion keep their existing request cancellation.
`TestManagerStatusReturnsActiveAndStoredSessions` owns fail-closed reads and diagnostic behavior;
the session-hardening Web E2E retains its unchanged sensitive-data assertions. Main CI owns validation.

## Release main-health: derivation fixture baseline

The browser derivation suite waits for the declaration watcher's initial durable MCP summary before
capturing source fences. Fork/continue still preserve every source entry and the exact fence. This
is test synchronization with the existing `session.mcp_changed` contract; no production surface,
permissions, hook, config, persistence, official skill or workspace isolation behavior changes.
`ET-web-session-fork-from-here` names the same baseline; main CI owns the browser scenario validation.

## Release main-health: layout commands after directional focus

Web commands acting on the focused window reuse the controller's existing pending-focus resolver,
so a tile, unsplit or tab move issued before the focus response lands targets the window just
chosen. The unchanged Tabs-split E2E-010 owns the real browser sequence; the client-op table suite
covers the old client view alongside the newer focus intent. `ET-window-unsplit-four-ways` records
the affected walk. No native tool, CLI/HTTP/UDS shape, hook, extension, config, persistence,
official skill or workspace/profile isolation contract changes. Main CI owns validation.

## Release main-health: derivation target validation

Continue/fork validate source ownership, eligibility and archive state before resolving
the target agent, then validate transcript freshness and message cuts. An unknown agent
therefore keeps its existing `agent_not_found` diagnostic when a CLI preview becomes
stale; valid targets retain `session_fence_conflict`, and receipt replay remains first.
CLI, HTTP/UDS and `compozy__session_continue` share the manager behavior; Web receives
the same existing errors. No route/DTO, hook, extension API, config, persistence, workspace
isolation or official skill change. `ET-cli-session-continue`, `TestContinueSession` and
the unchanged runtime E2E own validation; release CI is the only execution gate.

## Release main-health: accepted layout commands survive disconnect

The shared HTTP/UDS command handler gives accepted window-manager commands an independent,
30-second execution lifetime. Profile selection still precedes admission; workspace authorization,
revision CAS and commit run in order with the same request values after a client disconnect.
Pin and other commands on this route therefore finish saving across an immediate Web reload.
CLI/native window tools, DTOs, hooks, extension APIs, config, schema, official skills and
workspace/profile isolation keep their existing contracts. No Web source or E2E expectation
changes. `TestWindowManagerHandlers` owns admission/cancellation and persisted read-back;
the unchanged Tabs-split E2E-004 and `ET-web-desktop-shell-lifecycle` own browser acceptance.
Main CI is the only execution gate under the release directive.

## Unprompted always-on main restart (GH-1815)

- **Native tools and CLI/HTTP/UDS.** `ensure-main` reports a session conflict for an active
  instance whose main remains stopped after shutdown. Session history uses the existing
  `session.restart_skipped` event, correlated with the lifecycle stop when there is no prompt.
  Heartbeat can deliver its first prompt to a new or reopened unbound main of an active instance.
- **Extensibility, config and user state.** Recovery reuses logical session resume and the
  existing `session.restart.auto_continue` setting. Hook, SDK, config and storage shapes stay
  the same.
- **Workspace and profile isolation.** Recovery requires the current main of the active
  instance and uses existing workspace resolution and permission ceilings.
- **Web, docs and official skill.** Existing instance attention and session events surface a
  refused resume. The official runtime reference documents the behavior and `ensure-main` error.
  `RT-daemon-restart-continuation` and `TestBootResumesInstancesAfterServersStart` cover the first
  Heartbeat, a refused reopen and operator stops.

## Pre-registered remote MCP OAuth and discovery

Owner: [#1839](https://github.com/compozy/compozy/issues/1839).

- **Native tools, CLI, HTTP and UDS.** Existing MCP status and check operations retain their
  response shapes. Discovery reports redacted HTTP, JSON-RPC or connection details. An observed
  rejection of the current bearer credential makes auth status report `expired` when it can
  refresh the credential, or `needs_login` when it needs a fresh sign-in.
- **Config and persisted state.** Keep scopes as individual `auth.scopes` entries. Token responses
  accept comma and space delimiters. The OAuth binding boundary recognizes previously persisted
  comma-joined scopes. Connections record token rejection in the running daemon without changing
  stored rows. A successful refresh or new sign-in clears the rejection for that credential target.
- **Extensibility and isolation.** Outbound Streamable HTTP accepts an SDK-negotiated MCP
  `2025-06-18` session. Authorization remains scoped to the existing target and definition, and
  rejection is tied to the observed credential revision. Hook, SDK, and extension contracts retain
  their existing shapes.
- **Web, docs and QA.** Existing Web status renders the new diagnostic and sign-in state. Updated
  the official MCP reference, MCP setup guide, `ET-cli-mcp-authorize`, and `ET-mcp-protocol-interop`.

## Marketplace install during concurrent refresh

Owner: [#1836](https://github.com/compozy/compozy/issues/1836).

- **Native tools, CLI, HTTP and UDS.** Marketplace installs, previews, inspection and updates
  can enter the package cache while cleanup waits for another operation to publish. A caller
  waiting on the cache can cancel its request. Tool IDs, routes, flags and payloads stay the same.
- **Extensibility, hooks, config and workspace isolation.** Cache cleanup still reads the current
  catalog and installed references after active publications finish. It uses the same home cache,
  workspace and profile selection, and cache budget. Extension, hook, config and storage contracts
  stay the same.
- **Web, docs and official skill.** The existing Marketplace install dialog can load while a
  different source is still refreshing. Existing instructions and controls apply. The concurrent
  refresh scenario is recorded in `ET-agent-plugin-marketplace-install`.

## Retryable hosted MCP bind refusal

Owner: [#1838](https://github.com/compozy/compozy/issues/1838).

- **HTTP, UDS, CLI and native tools.** A hosted MCP bind deadline or projection failure during
  the first bind or an idle rebind returns the existing `session_mcp_reload_failed` refusal.
  HTTP and UDS use 409 with `retryable` and the original `client_message_id`. The CLI and
  `compozy__session_prompt` use their existing error mapping.
- **Web.** The existing composer handler restores the draft and reports “Message not sent”
  for this refusal. The same message can be sent again after MCP recovers.
- **Extensibility, hooks, config and isolation.** The failure occurs before prompt admission
  and leaves the routing, workspace and profile boundaries intact. No extension contract,
  hook, config key, persistence schema or migration changes are needed.
- **Docs, official skill and QA.** The MCP reference and `RT-mcp-reload-failure-recovery`
  describe first-bind and idle-rebind recovery. Initial and subsequent hosted projections record
  a fixed cause class in daemon logs when they fail.

## Hosted MCP catalog discovery

Owner [#1850](https://github.com/compozy/compozy/issues/1850).

- **Native tools and CLI/HTTP/UDS.** The hosted handshake returns ready tools while the daemon
  discovers external catalogs. Session MCP list surfaces report why a configured server is missing.
  Explicit checks force upstream discovery and keep the previous catalog after failure.
- **Workspace and profile isolation.** Upstream subscriptions follow the resolved source and
  credential binding. Background discovery requires a live session bind with source authority
  and project consent. Sessions share one fallback refresh per binding. Servers without a live
  subscription use the longer of the server's `ttlMs` hint and a 60-second minimum, with a
  two-minute default. An unchanged listing retains the shared projection. Shared projections
  use the registry's visibility class, including profile, workspace and effective session policy.
- **Extensibility, config and user state.** Existing declaration formats, generated API shapes,
  extension and hook interfaces, and persisted state support the same inputs. Hosted updates use
  the existing tool-list notification.
- **Web, docs and official skill.** The MCP controls render the existing state and reason fields.
  The MCP docs and tools-and-skills reference explain discovery, refresh and cooldown.

## Always-on daily spend guardrails

Owner [#1848](https://github.com/compozy/compozy/issues/1848).

- **Configuration, CLI, HTTP and UDS.** The operator sets optional daily token
  and estimated USD limits per always-on instance. CLI and API use the same
  validation, scope and resume policy. An application credential cannot set
  limits or resume a daily budget pause.
- **Runtime and persisted state.** Canonical Done receipts charge the nearest
  owning instance for the daemon's local day. Replay preserves the original
  receipt and budget warning. The next autonomous turn checks confirmed usage
  before dispatch, including each autonomous input in a queued batch.
  Existing queue entries retain their recorded human ingress on upgrade.
  Concurrent in-flight turns can exceed a cap, and one
  confirmed unpriced receipt holds further autonomous turns under a USD cap.
- **Isolation and recovery.** Receipts are profile-scoped and provenance-only
  links remain independent. Startup and live recovery reconcile the durable
  session ledger. Queue holds preserve input for eligible operator resume.
- **Native tools, Web and QA.** The instance payload and compact read tools
  expose limits and current usage. Existing attention surfaces carry the
  warning and pause. The official heartbeat guide and
  `RT-always-on-daily-spend` record the operator workflow and validation.

## Idle MCP projection refresh

Owner: `perf/mcp-poll-churn`.

- **Native tools and CLI/HTTP/UDS.** Session summaries and hosted streams retain their existing
  refresh intervals, event payloads, and call-time authorization. A hosted bind can reuse its
  immutable catalog when the observed inputs and projection epoch agree. Instance adoption,
  ancestry changes, and check-in authority are observed at the existing refresh cadence.
- **Hooks, config and extensibility.** The same catalog discovery, authored config watcher,
  approval, and tool-call paths supply the projection inputs. External provider health and native
  availability retain their bounded rechecks. Native availability dependencies come from the
  bindings. Check-in authority includes the authored definition, committed approval, and main
  session ceiling. A check-in summary also honors changes to the workspace configuration fence.
- **Workspace and profile isolation.** Read batches share external inputs by their declared
  provider scopes and share tool views by effective visibility. Runtime inventory dependencies
  identify the exact accepted runtime context and its observed file revision. Instance and
  approval identities read committed rows under the original profile and workspace rules. Cold
  builds check that the instance, check-in binding, and approval inputs they consumed match the observation.
- **Official skill, Web, docs and QA.** The MCP settings, summary events, hosted tool notifications,
  and existing operator journeys use the same timing and contracts.

## Derived session admission and inherited transcript

Owner: [#1885](https://github.com/compozy/compozy/issues/1885).

- **HTTP, UDS, CLI and native tools.** Preview reports the native fork refusal reason. Derive and
  preview report retryable `derive_source_busy` after a bounded conversation lock wait. Continue
  returns the acknowledged first message before the runtime binds. A failed bind is visible on the
  child and same-key retry. HTTP and UDS also expose an inherited transcript page. CLI and native
  history continue to read the session's own events.
- **Extensibility, config and storage.** Existing workspace replay budgets and hook entry points
  apply. Derived session metadata stores the cut and counts. The current source owns the transcript
  rows. Preview and derive log lock, read, bound, commit, and native clone timing.
- **Workspace and profile isolation.** The inherited read authorizes the child before looking up
  its recorded source. It requires the same workspace and profile and the derive epoch and generation.
  Archived, moved, deleted, or invalidated sources use the same unavailable response.
- **Web, docs and QA.** The inherited block can page the source without including those entries in
  the child's search, outline, or totals. The runtime skill and session lifecycle docs define the
  read and retry behavior. `RT-session-derive-retry` and `RT-session-derive-native-fork` cover the
  changed daemon expectations.

## Quiet supervision after ACP tool failure

Owner: [#1887](https://github.com/compozy/compozy/issues/1887).

- **Runtime and public surfaces.** Each provider update renews the existing quiet window.
  The recent-progress signal remains available to CLI, HTTP, UDS and native tools.
  The watchdog measures observed silence without adding the signal's freshness interval.
  A failed ACP tool result followed by silence reaches the existing warning and verified
  inactivity stop. The tool result remains turn activity and the provider can recover during
  the configured grace.
- **Configuration, extensibility and isolation.** Existing thresholds, event payloads, stop
  hooks and workspace scoping apply. There are no new config keys or storage changes.
- **Web, docs and QA.** The existing working status shows the quiet warning and the stop
  lifecycle carries the inactivity detail. The official runtime guidance and
  `RT-session-native-stop` describe the silence window and the failed-tool case.

## Rename devices and computers — 2026-11-29

- **Native tools.** Adds controller-only `compozy__account_device_list` (read),
  `compozy__account_device_rename` (open_world), and `compozy__computer_rename` (open_world, `id`
  `local` renames this computer). Both renames change shared CompozyOS Cloud state, so they ask at
  `approve-edits` and `auto` like `compozy__computer_add`. They return `tool_not_forwardable` for remote callers like the
  other computer tools. `compozy__remote_status` output gains `name`.
- **CLI/HTTP/UDS.** Adds `compozy account devices list|rename` and
  `compozy computer rename <local|name|id> <new-name>`. `PATCH /api/remote` accepts optional
  `name`; `GET`/`PATCH /api/remote` return `name`. `PATCH /api/computers/{id}` keeps its shape, but
  a `name` change now renames the computer on Compozy Cloud before storing it locally and fails with
  `computer_rename_rejected`, `computer_rename_not_allowed`, or `computer_rename_unavailable`
  without a local change. Cloud names are 1 to 128 bytes without control characters.
- **Extensibility, hooks and config.** No new config keys or hooks. Existing `computer.changed` and
  account profile events carry the new names.
- **State and isolation.** Global migration `00235` adds `remote_identity.name` (default `''`,
  lossless). Device renames do not change the account security epoch or add security events.
  Remote principals keep the `PATCH /api/remote` commit checks.
- **Web, official skill, docs and QA.** Settings → Account → Devices gains a Rename action
  (own device, or any device when trusted for admin), Settings → Computers → This computer gains a
  Computer name row once linked, and both share one `SettingsRenameDialog` with the computer rename.
  A host renamed from another controller keeps advertising its own name until it is renamed with
  `compozy computer rename local`; peers and the hosted browser read the Cloud name. The official
  `computers.md` reference, the controller, remote-host, and account security docs, the glossary
  Device entry, `RT-computers-rename`, and a release-note fragment describe the behavior.

## Session ACP command invocation — 2026-12-09

Owner: branch `spec/acp-commands`.

- **CLI / HTTP / UDS:** new `POST /api/workspaces/{workspace_id}/sessions/{session_id}/commands/{name}/invoke` on HTTP and UDS returns a 202 `{session_id, turn_id, kind, resolved_command, advertised, status, replayed?}` receipt. New error codes: `invalid_command`, `command_not_agent_scoped`, `command_unavailable`, `command_not_advertised`, `catalog_revision_mismatch`, `command_rewritten`, `command_agent_mismatch`, plus existing `session_busy` and `session_not_promptable`. The route is app-access denied: only authenticated human operator ingress is accepted. Existing `GET /commands`, `/prompt`, and `/compact` keep their shapes.
- **Native tools / config:** no native tool ID or config key changes; the Web, HTTP, and UDS surface carries the command receipt. Builtins (`/side`, `/goal`, `/worktree`, `/run`) and skills never reach the new endpoint.
- **Runtime semantics:** the received command is forced to ACP `agent_command` delivery (no system prompt or sections, including the first turn). The command path uses reject-if-busy instead of the /prompt steer default and refuses a stopped session without auto-resume. Advertised `compact`/`compress` route through `RequestCompaction` with operator provenance; an unadvertised compaction is sent only with `allow_unadvertised=true` and never fabricates `compaction_unsupported`. A pre-submit hook that rewrites the text returns `command_rewritten`; a denying hook still blocks.
- **Idempotency:** `message_id` and `idempotency_key` must be provided together and reuse the durable prompt admission store; a replay returns the same turn with `replayed: true`. `expected_catalog_revision` guards a stale catalog read.
- **Web:** the session inspector lists the daemon command catalog with lane, availability, reason, and revision, and can run agent commands; a `command_not_advertised` refusal offers a confirmation dialog before retrying with `allow_unadvertised=true`, and its receipt reads "Sent (not advertised)". The context rail offers Compact now when advertised and Send /compact anyway (receipt "Sent (not advertised)") when not. The composer claims whole-message `@agent:"command args"`, suppresses the mention picker, and rejects a different agent with `command_agent_mismatch`.
- **Docs / QA:** update `ET-session-compact-now`, `ET-session-command-catalog-parity`, and journey `J-use-session-slash-commands`. Automated owners: `internal/command/lookup_test.go`, `internal/session/agent_command*_test.go`, `internal/api/core/session_command_invoke_test.go`, the session adapter suite, and the mention-model parser suite.

## Session-scoped tools require a caller session — 2026-12-09

Owner: session-scope-required spec, branch `spec/session-scope-required`.

- **Native tools.** Adds `session_required` to the documented reason set. `compozy__monitor_create`,
  `compozy__monitor_list`, `compozy__monitor_cancel`, `compozy__notify` and `compozy__agent_memory_*`
  without a caller session classify the error internally as `session_required`, with the static
  `operator_cause: session_id is required` and recovery guidance; previously they returned
  `tool_invalid_input` / `schema_invalid` without a cause. Input schemas are unchanged: the session
  remains dispatch scope (`--session`), never an input field. With a session, behavior is unchanged.
- **Availability.** The monitor, notifications and agent-memory availability groups now also require
  `scope.SessionID` and stay scoped (`Shared: false`), so `tool info`/`tool list` report
  `unavailable`/`callable: false` without a session and never reuse one scope's answer for another.
  Admission precedes input validation, so a sessionless call reports the scope before any schema
  error; with a session the existing schema-first order is unchanged.
- **CLI / HTTP / UDS.** During v0.8.7 error payloads preserve HTTP 400 / `tool_invalid_input` / `schema_invalid`,
  while cause and recovery explain the missing session and warn that v0.8.8 changes the code to
  `tool_denied` / `session_required`. The reason-code enum
  in the OpenAPI document gains `session_required`; no route, DTO or config key changes.
- **Extensibility, hooks and state.** No new tools, hooks, extension contracts, config keys,
  migrations or persisted shapes. `session_denied`, `session_lineage`, and the `goal_get`/
  `goal_report` contract are unchanged.
- **Official skill, docs and QA.** `skills/compozy/references/tools-and-skills.md` notes that session
  tools need `--session`; `ET-compozy-native-tool-invocation` gains the re-walk contract, and a
  release-note fragment describes the classification change. Web is unaffected.

## Loop run usage Host API — 2026-12-02

Owner: `run-usage`.

- **Extensibility and hooks.** Adds the read-only extension Host API method `loops/usage`, protected
  by the new `loop:read` consent. It reports the measured usage of a workspace-scoped run and its
  direct children; no hook, config key, native tool, or CLI surface changes.
- **Workspace isolation and state.** The handler resolves and binds `workspace_id` before reading.
  Foreign runs remain not found. It uses the existing `loop_runs.parent_loop_run_id` column through
  the run-list filter; there is no schema or migration change. Missing child reads make the result
  incomplete and are not estimated into totals.
- **SDK, docs and QA.** The Host API catalogue adds `HostAPIMethodLoopsUsage`; code generation must
  update the protocol constants, method aliases and registry, and generated Go/TypeScript SDK maps.
  Extension permissions and Loop running docs describe the method. Handler coverage owns self,
  nested, missing-child, foreign-workspace, and no-children cases.

## Antigravity ACP parity with T3 Code — 2026-12-07

Owner: `agy-t3code-parity` (no issue, operator request).

- **Native tools and CLI/HTTP/UDS.** No tool ID, CLI flag, route, or DTO changes. On a native `agy`
  session, a hosted `compozy__*` call now carries the same provider tool name as on other providers,
  so `compozy__subagent_delegate` and `compozy__session_prompt` project their cards. A hosted call
  keeps the tool input that `agy` sent. Native `agy` command, edit, and step-list events carry the
  tool names `Bash`, `Edit`, `Write`, and `TodoWrite`. The adapter adds the input keys those cards
  read and removes no key that `agy` sent. A command with a non-zero exit code is a failed tool
  call. Events stored before this change keep their title-shaped tool name and still render.
- **Extensibility, hooks and config.** Tool hooks and tool metrics receive the normalized tool name
  for native `agy`. A native `agy` command with a non-zero exit code now dispatches
  `tool.post_error`, not `tool.post_call`, the same as other providers. The agent-event hook path
  now recognizes a hosted `compozy__*` call on native `agy` as a native tool, so it no longer
  dispatches a second set of tool hooks for that call. No config key changes.
  `ParseLaunchCommand` semantics stay the same. Native launch detection accepts every value flag
  that `agy acp --help` lists.
- **State and isolation.** No SQLite change. A command list that an agent advertises with no active
  prompt reaches the session state. It records no event and creates no turn. Only the current
  process of a session can change the list, and only for its confirmed ACP session id. A process
  change still clears the list, as before. Other updates with no active prompt stay dropped, and
  are now counted and logged at debug level. A probe that opens a discarded
  native `agy` session deletes the files of that session under the effective launch home
  (`.gemini/antigravity-cli`). It deletes only ids that the probe created, after the process exits,
  and never when a data-location flag is set. A successful native `session/new` clears a stored
  `needs_login` verdict of the same identity. Replayed history sent to native `agy` gets a word
  joiner after the slash of a command-shaped token. Stored events stay unchanged. Goal resolves
  its compaction command from the command list of the live session, the same source that manual
  compaction uses. It reads the stored events for a stopped or absent session.
- **Web, official skill, docs and QA.** No Web change: the transcript reuses the existing command,
  edit, and checklist cards. The provider guide describes the question form, early slash commands,
  and probe cleanup. `RT-agy-acp-provider` lists the steps. The live walk is pending.
  `skills/compozy/` needs no change.


## Verdict session hardening

Owner: [#2123](https://github.com/compozy/compozy/pull/2123).

- **Host API and contracts.** `sessions/verdict` keeps the text when stop or archive fails and
  reports `completed_degraded` with `stop_error`/`archive_error`; the token ceiling cancels during
  the turn and returns the marked partial text; cancellation and deadline use distinct `canceled`
  and `deadline_exceeded` codes; `resource_exhausted` carries a stable `code` beside `reason`;
  `invocation_id` persists as `origin_invocation_id` in lineage; a requested runtime is narrowed by
  the same session policy gate before creation. `sessions/usage` admits a user-scope session
  without `workspace_id` when it belongs to the caller's profile and the caller holds `session.read`.
- **Extensibility and isolation.** No new config keys. The policy gate reuses the agent/workspace
  runtime resolver, and the verdict envelope remains system, verdict-only, and deny-all. User-scope
  usage hides foreign profiles and still requires the workspace binding for workspace sessions.
- **Web, docs and QA.** No web change. `RT-extension-verdict-sessions` covers degraded teardown,
  typed codes, user-scope usage, runtime policy, and invocation provenance. The boot reaper retries
  archive only for host-visible verdicts, leaving stopped Loop judge records visible.

## Agent switch on remote computers and in-place source replacement — 2026-12-09

Owner: [#2192](https://github.com/compozy/compozy/issues/2192). Follow-up: [#2202](https://github.com/compozy/compozy/issues/2202).

- **HTTP, UDS, CLI and native tools (additive).** `ContinueSessionRequest` accepts optional
  `replace_source`. `compozy session continue --replace-source` and `compozy__session_continue`
  input `replace_source` expose it. Omitted or false keeps the previous behavior and receipt
  fingerprint. A replacement uses stop-class approval and refuses a caller it would stop. Session
  payloads add the current successor id and `supports_source_replacement`. Workspace detail keeps
  `providers` and adds opt-in `profile_providers` with an unavailable indicator. New refusals:
  `session_replaced` with `details.successor_session_id`, and `derive_source_busy` with
  `details.work`. OpenAPI and the Go and TypeScript SDKs co-ship through `make codegen`.
- **Storage.** Additive migration `00238_schema.sql` adds `session_replacements`. Deleting the
  successor removes its edge and restores the predecessor. Existing rows are unchanged (SD-013).
- **Lifecycle.** A replaced source is frozen, read-only history. Prompts, Clear, Rewind, Goal
  start and replace, Task Run binding, monitors, reply watches, new children and side chats, Later, recursive
  delete, attachment writes, lineage edits, pin changes, placement moves, renames, runtime selection,
  and worktree binding refuse it with the current successor id. Automatic titles and pre-stop hook
  patches preserve its name. Mark-seen continues to update the operator's read state.
  Completed prompt receipts preserve their resolved runtime defaults. Exact retries recover the
  original result after a model change or replacement. A Goal response completes its transcript turn.
  Its existing children keep their lineage, can resume, and follow the successor as their
  displayed parent in archive, Later, Pinned and Kanban. A running child under any predecessor
  blocks another switch. Cleanup retains the structural parent of an archived worker. A dedicated
  daemon worker retries an unfinished source stop with per-edge backoff (5 s to 5 min).
  When the request includes a first message, stop eligibility starts after its durable admission.
  Boot uses the same eligibility rule for each pending stop.
- **Extensibility and hooks.** Replacement runs the existing stop lifecycle and its hooks. The
  extension `sessions.list` hides replaced sources. No new hook event or config key.
- **Workspace, profile and computer isolation.** Remote agent catalog, Continue, provider options,
  terminal quotes, detail reads and window landing use the source computer and profile. Public
  lists exclude replaced sources before pagination, totals and facets. Internal inventory keeps
  them. The remote agent and instance catalogs still require `settings:write` (#2202).
- **Web, docs, official skill and QA.** The composer picker and "Continue with another agent…"
  work for remote sessions and replace the source in its window. The child keeps the folder, pin,
  position and the earlier conversation across replacement, Continue and Fork links. On an older
  remote daemon, Continue opens the child in the same window and keeps the source in the list.
  `COPY.md`, the glossary,
  `sessions/index.mdx`, the CLI reference, `skills/compozy/references/native-tools.md` and
  `ET-web-session-continue` describe the behavior. This supersedes the 2026-12-05 entry's "source
  is never mutated" and "remote computers get no picker".

## Swarm and extension session panels (`.compozy/tasks/swarm/_spec.md`; S1–S26)

Final entry for the whole spec. Slice IDs name the owner of each surface. The spec owns the contract.

- **Native tools and CLI:** eighteen bundled `ext__swarm__*` tools run through the existing tool surfaces and
  `compozy tool invoke` (S4, S5, S7, S11, S23). New core tools: `compozy__session_panel_list|read` (S14) and
  `compozy__session_tool_grant_list|revoke` (S10). New CLI: `compozy session panel list|read` (S14) and
  `compozy session tool-grant list|revoke` (S10). Session describe shows `annotation`, `stopped_by` and
  `tool_grants` (S1, S6, S10). Extension tool requests carry a daemon-stamped `caller` and
  `subject_session_id` (S3).
- **Extensibility, hooks and config:** manifest `resources.session_panels` with block schema v1 and a
  `panels.write` consent area (S14). Host API adds `sessions/children/create`, compare-and-set
  `sessions/annotate`, `sessions/list` annotation filters (S2), `sessions/prompt` invocation origin,
  `wait`, `when_busy` and `sessions/prompt/status` (S3), the `session.subscriber` capability with
  `sessions/changed`, `refuse_if_stopped_by` and `worktrees/get|remove` (S6), `sessions/events` forward
  paging with turn IDs (S8), `sessions/usage/summary` (S11), `assets/register` (S12) and `panels/badge`
  (S14). View transport adds collection frames and opt-in `resync` (S13). Go, TypeScript and React SDKs
  add the calls and the panel builders (S2, S3, S6, S15). An operator slash command on an extension
  skill grants that extension's own tools at the agent allow-list check only (S10, ADR-008). No new hook
  and no daemon config key. Swarm defaults live in its extension store (`ext__swarm__settings`, S4). The
  web keymap adds `session.panel.toggle` (⌘⌥P / Ctrl+Alt+P) and its palette command (S18).
- **Workspace and profile isolation:** annotations, the `annotated` rollup and annotation filters are
  workspace-scoped (S1). Child creation respects lineage, spawn limits and parent policy (S2, IT-024).
  The Swarm store is one SQLite file per workspace and profile (S4). Panel reads, opens, actions and
  host-filled rows check the owning workspace and profile, and a foreign bound row reads unavailable
  (S14, S20). Assets resolve only for their workspace, profile and extension (S12). Global migrations
  00240 (annotation), 00241 (stop actor) and 00242 (`session_tool_grants`) are additive (S1, S6, S10).
- **Official skill:** `skills/compozy/references/swarm.md` (S8, S23–S25), `session-panels.md` (S14, S15,
  S24, S25) and the tool-grant and native-tool references (S10, S14).
- **Web:** session list fold and lead summary (S9); `@compozy/ui` `ImageCompare`, `MediaStrip`,
  `LaneChart`, `VirtualList` and `SessionPanelToggle` (S17); right-region store with lossless migration of
  the Review and Inspector state (S18); panel host, drawer fallback, auto-open once and actions by
  revision (S19); `list`, `attention`, `feed`, `timeline`, `graph`, `media_strip` and `compare` blocks
  (S20–S22).
- **Docs:** Swarm guide (S8, S23–S25; S26 adds the Messages and Members tabs), Session panels extension
  guide and manifest page (S15), Host API and SDK pages (S2, S3, S6, S11, S12), generated CLI reference
  (S10, S14), glossary "Session annotation" and "Swarm" and `COPY.md` Swarm terms (S1, S8). Release note:
  `.release-notes/swarm-and-session-panels.md` (S26).
- **QA:** `ET-swarm` (S8, steps through S25) and `ET-session-panels` (S14, web host S19–S22). Browser
  coverage: E2E-003 (S9), E2E-004 (S19) and E2E-002 (S26). The integrated live walk of both scenarios
  is pending.


## Swarm wake delivery and lead reminders

- **Tools and isolation.** `ext__swarm__post` and `ext__swarm__done` distinguish saved messages from pending or uncertain wakes. `done` adds optional `not_woken`. When the lead resumes, `ext__swarm__resume` can return a `next` instruction to read held messages. A lookup that leaves the cursor unchanged preserves the wake. Existing workspace, profile, recipient, rate, hop and stop checks still apply.
- **Lifecycle and storage.** Swarm migration 00016 stores the queue entry returned for a lead notice. Finish withdraws matching queued notices. Existing batches keep their content and keys. No daemon schema, hook, configuration, transport or extension SDK changes.
- **Web, docs and QA.** The existing panel header distinguishes past refusals and unconfirmed delivery. The Swarm guide, official CompozyOS Swarm reference and `ET-swarm` cover delivery outcomes. The live walk remains pending.

## Swarm panel attachment and lifecycle recovery — #2239

- **Web, HTTP and SDK:** Panel open accepts the optional shared desktop
  partition header alongside the existing attachment token. Without it,
  older callers use the session workspace. A panel still reads its session
  and extension data from the original workspace and profile. All projects
  uses its own attachment. Browser Retry reads current credentials and
  recovers a rotated attachment. Go and TypeScript generated clients
  expose the optional header, host identity, and resume sequence. Separate
  mounted hosts have independent event counters and streams. A cross-profile
  panel directs the operator to its owning profile. Obsolete panel views expire and provider reload
  closes its views across desktop partitions.
- **Native tools and CLI:** Bundled extension logs are readable by an
  operator in the owning profile when workspace logs are absent. Agents
  receive an explicit refusal for the shared profile-wide log. Swarm list
  adds limits and a cursor. Status returns a persisted read-only snapshot.
  Post, Read and Done retain the shipped inputs with warnings for unknown
  Post keys, limits above 100, more than eight captures, captions over 500
  bytes, and series names over 64 bytes until v0.9.0. Stop, Retire
  and Finish publish their destructive risk. The same workspace and profile
  may read a swarm without joining it.
- **Host API and extension SDK:** `sessions/archive` accepts optional
  `processes: "terminate"` for extension-created children with unchanged
  behavior when omitted. The existing typed Go symbol remains through the
  compatibility release. The extended contract has a separate symbol. Session
  errors retain their JSON-RPC shape and add stable session codes.
  Usage summaries accept optional per-session time windows and report
  incomplete receipt coverage. Annotation results expose whether a session
  is in Later. Bundled Swarm
  uses independent profile/workspace rate budgets and respects structured
  backpressure. No new hook or daemon configuration key.
- **User state:** Additive Swarm migrations 00007 through 00010 preserve
  message history, read cursors and existing swarms. They add per-member
  usage baselines, snapshots, retention and capture cleanup, and search
  indexes. 00011 and 00012 add recovery checkpoints and indexed timeline
  counts. 00013 records wake coverage and 00014 adds timeline checkpoints.
  00015 orders usage samples. Global migration 00246 fences runtime lifecycle
  changes by profile, and 00247 persists incomplete process capture.
  Finished swarms stay indefinitely unless the operator enables
  retention, with a full interval before cleanup begins. Each deletion
  rechecks the current policy and grace period.
- **Docs and QA:** The bundled Swarm skill and member agent, official CompozyOS
  skill, Swarm guide and extension SDK documentation cover archive and
  resume, wake recovery, usage limits, retention and read-only recovery.
  ET-swarm and ET-session-panels, plus the palette, browser identity and
  extension logs scenarios, own the affected QA journeys.

## Composer voice dictation (Refs #1661, #2138)

- **HTTP / UDS & OpenAPI contracts (additive only):** `GET /api/voice` returns `{enabled, max_bytes}`; `POST /api/voice/transcriptions` takes a multipart `file` and returns `{text}`. Both live in the `sessions` remote scope. Errors: `400` missing or empty file, `413` above `session.voice.max_bytes`, `503` dictation off, `502` endpoint failure, `504` endpoint timeout. OpenAPI and generated Go/TypeScript SDKs co-ship via `make codegen`. The request-body limit middleware now takes a per-route upload map so the transcription route gets its own ceiling beside attachments.
- **Configuration and native tools:** new restart-required `[session.voice]` table (`endpoint`, `model`, `language`, `timeout`, `max_bytes`), empty endpoint by default. `compozy__config_*` exposes the five keys; `session.voice.endpoint` is an operator-only trust root (it receives microphone audio), the other four are agent-mutable. The general settings payload (`GET`/`PATCH /api/settings/general`) gains an optional `voice` block; omitting it keeps the current values.
- **Desktop:** the product window grants microphone-only `media` permission requests from the product origin; camera and screen capture stay denied. Packaged macOS builds add the `com.apple.security.device.audio-input` entitlement (with electron-builder's default hardened-runtime entitlements kept) and `NSMicrophoneUsageDescription`; not verified on a Mac.
- **On-device engine (no endpoint):** `GET`/`POST`/`DELETE /api/voice/local-model` report, start (`202`) and remove the download of Whisper large-v3 turbo (ONNX, pinned Hugging Face revision) and the onnxruntime-web WebAssembly runtime it needs, and `GET /api/voice/local-model/files/{file}` serves one verified file (`409` before the download completes, `404` outside the manifest). All four are `AppAccessDenied`. `internal/voice/localmodel` downloads each file once into `HomePaths.VoiceModelsDir` (`~/.compozy/voice-models/<revision>/`), hashing while streaming and renaming only on a SHA-256 match, so a tampered or truncated file is never served; HTTPS-only redirects. `GET /api/voice` gains `language`. The web adds `@huggingface/transformers` 4.3.2, loaded on demand: the model and runtime come from the daemon, not from a CDN, so the embedded web bundle does not grow by the 27 MB runtime. The page CSP adds `'wasm-unsafe-eval'` to `script-src`; `'unsafe-eval'` stays forbidden by `static_test.go`. Hosted-browser mode is left out because its requests need a per-request DPoP proof the model loader cannot sign.
- **Remote computers:** `internal/computers` gives `POST /api/voice/transcriptions` a patient bridge transport whose response-header timeout is `config.MaxSessionVoiceTimeout` (5 m, now the validated ceiling of `session.voice.timeout`) plus 15 s; every other bridged route keeps the 6 s bound. The bridge may not import the API layer (`magefiles/boundaries.go`), so it names the route itself and `TestVoiceTranscriptionRouteWaitsAcrossTheBridge` keeps it equal to `contract.VoiceTranscriptionPath`. `session.voice.max_bytes` is validated between 256 KiB and 100 MiB.
- **Tokens and data:** no provider, model or session is involved, so dictation consumes no tokens. A recording is cut into parts of under 30 s at pauses (target 15 s, ceiling 28 s), each transcribed once while recording continues. The part being recorded is never sent early, so a dictation makes one request per part and the draft only shows final text. Audio is streamed to the configured endpoint and discarded; nothing is written to SQLite, transcripts or logs.
- **Workspace isolation:** no change. The route is daemon-wide and reads no workspace or profile data.
- **Hooks / extension SDKs / CLI verbs:** no change.
- **Web, docs, official skill and QA:** composer action row gains `SessionVoiceButton`, shown when an endpoint is set or the browser can run the on-device model; the first click on the latter opens a consent dialog with the download size, progress and the load into the browser, and dictation starts once the model is ready. Settings > General > Voice dictation shows the downloaded model with a Remove button. While recording, one outlined pill holds discard (left), recording dot, level meter and timer, pause or resume, and a finish check (right); each finished part's final text joins the draft and never changes; the recording dot opens a microphone menu that names the device in use and switches devices mid-dictation (choice kept in browser storage, falling back to the system default when the device is gone); Enter finishes instead of sending, P toggles pause outside text fields, discard offers Undo for 8 s, recordings under 1 s and parts that never hear speech make no request, recording pauses at 30 minutes after sending everything recorded to transcription, a part that fails keeps its audio (retried when another part succeeds and at finish, then a `failed` pill with Retry, keep the text so far, and discard with Undo), and a disconnected microphone transcribes what was captured; Settings > General gains a Voice dictation group; `packages/site/content/docs/configuration/config-toml.mdx` and `skills/compozy/references/configuration.md` document `[session.voice]`; `docs/qa/scenarios/ET-session-composer-voice-dictation.md` covers the journey. `SESSION-REDESIGN-SPEC.md` §10.6 says the reference apps' `ComposerVoiceButton`/`ComposerVoiceRecorderBar` "were evaluated, and are out of Compozy's scope — do not reintroduce them as reference parity"; this change is not a port of those components but a separate, opt-in feature (off by default, no provider or tokens), and the PR asks the maintainer to confirm the scope.

## Preserve streamed transcript text across interleaved `session.mcp_changed`

- **User state / SQLite:** No SQLite schema migration (table definitions and `atlas.sum` unchanged). `transcript.ProjectionVersion` bumps from `4` to `5`; `internal/store/sessiondb/transcript_projection_upgrade.go` repairs only version-4 (and older) entries whose persisted events include `session.mcp_changed` (`ListTranscriptMCPChangedEntryKeysForUpgrade`), clearing stale `transcript_entry_parts` rows while preserving raw event bytes, message identity, generation, and unrelated entries.
- **Public surfaces (HTTP/UDS/CLI/SDK/hooks/config/native tools):** No route, DTO, CLI verb, config key, hook, or `compozy__*` tool change. `session.mcp_changed` continues to appear in `message.parts` as `data-compozy-event` so live-tail MCP invalidation and transcript consumers keep working.
- **Workspace isolation:** No change; projection upgrades stay scoped to each session's `events.db`.
- **Web, docs, official skill, and QA:** No web UI or `skills/compozy/` change required. Updated `docs/qa/scenarios/RT-session-transcript-whitespace.md`; covered by unit tests in `internal/transcript/transcript_ui_projection_test.go`, upgrade tests in `internal/store/sessiondb/transcript_projection_upgrade_test.go`, and `web/e2e/__tests__/session-transcript-whitespace.spec.ts`.
## Notification storm fix, stacked toasts, and parent escalation

- **User state / SQLite:** No SQLite schema or `config.toml` changes. Subagents continue settling with `seen = true`, while spawned child sessions preserve their `done` badge for bell and supervision state without emitting live operator attention pop-ups.
- **Public surfaces (HTTP/UDS/CLI/SDK/native tools):** Additive optional `target_session_id` on `compozy__notify`, `POST /api/agent/notify` (`AgentNotifyRequest`), and `compozy notify --target-session`. Caller identity remains bound strictly from dispatch scope (`session_required` unchanged). Shared `session.ResolveOperatorNotificationTarget` enforces uniform rules across HTTP and MCP: child/subagent callers cannot notify the operator directly (they report to their parent session to escalate), `target_session_id` accepts only the caller session or a public hierarchy descendant in the same workspace and profile (rejecting `triage`, internal verification, side, cross-scope, and cyclic targets), and rate limiting remains keyed to the caller session. OpenAPI and generated clients co-ship via `make codegen`.
- **Stream & lifecycle behavior:** `sessionCatalogBroadcaster` keeps `session_attention_changed` and `operator_notification` live-only (excluded from reconnect replay alongside `mcp_auth_grant_rejected`). Live `session_attention_changed` and `approval_expired` operator notification publication skips non-public sessions (`SessionTypeTriage`, internal spawn roles, verification, side families) and child/subagent sessions while preserving catalog upserts, wait badges, attention hooks, and creator wakes.
- **Workspace isolation:** Escalated `target_session_id` resolution enforces same-profile, same-workspace, public-session, and hierarchy-descendant boundaries at every hop.
- **Web, UI, docs, official skill, and QA:** `<ThemeToaster>` (and `web/proto.canvas.tsx`) switches to stacked mode (`expand={false}`, `visibleToasts={3}`, 5.5 s duration, hover-to-expand) with `@compozy/ui` `Toaster` targeting `toast.custom` inner content (`[data-title]>*>*`) so collapsed background cards keep their floating surface while hidden 4th+ cards stay `invisible` and non-interactive; removed finished pop-up toasts, the overflow ledge toast, and unused i18n keys; added chronological 350 ms micro-batching isolated from resolve retries, stale-`done`-to-`needs-you` grace waiting, 15 s bounded dedup, immediate SSE resolution dismiss plus paginated-safe reactive dismiss, shared 10 s sound cooldown across in-app chimes and OS notifications (`silent`), and `line-clamp-2` on toast bodies and bell row titles/reasons. Updated `internal/daemon/runtime_prompt.go`, `internal/daemon/session_wake_bridge.go` (bounded child agent names preserving `compozy__notify` inside the 240-rune cap), `skills/compozy/references/native-tools.md`, and `docs/qa/scenarios/RT-web-attention-toast-delivery.md`.

## Unified tool calls (`unified-tool-calls`) — 2026-12-20

- **Storage.** S1 adds optional identity, strength, visibility, outcome, presentation and permission attribution fields to `compozy.session.event.v1`.
  S2 upgrades the transcript projection from version 5 to version 6. It preserves event bytes and entry IDs without new SQLite tables.
- **Isolation.** Ingestion reads descriptor metadata once per registry event in the session workspace. Global sessions use the empty workspace ID.
  Only known cache reads outside both workspace and worktree roots can become internal. Unknown roots and failed reads stay visible.
- **Native tools and CLI.** S2 enriches paged events for `compozy__session_events`, `compozy__session_history`, `compozy__session_describe` and their CLI readers.
  Indexed projection reads preserve pagination cursors. The official skill in `skills/compozy/` needs no new commands or flags.
- **HTTP and UDS.** S2 adds optional transcript fields and prompt SSE metadata to the existing frames and regenerates OpenAPI and clients.
  The raw stream retains its origin filter and omits retrospective enrichment.
- **Extensions, MCP and hooks.** S1 snapshots existing `friendly_verb` and `preview` hints, including the MCP `compozy/` keys.
  Title parsing affects display only. Hook dispatch retains `NormalizeHostedToolName` and the original permission resource.
  Only verified Claude and Codex bridges can defer hosted approval. No configuration keys change.
- **Web and docs.** S3 covers prototypes. S4 uses the metadata for live and settled tool rows, grouped activity and permission receipts.
  Product text uses English and Brazilian Portuguese. Descriptor labels retain their original language.
  S5 owns `packages/site/content/docs/sessions/events.mdx`, session QA scenarios and end-to-end verification.

## Early-stop supervision skips group members and derived sessions — 2026-12-21

- **User state.** No migration. Supervision clears a mark that an earlier daemon left on an exempt active session.
- **Public surfaces.** No route, DTO, CLI, config, hook or tool ID change. `attention: "ended_early"` keeps its meaning for other children.
  Swarm members, Swarm helpers, and continued, forked or side sessions settle as `done` or `idle`. Their parent receives no early-stop wake.
- **Extensibility.** The rule reads the session annotation. It applies to every annotated group member except kind `lead`.
  The group extension owns member supervision. Swarm keeps its stall, unread-report and failed-wake notices.
  `extensions/develop.mdx` states this duty for extension authors. A failed annotation read defers the decision to the next supervision pass.
- **Workspace isolation.** The annotation lookup matches the session's profile and workspace.
- **Web, docs, skill and QA.** No Web code change. Both site locales, `tasks-and-orchestration.md` and `RT-session-spawn-wake` describe the exemption.

## Copy-on-write checkouts for Swarm members (`swarm-cow-checkouts`) — 2026-12-21

- **User state (SD-013).** No SQLite, workspace file or layout change. The clone source is not stored.
- **Public surfaces.** One additive live config key: `worktrees.clone_child_checkouts` (boolean, default `true`).
  It applies to later creations only. CompozyOS never writes the key by itself.
  An older daemon rejects a config file that contains it. The release note and the Worktree configuration page tell operators to unset it before a downgrade.
  No CLI verb, route, DTO, event payload or error changes.
- **Native tools.** `compozy__config_get`, `compozy__config_set` and `compozy__config_unset` accept the key. No tool ID or schema changes.
- **Extensibility and hooks.** Any extension that creates a child session with base `caller_head` gets the behavior.
  The host API request and result, manifests and CompozyOS hooks do not change. The Git `post-checkout` hook still runs once.
- **Observability.** The INFO event `worktree child checkout ready` reports `method` and, for plain Git, `reason`.
- **Workspace isolation.** The source is always the caller's own checkout in the same workspace and repository.
  Each accepted file matches the commit. Uncommitted changes and untracked files do not reach the child. Later writes stay in one checkout.
- **Other worktrees and computers.** Operator, `new_worktree`, Loop and subagent worktrees keep plain Git.
  Each computer decides alone. The session move protocol does not change.
- **Web, docs, skill and QA.** No Web change. Both site locales and the official `worktrees.md`, `configuration.md` and `swarm.md` references describe the behavior.
  `ET-swarm`, `MS-worktree-config-bootstrap` and `RT-worktree-reconcile-branch-safety` contain the walk. Linux reflink was not measured.

## Terminals beside the session (`terminal-ux`) — 2026-12-23

- **User state / SQLite:** No SQLite change. `config.toml` gains the optional `[terminal].agent_idle_ttl` (default `10m`, `0s`
  turns it off). A settings write from an older client keeps the saved value.
- **HTTP and UDS:** The terminal reads and both catalog streams accept `include_context=true`. Only then do they return the
  owner session, the foreground program, the input request source, `input_pending`, `terminal.updated` and
  `terminal.input_changed`. Released Web clients validate rows strictly, so the default payload does not change.
  Terminal create accepts the `session_id` query parameter. An older daemon ignores it.
- **Native tools and CLI:** `compozy__terminal_list` returns the owner and the program. Read, wait and a running exec return
  `input_pending`. `compozy terminal open --session` and the SESSION and PROGRAM columns are new. INT now reaches the
  foreground program on Unix.
- **Hooks, extensions and keymap:** No hook changes its shape. The keymap gains `session.terminal.toggle`, with a palette
  command of the same name.
- **Workspace and profile isolation:** A `session_id` outside the workspace or profile of the terminal fails with
  `profile_session_conflict`. Terminal and request reads keep their present scope.
- **Safety:** Prompt detection covers only terminals that an agent opened. It stores the prompt line, never the answer. The
  idle rule closes only a shell that a complete process scan proves idle.
- **Web and docs:** The session header, the conversation, the bell, the session mark, the dock, the launcher and the Terminal
  window change. Text uses English and Brazilian Portuguese. The terminal, shortcut and configuration pages change in
  both languages.
- **Official skill:** `skills/compozy/references/{terminal,configuration,runtime-operations}.md`.
- **QA:** `docs/qa/scenarios/ET-session-terminals-beside-chat.md` owns the new walk.

## Busy pages and long snapshots in the Browser (`browser-burst-snapshot`) — 2026-12-23

- **Behavior.** Each tab keeps up to 8,192 driver events in order while its worker waits for Chromium. A page that starts hundreds of
  requests at once stays open. A full queue still closes that tab as `crashed`, and the daemon log now names the cause.
- **Snapshot.** The accessibility tree follows the page order. Over the budget, it loses wrappers and repeated text first, then other text,
  and controls last. `[ref=…]` numbers follow the new order. A reference was always valid only for its own snapshot.
- **Public surfaces (SD-013).** No field, code, flag, route or tool ID changes. `omitted` keeps its values. Only the text of `tree` changes.
- **User state (L-040), config, hooks, extensibility and isolation.** Not affected. Every paused request still passes its guard, in order.
- **Native tools.** `compozy__browser_snapshot` returns the new tree. `compozy__browser_open` and `compozy__browser_navigate` keep busy pages.
- **Web, docs and skill.** No Web change. The Browser automation page and the official `browser.md` reference describe the cut.
- **QA.** `BR-browser-inspect-checkout` gets steps 12 and 13. They are not walked.

## Case tracking (`case-tracking-view`, issue #2499) — 2026-12-23

- **User state / SQLite.** Two additive migrations: the result of each source in a check-in, and the case ledger. A background backfill builds
  cases from the check-in reports that still exist. Older starts read as missing records. No existing row changes its meaning.
- **HTTP and UDS (SD-013).** New `/api/cases`, `/{id}`, `/{id}/attempts`, `/{id}/events`, `/stream`, `POST` and `DELETE /{id}/outcome`, and
  `GET /api/agent-instances/quiet-check-ins`. Check-in reads gain optional fields and filters. All changes are additive. Local browser apps
  cannot call the case routes.
- **CLI.** `compozy case list|show|attempts|events|conclude` and `compozy agent instance quiet` are new. `compozy doctor` reports the backfill,
  repairs and key conflicts of cases.
- **Ways in.** The palette gains the commands `cases.open` and `cases.quiet_heartbeats` and a search of cases by key, title or URL. The
  Dashboard and session headers link to cases, and the Heartbeat page opens the case of a picked proposal. For that link, `proposals.cases` of
  a check-in is a new optional field on HTTP, UDS, CLI and the native tool.
- **Native tools.** Reads: `compozy__case_list`, `case_get`, `case_events` and `agent_instance_quiet_check_ins`. Write: `compozy__case_conclude`
  (experimental). `compozy__subagent_delegate` accepts `signal_keys` and returns `warnings`. Compact views have closed schemas.
- **Extensibility and hooks.** `heartbeat.source` items accept optional `case_key` and `status`. The request lists them in `features`, in both
  SDKs. No hook changes.
- **Config.** `cases.retention` (default `8760h`, `0s` keeps all, minimum `48h`).
- **Workspace and profile isolation.** Every read applies profile, workspace and origin access. An attempt without access is counted with no
  title, text, agent or project. The stream carries only the ID and the revision.
- **Web and `@compozy/ui`.** Activity gains Cases and Quiet heartbeats. A case has the Path, Lanes, Graph and All events views and the control
  that states a result. `LaneChart` gains optional props. The Swarm graph gives its canvas and link list to the case graph.
  Text uses English and Brazilian Portuguese.
- **Docs and official skill.** New Cases page. The heartbeat, extension and configuration pages change in both languages, with the generated CLI
  and API reference. `skills/compozy` describes the tools, the statements and the source fields.
- **QA.** `RT-case-*`, `RT-web-case-*` and `RT-web-quiet-heartbeats` own the new walks. Five existing scenarios are reset to `untested`. None is
  walked.

## Case tracking gaps (issue #2499) — 2026-12-25

- **HTTP, UDS and SDKs (SD-013).** An attempt gains the optional `waits`, and a period `resolved_at` and `resolved_attempt_id`. `waiting_for`, `native_subagents` and `between` of a gap were in the
  contract and always empty; they now have values. The `creator_missing` gap is now reported. All changes are additive.
- **CLI.** The human output of `compozy case *` changes. JSON and TOON keep their shape. `--since` and `--until` also accept a date and a
  duration, and `--workspace` a name or a path. `compozy doctor` names the agent and the source of a bad `case_key`, in the language of
  the terminal; the item gains `evidence`. `compozy support bundle --no-status` now also omits `doctor.json` and `providers.json`, as its
  help says. The dry run of a
  source previews the grouping of its earlier items, and `new_case` numbers the cases that it would open.
- **Native tools.** `compozy__agent_instance_quiet_check_ins` accepts `workspace`, resolved as in the HTTP route.
- **User state, config, extensibility and hooks.** No change. The new facts come from tables that exist.
- **Workspace and profile isolation.** No new access. The new facts follow the access of their attempt: a denied one shows no request and no wait.
- **Web.** The detail of an attempt shows the request, the reply and who asked. Lanes mark each wait that is over. Text uses English and
  Brazilian Portuguese.
- **Docs and official skill.** The Cases page, the CLI reference and `native-tools-cases.md` change.
- **QA.** `RT-case-lanes`, `RT-web-case-path`, `RT-case-history` and `RT-case-native-reads` gain steps.

## Side chat send and delivery — 2026-12-26

- **HTTP, UDS and SDKs (SD-013).** `POST .../sides` answers when the first message is admitted. Before, it waited for the start of the agent.
  `derivation` of a session gains the optional `first_message` (`text`, `attachments`), present on a side chat until its agent gets that
  message. The change is additive. A failed start is now a state of the side chat and not an error of the POST.
- **CLI and native tools.** `compozy session side open` and `compozy__session_side_open` answer earlier. Their output keeps its shape.
- **User state.** No new field and no migration. A daemon start sends an admitted message that the agent did not get. It does not send one
  that a person stopped or that failed.
- **Config, extensibility and hooks.** No change.
- **Workspace and profile isolation.** No new access. `first_message` is in the session payload and follows its access. Inventory rows omit it.
- **Web.** A sent question moves from the composer to the conversation at once, and the composer takes the next message. A failed open offers
  Edit and Retry. A question that the agent did not get offers Send again. The catalog stream rereads a side chat at most one time per second.
  Text uses English and Brazilian Portuguese.
- **Docs and official skill.** The Side Chats page in both languages, `COPY.md`, and the side chat references of `skills/compozy` change.
- **QA.** `ET-web-side-chat` gains the send, failure, undelivered and restart steps. They are not walked.

## Swarm member restart (`swarm-member-restart`) — 2026-12-28

- **Behavior.** The lead replaces the session of a live member with a new one that has a fresh context. The name, group, working copy, branch,
  commits and uncommitted files stay. The earlier session is stopped, archived and stays readable. A member can do the same for a helper that it
  added. Nothing restarts a member without a call.
- **Native tools, additive.** New `ext__swarm__restart` (destructive, name, brief and `request_id` are required). `ext__swarm__status` adds
  `restarts`, `previous_session_ids` and `restarting` to a member that restarted. `ext__swarm__set_runtime` and `ext__swarm__add` can return
  `restart_in_progress`. New domain codes: `restart_in_progress`, `restart_interrupted`, `restart_incomplete`, `restart_timeout`,
  `limit_restarts`, `member_has_helpers` and `checkout_unavailable`. No tool ID, input or result is removed.
- **Interruption.** The restart is final when Swarm saves the decision to stop the earlier session. Before that point, a failure or 2 minutes
  without progress cancels it. After it, Swarm always finishes it, also after a daemon restart. Retire, finish, stop and stop of one member end an
  unfinished restart first.
- **Sessions after a crash.** A session that the daemon accepted but that got no prompt stays active when the daemon ends without a clean stop.
  The next prompt now starts it, and an explicit stop by an agent, an extension or an automation settles it. Both calls returned
  `session_not_active` before, and only an operator stop worked. A stop by the daemon keeps the refusal. The hook
  `session.pre_stop` runs before each accepted stop and can refuse it, as for a live session. The boot, the schema, the DTOs and the
  error codes do not change. Swarm needs this to send the first message, or to archive a canceled new session, after a crash.
- **User state (L-040).** Swarm migration `00024` is additive: the column `members.restarts`, the table `member_restarts` and the view
  `member_sessions`. No row changes. An older binary refuses the upgraded Swarm store, as after each Swarm migration.
- **Extension Host API and SDKs, additive.** `sessions/children/create` accepts `worktree_id`. It binds the child to a ready checkout that the same
  extension created, on the branch that is checked out now. It excludes `worktree`. A removal of the checkout is refused until the host accepts the child. Existing receipts replay without a change. The Go and TypeScript
  SDKs carry the field. The minimum version of the bundled Swarm manifest does not change, because Swarm ships inside the daemon.
- **Spec Cycle panel.** `ext__spec_cycle__attach` now opens the panel on a real host. The conductor annotation has the kind `lead`, so the host
  sends the early-stop alert. No session can have the old kind, because no attach succeeded before. A session in a worktree can attach.
- **Hooks, permissions and config.** No new hook, permission or key. `session.pre_stop` also runs for a stop after a crash. The time limit and the limit of 20 restarts are constants.
- **Workspace isolation.** Each call keeps the workspace and profile of its caller. An ID of another extension, workspace or profile, and a manual
  checkout, return `worktree_not_found`. The restart never creates, moves, cleans or removes a checkout.
- **Usage.** The tokens and turns of all sessions of a member count in the member, the swarm and the spend limit.
- **Panel.** The member view lists the earlier sessions of a member that restarted. Text is in English and Brazilian Portuguese. The Web team
  presentation reads one more block role, `sessions`. The Web catalogs own its visible words and the word of the status `restarting`, so a
  language change applies to an open panel. An older host shows the secondary state of the row. No new block type, shared primitive or token.
- **Official skill and docs.** The Swarm lead skill, the `swarm-member` agent, `skills/compozy/references/swarm.md`, `extension-authoring.md` and
  `session-panels.md`, the Swarm and extension author guides in both languages, the site catalog and the glossary.
- **QA.** `ET-swarm`, `ET-swarm-spend`, `ET-extension-child-sessions`, `ET-spec-cycle-panel` and `RT-session-prompt-idempotency`.
