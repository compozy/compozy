# CompozyOS Glossary

Canonical vocabulary for CompozyOS. When the corpus is ambiguous (older RFC drafts, older `.codex/ledger` entries, internal Slack/notes), this document is authoritative.

[`packages/i18n/terms.json`](../../packages/i18n/terms.json) has the term of each concept in every interface language. The catalog check rejects a different word. When you add or rename a UI label here, update that list and the messages in the same change.

---

## Core Concepts

### CompozyOS and `compozy`

**CompozyOS** is the public product name used in ordinary prose, UI, package descriptions, calls to action, and formal category language. It names the complete agent operating system: the daemon-owned runtime, sessions and work model, permissions, automation, OS shell, extensibility, and coordination.

**`compozy`** is the command identifier. The binary, `COMPOZY_*` environment variables, Go module path, `@compozy/*` packages, Homebrew formula, socket names, config paths, and `compozy__*` native tool IDs keep this spelling. CompozyOS is the product; `compozy` is its command. Do not use `CompozyOS Runtime` as a separate product name; `CompozyOS runtime` is descriptive prose when the runtime specifically matters.

### Daemon

The local background runtime process. It owns state, executes work, and serves every control surface. `daemon` is the canonical word in code, config, CLI, specs, and runtime docs.

**UI label:** "CompozyOS" (for example, "CompozyOS is running"). Never "daemon" on an end-user surface.

---

### ACP

**Agent Client Protocol** — the standard CompozyOS uses to talk to agent CLIs, spoken over JSON-RPC/stdio to a spawned subprocess. CompozyOS is an ACP host; Claude Code, Codex, and Cursor are ACP-compatible agent CLIs it drives.

**UI label:** none. Expand the acronym on first use in end-user prose; reference and protocol docs may use `ACP` directly.

---

### Session

A durable managed agent run: saved history, resumable state, and the same view from CLI, API, and web. Prefer `session` over `chat`.

**UI label:** "session" — already everyday English. Gloss it on first use rather than aliasing it.

**Derived sessions** (lineage `kind`; copy rules in `COPY.md` §6 "Session Continue & Fork Terms"):

- **continue** — carry a conversation into another agent, runtime, or declared route. In the Web, the conversation keeps its place and the source stops. UI: "Continue with another agent…" and "Switched from {agent}". API callers opt in to replacement.
- **fork** — a conversation fork: a second session with the same agent and the conversation up to a point. UI: "Fork session…", "Fork from here", "Forked from …". Unqualified `fork` means this; worktree and Loop forks are always qualified.
- **recovery** — an empty restart of a session whose runtime cannot be resumed. UI: "Restart in a new session" — never "fork".
- **side** — a side chat: a hidden user session that answers a side question about its source session while the source keeps working. Listed only under its source (never in the session list, board, search, or palette) until promoted; deleting the source deletes its side chats. A side chat can choose its own agent and runtime, take files, switch agents in place (`continue` with `replace_source: true` keeps `kind = side`), and delegate subagents. It cannot start Loops, Goals, governed workers, worktree changes, Later, forks, or its own side chats. UI: "side chat", "Side chats", "New side chat", "Close", "Promote to session"; composer `/side <question>` or its alias `/btw <question>`; copy rules in `COPY.md` §6 "Side Chat Terms". Never call it a fork.
  - **Side chat switcher** — the single-row header control that shows the selected side chat's status and title and lists every open side chat and draft. It filters by title or agent above six entries. There is no tab strip.
  - **Closed side chats** — archived side chats of one source, listed in the header's icon-only **Closed side chats** popover with **Reopen** and **Delete**. "Close" archives; it never deletes.
  - **Side family** — a side chat plus its replaced side predecessors and all their delegated subagents, open or archived. **Delete** on a side chat (`DELETE .../sides/{side_id}`, `compozy session side delete`, `compozy__session_side_delete`) removes the whole family permanently and keeps legacy provenance children. `delete_family_revision` identifies the family; a change while the dialog is open refuses with `session_side_family_changed`.
  - **Promote to session** — turns a side chat into an independent root session (`lineage.kind = ""`) with the same ID, history, and subagents. All side chat restrictions lift. Wire: `POST .../sessions/{id}/promote`, `compozy session side promote`, `compozy__session_side_promote`. A promoted session is no longer a side chat (`session_not_side`).
  - **Subagent drill-in** — a subagent of a side chat opened inside the side panel, with "Back to {side title}". A delegated subagent's approvals and questions are answered there. A provider-native subagent is read-only.
  - **`/btw`** — composer alias of `/side`. Both accept attached files. Agent-authored `/side` and `/btw` stay literal.
- **move** — the session that arrives on another computer after "Continue on another computer". It has a new session id on the target, carries the conversation and the code, and is the only writable copy. The copy that stays behind is a [moved session](#moved-session). UI: divider "Session moved · {source} → {target}".
- `handoff` stays the Network term; it never labels continue or fork in UI copy (the `provider_error.next_action` value `handoff` is a wire value, not a label).

---

### Checkpoint (session checkpoint)

A durable user-turn boundary in a session that records transcript coordinates and, in eligible Git checkouts, a shadow working-tree snapshot for rewind.

Rewind archives the selected user message and every later active event. File restoration is optional.
The snapshot is independent of the user's Git history.

---

### Session annotation

Optional metadata owned by an extension. A session can have one annotation containing the
extension namespace, group key, member kind, unique member name, and default fold preference.
The lead of a group that ended also has the outcome and the number of items left for the operator.
Names are unique within a workspace, namespace, and group key.

---

### Compaction

The agent's own compaction of its live context window. CompozyOS never compacts a session itself: it observes agent compaction when the agent supports the ACP compaction capability (a `compaction` item in session history, `session.compaction_fired`, usage markers, and the observation-only `context.pre_compact` / `context.post_compact` hooks) and requests it only through the command the agent advertises (`compact`, else `compress`). The surfaces are experimental while the upstream ACP contract is unstable.

A rebuild of a session into a new agent session is a **bounded replay** (`[session.derive]` budget, pinned first user message, pointer to `compozy__session_history`), not a compaction.

**UI label:** "Compact now" for the operator action; the timeline row reads "Context compacted". **Say:** "agent compaction", "request compaction". **Do not say:** "CompozyOS compacts the session" or "summarizes older messages".

---

### Mention

An `@` token in prompt text that points the receiving agent at a **file**, **folder**, or **session**: `@path`, `@"path with spaces"`, `@folder/`, `@session:<id>`. The daemon is the only authority that turns a token into a mention: it resolves tokens for every caller (web composer, CLI, `compozy__session_prompt`, queued input) against the receiving session's working directory and workspace, and an unresolved token stays plain text. A file or folder mention reaches the agent as its literal path plus an ACP `resource_link` (never its contents); a session mention reaches it as a reference to read with `compozy__session_history`. Verified mentions are recorded as `mentions` metadata on the user message.

**UI label:** "mention" in prose and the placeholder ("@ to mention"); the picker groups read "Files" and "Sessions". **Say:** "mention a file", "a session mention". **Do not say:** "tag", "reference chip", "attach", or "thread" for a mention — an attachment sends file contents, a mention sends a link, and a mentioned session is never a "thread". A mention is not a slash command and grants no command authority.

---

### Profile

An operator-owned partition of work on one CompozyOS installation. Each work root — session, task, loop run, automation, automation run, worktree, notification cursor, tool approval grant, usage row — is stamped with exactly one profile at creation and never moves. Move to profile (#1185) copies a stopped session into another profile as a fork and archives the original; the stamp itself is untouched. Children inherit their parent's owner. Profile-aware owned-work reads run in one of exactly two modes — scoped to one profile, or the explicit owner-labeled aggregate — and the daemon enforces both, fail-closed. Ruled exceptions are documented, not implicit: worktrees are visible in every profile with an owner tag.

Every installation has the permanent `default` profile, structurally identical to any other, which cannot be archived, deleted, or renamed. Names match `^[a-z][a-z0-9-]{0,31}$`, are unique across active and archived profiles, and reserve `default`, `all`, and `global`. The name doubles as a repository folder name and as the binding key extensions place resources into; the stamp itself is a stable ULID, so a rename never touches work.

**Organization for the operator.** Any active profile is selectable by the operator; archived profiles remain visible in aggregate reads and must be unarchived before selection. Agents start in one profile. [Agent reach](#agent-reach) governs reads and changes in other profiles. Access control for more than one operator is a separate future program.

**Bare "Profile" names only this concept.** The pre-existing compounds keep their own meaning and are unrelated: [Task Execution Profile](#task-execution-profile), layout profile, and session creation profile. Renaming them was considered and rejected; this entry is the arbitration line for any future collision.

**UI label:** "Profile" — keep. It has no alias, so it has no row in [Surface Names](#surface-names).

---

### Computer

A machine running CompozyOS that can run agents on behalf of this installation. **This computer**
means the local daemon. A **route** is how one device reaches a computer. A **hosted route** uses
Compozy Cloud and has a `compozy.run` address.

A **CompozyOS account** is the identity used to sign in and enroll devices. **Compozy Cloud** manages
accounts, devices, computer links, and hosted routes. **Compozy Pro** is the paid plan.


### Moved session

The read-only copy that stays on a computer after its session continued on another computer. It is
archived, keeps its transcript, and carries a `computer_move` record (`role` `source`, `phase`
`committed` then `moved`) that points to the session's new location. It refuses writes with
`session_moved` and allows reads, history, describe, and fork. The session that arrived on the
target has lineage kind `move`.

- **Source** is the computer the session leaves. **Target** is the computer it continues on.
  **Controller** is the computer your client talks to; it runs the move and can be either one or a
  third computer.
- A **kept worktree** is the source worktree that was not removed because it changed after the copy
  or another session uses it. The action that deletes it is "Remove worktree"; "Release and move"
  deletes it as part of a return move.
- A **move card** is an agent's proposal (`compozy__session_computer_move_propose`). Only the
  operator confirms or dismisses it.

**UI label:** "Continue on another computer" for the action; banner "This session moved to
{computer}." for the moved session. **Say:** "move the session to devbox", "the moved session".
**Do not say:** "transfer", "migrate", "teleport", or "handoff" — `handoff` stays the Network term.
Not to be conflated with **Move to profile** (same computer, another profile) or **Move to folder**
(`compozy session move`, list placement only). Copy rules: `COPY.md` §6 "Session Move to Computer
Terms".


### Device

A `dev_…` sign-in identity enrolled on a CompozyOS account: a CLI installation, the app, or a
browser. A device is not a computer. One installation can be both a device and a linked computer,
each with its own name; renaming one does not rename the other.


### Phone

A device of kind `mobile`: one sign-in of the CompozyOS app on an iPhone or Android phone, bound to
one hardware key. Each sign-in on the phone enrolls a new device. Sign-out revokes it. A phone is
never admin. On a computer it reaches only the mobile operation set under `sessions:operate`: session
reads, prompts, stop, new sessions, image attachments, and answers to permission requests and
questions. It reaches a computer only through the hosted route, so the computer must have
**Hosted route** on in Settings → Computers.

**UI label:** "Phone" for kind `mobile` in device lists, with the model name ("iPhone 17 Pro").
`mobile` stays the wire value in payloads, CLI JSON, and reference docs. **Say:** "the phone", "the
CompozyOS app". **Do not say:** "mobile device", "handset", "client", or "pairing" in UI copy. The
phone does not pair. It signs in. Not to be conflated with a **browser** device on the hosted route.


### Needs you

The state of a session that waits on the operator: a pending permission request or agent question,
a turn that ended early, a return from Later, or a failure. The phone app's "Needs you" tab lists
the pending permission requests and questions from all online computers, oldest first. A
**needs-you notification** is the push the phone receives when a request becomes pending. Its text
is encrypted on the computer for each phone.

**UI label:** "Needs you" for the tab, the session group, and the badge. **Say:** "a session needs
you", "answer it from your phone". **Do not say:** "alert", "blocker", "inbox", or "action required".
"Mark seen" clears one occurrence and never mutes the session (`COPY.md` §6 "Mark as Seen Terms").


### Control surface

A human/agent-operable surface — CLI, HTTP/SSE, UDS, or web UI — over the same daemon-owned state. The term names the class, not any one surface.

**UI label:** none — internal vocabulary. It stays the runtime term in specs and docs and never reaches an end-user label.

---

### Capability

An authored description of an outcome an agent can perform. Optional capability catalogs live
beside `AGENT.md` and supply agent inspection, task eligibility, and reviewer selection.
The runtime normalizes the catalog and computes a digest; the agent name and capability ID identify
the offer. A capability describes an outcome; a [Loop](#loop) executes a deterministic program.

Use `capability` consistently in code, docs, and CLI. Extension `capabilities.provides` names
runtime interfaces; extension permissions name Host API access. Those are separate concepts.

---

### Provides

The closed set of **runtime interfaces an extension implements**, declared as `capabilities.provides` in the extension manifest and generated from the SDK declaration by `compozy extension build`.

Public set: `tool.provider`, `model.source`, `loop.watch_source`, `heartbeat.source`, `view.provider`, `forge.provider`, and experimental `transcript.component_provider`. `view.provider` is the TypeScript-only programmable command-palette interface (`view/open`, `view/event`, `view/close`).

Each provide binds the extension to the CompozyOS → extension service methods the daemon will call (for example `view.provider` → `view/open`, `view/event`, `view/close`). Validation is closed-set membership, not shape: an unknown value fails manifest load rather than loading as a silent no-op.

**Say:** "provide surface", "the extension provides `tool.provider`". **Do not say:** "the extension's capabilities" when you mean this — see the [Capability](#capability) disambiguation.

---

### Permissions

The single authored list of **Host API methods an extension may call**, declared as `permissions.requires` in the extension manifest.

The list is validated against the closed Host API method set at build, validate, install, and daemon load. CompozyOS **derives** the operator-facing consent areas from it (`sessions:read`, `sessions:write`, …) — consent areas are a display and policy projection, never an authored field.

Enforcement is per call against the effective grant, which is the declared list narrowed by the install source tier. Published sources (`curated`, `github`, `git`) run under the marketplace ceiling; local-path installs and dev links carry no ceiling.

**Not to be conflated with:** agent permission modes (`[permissions] mode` in `config.toml`, which governs tool approval).

---

### Extension Kit

The static resources shipped by one extension: skills, agents and their sidecars, Loops, automation, layouts, and MCP sidecars. Marketplace and local installs leave the kit inert; enable publishes resources owned by that extension instance, and disable removes them. The bundled `spec-cycle` extension is enabled on a fresh CompozyOS home, while later boot and update paths preserve the operator's explicit enabled or disabled state. Use **extension kit**, never **Bundle**, for this product concept.

### Session search

The search over the titles and the messages of every session in a scope. It has three result groups: `sessions` (title, agent, branch, or pull request), `messages` (message text), and `targets` (files and commands). Do not confuse it with **Find in session**, which searches one open session, or with `compozy__session_search`, which reads one session by ID.

**UI label:** "Search sessions" for the field in the list, "Sessions", "Files and commands", and "In messages" for the groups. Copy rules are in `COPY.md` §6 "Session Search Terms".

---

### Search index

The derived SQLite file `<global db>.search.db` with the text that session search reads. It is a copy: the session databases own the messages. Its states are `ready`, `building`, `degraded`, and `unavailable`. The CLI noun is `search-index`. Do not call it a cache, a memory, or a vector index.

**UI label:** none. The app says "message search", for example "Preparing message search".

---

### Search filter

A `key:value` word in a session search: `from:`, `project:`, `agent:`, `before:`, `after:`, `is:`, `file:`, and `cmd:`. The keys are English in every locale. The finished form in the Sessions view is a **chip**.

---

### Transcript component

An extension declaration under `resources.transcript.components` with full ID
`ext.<extension>.<id>`. Its renderer returns a tree of built-in components on request.

### Component block

One rendered instance of a transcript component. CompozyOS persists the validated v1 block as
a snapshot in the owning session transcript.

### Live component

A TypeScript transcript component that can update a visible block through a view session.
Its live frames are ephemeral. The saved snapshot renders before and after the live session.

### Frame authority

The current accepted revision of a live component's view session. Action execution uses the
definition in that revision when the request includes both the view session ID and revision.

### OpenUI component name

The identifier an agent uses for a transcript component in an OpenUI fence. Extension names
take the form `Ext_<Extension>_<Name>`, while built-in components keep names such as `Card`.
When two enabled extensions produce the same name, the component list reports `name_conflict`
for both declarations.

### Component preview

A validated block returned by `compozy extension component render` from supplied JSON props.
A preview does not create a transcript snapshot.

### Tool-bound component

A transcript component selected by a tool's `result_component` declaration. Its props come from the
successful hosted tool call's structured result. The snapshot belongs to the tool's transcript row
or appears as a standalone row in its turn when the call ID is absent.

### Built-in components

The closed set of nodes that CompozyOS draws in a component block, including cards, tables,
charts, and actions.

### OpenUI fence

An agent-authored Markdown fence with language `openui`. It composes built-in nodes and
agent-callable extension components through positional arguments. The startup component
catalog teaches agents the syntax and lists signatures for their session.

### Marketplace category

One entry of the fixed, CompozyOS-owned taxonomy that groups the Marketplace catalog (ADR-001 of spec `marketplace-plugin-catalog`): `productivity`, `communication`, `design`, `development`, `data`, `cloud`, `finance`, `sales-marketing`, `research`, `security`, `ai-agents`, `more`, plus the reserved `featured` section. Every catalog entry resolves to exactly one category: a CompozyOS-curated source's explicit `x-compozy.category`, else the source's free-text `category` through a case-insensitive alias table, else `more`. Ids and labels come from `internal/marketplace/category.go`; labels are copy reviewed in `COPY.md`. Not a source, a kind, or a tag: Browse never groups by source, and third-party sources cannot set a category or feature their entries.

### Extension Secret Binding

An instance-scoped link from a manifest-declared environment key to an existing Vault reference. Public reads expose only bound key names, never values or references.

### Loop

The **deterministic runtime program the daemon owns and executes**, defined by the contract **goal → act → verify → stop** plus a fixed set of named terminal outcomes (ADR-001). A Loop's body is a static DAG of typed nodes; iteration is simply what happens when verification says "not done." A single-pass linear pipeline is still a Loop — one that finished on its first pass — and it still carries the contract (definition-of-done, verification gate, terminal states, budget), which is the value no plain DAG engine delivers.

Loops ride CompozyOS's existing durable foundations (work queue, sessions, automation) — they are **not** a second execution engine. The serialized definition is `compozy.loop/v1` YAML; the resolved form is what the coordinator runs.

**Loop vs Capability:** a Loop is deterministic and runtime-owned; a capability describes an agent outcome.

**Terminal outcomes:** `done`, `no-op`, `blocked`, `failed`, `exhausted`, `stalled`, `canceled`. Live states: `queued`, `running`, `watching`, `needs-approval`, `paused`.

**Not to be conflated with:** the historical "workflow" positioning. CompozyOS is a runtime with a Loop domain.

**UI label:** "Loop" — **pending owner decision, do not alias.** `workflow` is no longer a forbidden synonym for [capability](#capability), but the historical positioning above is still warned off, so no alias lands until the owner decides.

---

### Automation

Unattended work that **starts on its own** — on a schedule, when something happens inside CompozyOS, or when another app calls a link — and **does one thing**: ask an agent, start a Loop, or (schedules only) create a task. Every automation reads as one sentence: Starts → Only if → Does.

The daemon keeps two entities: a **job** (`[[automation.jobs]]`, `compozy automation jobs`, `compozy__automation_jobs_*`) starts on a schedule; a **trigger** (`[[automation.triggers]]`, `compozy automation triggers`, `compozy__automation_triggers_*`) starts on an event, and a webhook trigger (`event = "webhook"`) starts when another app calls its link. The start decides the entity; neither converts into the other.

**UI label:** "Automations" for the one window, dock launcher, palette view, and Settings row. `job` and `trigger` stay canonical in code, payloads, CLI verbs, tool ids, config tables, and reference docs (see the Surface Names table).

**Not to be conflated with:** a [Loop](#loop) (the program an automation may start) or a hook (typed dispatch around a runtime event, not unattended work).

---

### Skill

A **bundled procedural instruction** that a CompozyOS session can activate before doing work. Skills are local to CompozyOS (loaded via `internal/skills`), governed by `metadata.compozy.*` frontmatter, scanned via `VerifyContent`, and may declare MCP servers and lifecycle hooks.

**Skills vs. Capabilities:** skills guide behavior; capabilities describe the outcomes an agent offers.

**UI label:** "Skill" — keep the word; it already reads plainly. Gloss it on first use.

---

### Spec page

The **spec page** is `_overview.html` in a spec directory: one self-contained page of about 2,000 words that a person reads before approving a spec. The agent writes `_overview.md` with the `cy-spec-page` skill. The `ext__spec_cycle__render_overview` tool checks it, adds facts read from the spec files, and writes the page. The spec files stay the authority. The page never replaces them.

**UI label:** "spec page" in prose. Keep `_overview.md` and `_overview.html` as file names. Do not call it a summary, a report or a spec viewer.

---

### Command palette identifiers

**Command palette** is the prose name for the daemon-canonical command catalog and invocation surface.
Use `cmd_palette` for Go packages, config and event families; `cmd-palette` for CLI verbs and URL-facing
slugs; and `compozy__cmd_palette_*` for native tool IDs. These spellings name one registry, not separate
features.

---

### Agent reach

The places where an agent session can read or change work. A place is one workspace or User scope in a profile,
a profile aggregate, All projects across profiles, or one linked computer. A computer is a single destination for consent.

**Full access** permits reads and changes across projects, profiles and linked, enabled computers.
The three intermediate levels ask before access to a new place. Deny all keeps the session in its own place.
The [unrestricted grant](#unrestricted-grant) removes the reach question at lower levels, including Deny all.
Creator limits, tool lists, device scopes, destination policy and irreversible command rules still apply.

A folder list from a person or parent takes priority over any level or grant.
Only a local project with its root inside that list can qualify as another destination.
Automatic folders impose no reach limit. A check-in leaves changes elsewhere to the main session.

### Cross-workspace access

[Agent reach](#agent-reach) outside the current workspace or User scope. The same workspace in another profile counts as another place.
A session ID selects its own workspace and profile. Refusals do not reveal whether the target session exists.
The native dispatcher redacts secrets in results from other workspaces, profiles, or computers.

**Orchestration and monitors (#1779).** `session_wait`, `session_stop`, `session_approve`,
`session_clarify_answer`, `session_prompt_cancel`, and `session_compact` authorize the named session's
workspace and profile through that policy. Session monitors authorize each target as a read at
registration and recheck before wake delivery and native or authenticated HTTP/UDS monitor results. A later denial hides the
target's name, state, and match with `unknown` and reports `access_denied`; foreign names are
secret-redacted. Process tools remain local to the caller workspace/profile. Reparenting preserves
one workspace and the source profile; profile moves additionally require authorization for the target
profile write. Pull request monitors use the caller's workspace. Terminal creation and listing accept a workspace.
Later terminal operations use the terminal's workspace. A session or terminal monitor can watch one other computer from the source.
Global definition writes, folder changes and cleanup across projects follow the reach policy.

Extension installation still requires the caller workspace/profile, with global/shared changes
reserved for the operator. `agent_memory_*` requires the owning always-on-agent main session.

**Operator-authored grant.** User Scope Work ADR-003 supersedes Cross-workspace access ADR-007 §1 only for the [unrestricted grant](#unrestricted-grant) (`workspace_access: unrestricted` in AGENT.md). The effective session grant precedes the permission-mode crossing rules and permits project, User, and profile aggregate access. It does not bypass tool policy or permit global/foreign-profile desktop access. No grants table, `[workspace_access]` config section, or grant-management toolset exists.

The grant is immutable for a session. Creation intersects the target definition with the authenticated creator ceiling; deferred tasks, automations, and Loops persist that ceiling. Agent edits to executable definitions can only narrow it. Legacy records have an empty ceiling. Marketplace and extension definitions cannot supply the grant.

### Reach question

The source asks about one place and shows the agent and action. The destination can refuse without another prompt.
**Allow once** covers one call. **Allow for this session** permits the place and approves the displayed action once.
**Reject** blocks that place for the session. A timeout stores nothing. **Always allow** can persist an eligible local read.
The daemon keys session consent by session and place. Session stop or daemon restart clears it.
The audit events are `workspace.access_granted` and `workspace.access_denied`.

Operator access is not cross-workspace access — operators are not governed by this policy, and the web deep-link workspace switch is operator UX, not an agent path.

---

### Provider proxy

An external server, run by the operator, that holds several accounts for each provider and selects the account of
each request. CompozyOS supports one kind, CLIProxyAPI. It routes the built-in `claude`, `codex` and `agy` providers
through it and does not change their identity. It is not the network proxy of a session, and not a fallback route.

**UI label:** "Provider proxy". Route labels are "Through the provider proxy", "Direct sign-in" and "Custom command".
**pt-BR:** "Proxy dos provedores".

---

### Pool

The accounts of one provider in the provider proxy. Its state is `open`, `waiting`, `no_account` or `unknown`. A pool
is `waiting` when no account is available and at least one returns later.

**UI label:** none. The interface shows a count, such as "3 of 5 available". Use "pool" only in docs, the CLI reference
and the API.

---

### Waiting for quota

The state of a session whose turn stopped because every account of its pool was at its limit. The session is not
failed. It continues by itself when an account returns, oldest first. The wait survives each end of the daemon and an
agent process that exits by itself. It ends when the operator or an owner stops the session, or when the
operator archives or deletes it. The contract value is
`waiting_on: "provider_quota"`. A provider on its direct sign-in, a Loop, a Goal prompt and an automation run do not
enter this state.

**UI label:** "Waiting for quota". **pt-BR:** "Aguardando cota". **Do not say:** "rate limited" or "blocked" for this state.

---

### AGENT.md (frontmatter format)

Self-contained agent definition: YAML frontmatter (provider/model/tools/permissions) + Markdown prompt. The frontmatter `name` is trimmed and must match `^[a-z][a-z0-9_-]{0,105}$` (maximum 106 characters); filesystem-loaded definitions must also match their directory name. The current runtime portability unit is the CompozyOS agent directory rooted at `$COMPOZY_HOME/agents/<name>/` for global scope and `.compozy/agents/<name>/` for workspace or additional roots. That directory can carry agent-scoped `skills/` and other sidecars owned by the agent.

**Status:** Partially shipped from RFC 001. The runtime now parses `AGENT.md` frontmatter,
including agent-local `skills/` overlays and `skills.disabled`. Draft fields such as
`skills.inherit` and `skills.extra_sources` remain out of scope today.

**vs AGENTS.md (project file)**:

- `AGENTS.md` = project-level instructions (industry convention, plain Markdown).
- `AGENT.md` = single-agent definition (CompozyOS proposal, structured frontmatter).
- Different filenames, different purposes. Do not conflate.
- The standardization path (extension to AGENTS.md under AAIF, vs. standalone) is open per RFC 001 §6.6.

### Always-on agent / On-demand agent

The two agent kinds, set by the AGENT.md `kind` field and fixed at creation. Wire values are `on_demand` (the default; runs only when someone starts a session) and `always_on` (keeps a main session per scope and runs its Heartbeat). UI labels are "On-demand" and "Always-on", hyphenated as labels and before nouns ("an always-on agent"). Duplicating is how you switch kind.

`stays_on` is the retired spelling of `always_on`. The release after v0.5.2 rejects it on every input with `agent_kind_invalid`; use `always_on`. The old config table and paths are removed; use `[agents.always_on]` and `agents.always_on.*`. The kind is a renamed wire value, not a UI alias.

### Always-on placement

Where a Session List window shows always-on agents: `inline` (the default; main sessions are rows
among the project's sessions), `strip` (one avatar strip per project) or `drawer` (a collapsible
"Always-on agents" toggle in each project header, closed by default). Each window keeps its own
choice; `shell.sessions.always_on` seeds windows that never chose. Strip and Drawer read rows with
the catalog's `instance_threads=exclude` (an instance thread is a main and every session nested under
it); filters and search suspend the placement. The Kanban board ignores it.

### `always_on` (skill source preset)

A different concept from the agent kind: a boolean on a skill source preset meaning "always loaded" (`internal/config/skill_source_presets.go`). Settings → Skill sources keeps its own wording, and no agent copy reuses it.

---

### Swarm

A lead session, its member sessions, and their shared numbered feed for one
objective. The lead owns the objective. A member owns one assignment,
consisting of a title and a brief. The web calls it a **task**. A member can add
a helper when helpers are enabled.

A task has one of three states. It is **finished** when the member reported a
result, **closed** when the member left before it reported, and **open** in all
other cases.

The **outcome** is how the swarm ended: `delivered`, `partly` or `cancelled`. The
lead gives it at finish. When the operator closes the swarm in the panel, Swarm
derives it from the final task states. A swarm without an outcome reads
"Finished". A **left item** is one thing that only the operator can do after the
swarm ends. Only the operator marks it as handled.

A mention addresses a member or group. A wake prompts an addressed session
to read its messages. A live member with no running turn is **standing by**,
and the web shows it as Ready. A **retired** member has permanently left its
swarm and keeps its reserved name. The web shows Left the swarm. A **capture** is an image attached to a message. Cite a message by number,
such as `#12`.

A **member restart** replaces the session of a live member and keeps its name,
working copy and files. Tool fields use `restart`. The web shows Restarts, and
Restarting while it is not finished. Do not use this term for a stop of the
daemon or of the extension. An **earlier session** is an archived session that a
member used before a restart. It is no longer a participant, but its tokens
count for the member. The tool field is `previous_session_ids`. The web shows
Earlier sessions.

## Identity

### App token

A named, revocable bearer credential (`cpz_app_…`) for an external app calling the local daemon.
Its public identifier is `apt_…`; the secret is returned once at creation and stored only as a hash.
The token's origin allowlist grants browser access to the explicit app-access operation set, not to
local management or privileged operations. An empty origin list permits non-browser use only.
App tokens are global operator credentials, separate from paired devices and operator profiles;
they do not widen an agent's workspace or tool permissions and authenticate only on the local listener.

### Caller Identity (operational)

Inside CompozyOS, agent-facing CLI commands resolve identity from `COMPOZY_SESSION_ID` / `COMPOZY_AGENT` through `internal/agentidentity`. **Operator endpoints MUST NOT infer agent identity from environment variables.** Agent → identity-implicit. Operator → identity-explicit.

---

## Autonomy

### Background role

A named daemon-owned responsibility routed through the closed `[roles]` roster: `coordinator` or
`auto_title`. Empty session-role agents resolve either to the virtual builtin `coordinator` or to the
invoking context (`auto_title`).

`[roles]` owns routing — enabled state, agent/provider/model/reasoning selection, ordered fallbacks,
and the small amount of policy inseparable from coordinator sessions. The
owning subsystem keeps its operational policy, gates, scoring, cadence, and prompts. Background
roles do not replace or govern Loop DSL model defaults, `TaskExecutionProfile`, or automation
resources.

### `task_run`

The single durable work-queue row. Carries `claim_token`, `lease_until`, `heartbeat_at`, the owning `session_id`, and the run's execution identity. **Never duplicated by a parallel queue.**

### Heartbeat (task lease)

The `heartbeat_at` lease renewal a worker sends while it holds a `task_run` (`compozy__task_run_heartbeat`), shown as "Heartbeat" in the task-run inspector. A different concept from an always-on agent's Heartbeat, the scheduled check an agent runs from `HEARTBEAT.md` (wire noun `check_ins`).

### `claim_token` / `claim_token_hash`

Opaque, fenced ownership token. Raw `claim_token` (`compozy_claim_*`) NEVER appears over the wire, in logs, in SSE, in web UI, in channel messages, or in memory. Public form is `claim_token_hash`.

### `ClaimNextRun(criteria)`

The single authoritative claim primitive. Lives in `internal/task`. The mechanical scheduler does NOT call it.

### Coordinator

A managed CompozyOS session whose semantic role is to orchestrate executable workspace runs. Auto-spawn
is conservative: a run must be enqueued, coordinator auto-start enabled, no healthy active
coordinator present, and spawn caps available.

### Mechanical Scheduler

Daemon-owned operational-safety component (`internal/scheduler`). Idle registry, capability-aware wakeups, lease sweep, recovery, backpressure. **Does not claim runs.** Wake/observe/sweep are advisory.

### Task Execution Profile

The task-owned typed overlay that selects the runtime shape of orchestration for one task. Persisted under `task_execution_profiles` plus selector side tables (never in `metadata_json`). Configured under `[task.orchestration.profile]` and managed through `compozy task profile inspect|update|delete`, `/api/tasks/{id}/profile`, native task tools, and the web UI Task setup sheet.

The profile carries `CoordinatorProfile` (`mode = "inherit" | "guided"`), `WorkerProfile` (worker agent/provider/model + worker eligibility selectors), `ReviewProfile` (reviewer selectors), `ParticipantPolicy` (allowed/preferred agents and capabilities), `WorktreePolicy`, and `RuntimePolicy`. Validation runs at write time in `task.Service.SetExecutionProfile`; session start loads the persisted profile without re-running validation. PUT replaces the entire profile — omitted blocks normalize to defaults.

The profile is **not** runtime authority: task ownership remains in `task_runs`, worker mutation remains session-bound, review verdict authority remains `task.Service.RecordRunReview`, execution policy does not bypass tool/approval policy, and coordinator guidance does not create queue or terminal-state authority.

### Notification Cursor

The shared durable delivery-progress primitive in `internal/notifications`. Identity is `(scope_kind, workspace_id, consumer_id, stream_name, subject_id)`; storage is `notification_cursors`. Every identity component and delivery id is an opaque, valid UTF-8 value preserved byte for byte. The cursor records `last_sequence`, `last_delivery_id`, `last_delivered_at`, `last_error`, and `updated_at`.

Advance is monotonic; same-sequence replay is accepted only when both sequence and delivery id match. `Reset` is the only path that may lower a cursor and requires an explicit recovery reason. Cursors do **not** assign tasks, claim runs, complete runs, replace SSE replay cursors, or replace task hooks. Notification cursors are NOT SSE `after_sequence` cursors — SSE cursors are client-side replay positions, while notification cursors are daemon-side confirmed-delivery state.

### Run Review

The post-terminal review attached to a `task_run` in `task_run_reviews`. Created by `task.Service.RequestRunReview` (idempotent on `(run_id, review_round, attempt = 1)`), bound to a reviewer session by `BindRunReviewSession`, and persisted by `task.Service.RecordRunReview` (the sole verdict authority). Run review status is `requested | routed | in_review | recorded | circuit_opened | canceled`. Verdict outcomes (orthogonal to status) are `approved | rejected | blocked | error | timeout | invalid_output`. `approved` and `rejected` are not statuses.

### Continuation Run

A new `task_run` enqueued by `task.Service.RecordRunReview` when a `rejected` verdict still has `max_rounds` remaining, linked by `task_runs.review_id` and replayed by delivery id. Carries reviewer-supplied `missing_work` and `next_round_guidance`. Continuation runs use the task's current `TaskExecutionProfile` at enqueue time; they do not rewrite the previous run.

### Task Context Bundle

The shared rendered overlay assembled by `internal/situation`, exposed in Go as `task.ContextBundle` and on the wire as `/agent/context.task.bundle`. Carries run summary, continuation guidance, review history, redacted active-run context, reviewer-bound context, and `latest_event_seq` projection. Reviewer sessions can receive a review-bound context bundle without receiving a worker lease — context implies neither claim ownership nor mutation rights.

### Current Run ID

`tasks.current_run_id` is a denormalized read projection over `task_runs`, maintained only by `task.Service`/store transition methods. It is **not** claim authority, scheduler assignment authority, coordinator ownership authority, or terminal-state authority. API and web payloads expose it as read-model state. Profile mutation rejects while `current_run_id` is non-empty.

### Safe Spawn

Daemon-managed child-session creation. Defaults: `max_depth = 1`, `max_children = 5`, mandatory TTL. Permission narrowing on **concrete atoms only**: tools, skills, MCP server IDs, and workspace path grants. Subset-only; unknown child atoms count as widening and reject.

### Subagent

A child agent session that a parent session's turn delegates one self-contained task to, on any available agent, provider, or model. The parent keeps a durable subagent record (`sub-…` id, `parent_turn_id`, status, `work_state`, result, delivery) and is woken when the subagent settles. Agents use `compozy__subagent_capabilities|delegate|status|cancel`; operators use `compozy session subagents …`, the matching HTTP/UDS routes, the transcript card, the sidebar chip, and the inspector roster.

- **delegated** (`origin = delegated`) — created by `compozy__subagent_delegate`; its child session (`spawn_role = "subagent"`) receives the task and any structured handoff. It reuses Safe Spawn's permission narrowing but has no depth, count, or TTL cap (ADR-003), and it inherits the caller's budget when narrowing lists are omitted.
- **provider-native** (`origin = provider_native`) — a subagent the provider runs inside its own process (Claude's Agent/Task tool), observed from the tool call and shown as the same card. It has no child session, never wakes the parent, and cannot be canceled.
- **subagent wake** — the pointer prompt (`synthetic.kind = "subagent_wake"`) that tells the parent which subagents settled; it carries no result. The parent reads results with `compozy__subagent_status`, which acknowledges delivery. A wake is steered into the running turn when the agent supports steering, otherwise queued ahead of user prompts. It is distinct from the creator wake that plain spawned children send.

**UI label:** "subagent". Never "thread", "worker", or "task" (`task` is the Tasks domain). Copy rules in `COPY.md` §6 "Subagent Terms".

### Isolated Subagent

A delegated subagent started with `isolation: "worktree"` on `compozy__subagent_delegate`. CompozyOS creates a new `per_run` worktree on branch `<worktrees.run_branch_namespace><title-slug>-<8 hex>` and runs the child there. Its base is the explicit `base_ref`, the linked prior subagent's worktree branch, or the caller checkout's HEAD, in that order. The checkout carries committed changes. `SubagentPayload` carries `isolation` and a `worktree` object: static facts (id, name, branch, `base_ref`, `base_sha`, path) from creation, and git/PR facts (`head_sha`, `commits_ahead`, `dirty_files`, `observed_at`, `pull_request_status`, `pull_request`) snapshotted once by the daemon when the subagent settles. Unobserved facts are absent, never zero; `pull_request_status = "unknown"` (no forge or lookup failed) is distinct from `"none"` (the forge answered with no PR). The worktree is retained after any terminal status and removed only through the existing worktree surfaces. The default, `isolation: "shared"`, keeps today's behavior and has no facts.

**UI label:** "subagent"; the card shows the branch and a "#{n}" PR link. Never "sandbox" or "workspace" for the worktree.

### Linked Work

The set of pull requests, branches and worktrees that belong to a session (0..N), separate from `worktree_id`, which says where its process runs. An item is **direct** when it is on the session itself: automatic (a worktree the session created, or its own branch), manual (`session link`, the link dialog), or linked by the agent through `compozy__session_link`; `provenance` records `created`, `user` or `agent`. A **rolled-up** item is a pull request from a descendant session through live lineage (a child's branch with no pull request stays on the child, and forks and continuations are not descendants), carries `source_session_id` and `source_session_title`, opens the child, and is read-only on the parent. The same pull request on parent and child shows once, and direct wins.

**Unlink** removes only the association and persists a tombstone, so an automatic link does not return; it never deletes a pull request, a branch or a worktree, and adding the item again restores it. Direct open pull requests count toward In review for a settled session; rolled-up ones never change the parent's column. The catalog carries `linked_work: {total, needs_you, pull_requests, lead}`; the full list lives on `GET .../sessions/{id}/links`.

**UI label:** "Linked work"; "Link…", "Unlink from this session", "Runs here", "From {child session title}". Never "attached", "bound" or "moved". Copy rules in `COPY.md` §6 "Linked Work Terms".

### Session Message

A prompt that one agent session sends to another with `compozy__session_prompt`. The daemon records the calling session as the sender. The request cannot change it. The typed `origin` includes `kind: "session"`, the sender session, workspace and agent, and the hop count. It can include `title_at_send`, `notify_on_complete`, `reply_watch_id` and `in_reply_to`. It survives queue, steer, interrupt and restart.

The receiving agent sees a sender header. On the same computer, the header gives the message ID when the agent can use it in `in_reply_to`. This field links an answer to its original message. An explicit answer leaves the automatic reply watch active. History and the UI keep the original text and separate metadata.

Operator input takes priority over session messages. Operators can cancel a queued message or select **Steer** to promote it. They cannot edit it (`input_agent_authored`). A session cannot message itself. The default limit is eight forwarding hops (`message_hop_limit`). Replies keep the hop count, and each sender and target pair has a rate limit (`message_rate_limited`).

A managed CLI prompt uses the session identity. On the same computer, `--from-session none` selects the operator.
Remote origin can include computer ID, computer name and profile ID. The destination assigns the stored message ID.
A **message receipt** records delivery time, kind, sender and recipient on the receiving computer. It omits message text.

A **mark** shows the sessions and message count for consecutive agent messages in the transcript. The **messages drawer** shows each loaded agent message once in record order. The agent message that opened the session stays on a card and appears first in the drawer. It belongs to no mark. Transcripts without their own drawer keep the cards. This session's own text stays visible even when the daemon sends it as an answer.

**UI labels:** "asks" for a reply request, "answers" for a recorded reply, and "tells" otherwise. A recorded reply takes precedence. A box quotes a recorded question. An unboxed line gives context only. Use "{name} has not answered yet" for an open wait and "{count} not sent" for failed sends. "Previous mark" and "Next mark" navigate the drawer. "See the talk" opens the agent message that started the turn of an operator question. On cards, use "From {title}" and "Sent to {title}". Never use "DM", "inbox", or "thread".

### Reply Wake

The synthetic turn (`synthetic.kind = "session_reply"`) that brings a target session's answer back to the sender of a session message sent with `notify_on_complete: true`. The send arms a durable reply watch (`rw-…`, states `armed → fired → delivered`, or `abandoned`); when the target's turn that consumed the message ends, the sender is woken with the outcome (`completed`, `failed`, `canceled`, `dropped`, `unknown`) and the turn's last assistant message, truncated at 12,000 runes. If the target still has wake-producing work, that reply is interim and the watch stays outstanding under its original TTL. One follow-up reports the target's later settlement. Each wake is queued once across restarts. An offline sender receives it on resume. An archived or deleted sender abandons the watch. Both wakes carry the watch ID as `wake_event_id`. Distinct from the subagent wake (a pointer to settled subagents) and the creator wake of spawned children.

**UI label:** "Reply from {title}". Copy rules in `COPY.md` §6 "Session Message Terms".

---

## OS Shell

The web UI presents as a desktop environment: a menubar, persistent virtual desktops each with one tab bar, windows shown as tabs or split side by side inside a tab, and a dock. These terms name that presentation model. The runtime object remains the `workspace`; switching a desktop never changes runtime scope.

### Workspace

The runtime object: project root and scoped runtime context (sessions, tasks, vault, config). A workspace owns window-manager topology, but remains the unit of runtime scope. The Workspaces surface switches this runtime context.

**UI label:** "project". The alias may NOT be `environment` — that word is reserved for process-level context. `workspace` stays canonical in code, `workspace_id`, CLI, API, and docs.

### User scope

The per-profile scope for work that belongs to no project: sessions, Loop runs and requests, Goals, terminals, tasks, automations, heartbeat, and soul. It is a resolution (`workspace.Resolver.ResolveUser(profile)`), never a `workspaces` row: stored as `workspace_id = ''` (or `NULL` on tasks and automation definitions) plus `profile_id`, and it runs in `[user_scope] work_dir` (default `~`) with Bundled → Marketplace → User → Profile → Agent-local configuration. It has no worktrees. The operator home and `COMPOZY_HOME` are never registrable.

**Public reference:** `@user` (route paths, `workspace_id`/`workspace` selectors, `workspace_ids`, native `workspace`, CLI `--workspace`; `compozy session new --user`; `scope: "user"` on session create). An empty workspace value never means User. Emitted values `"global"` (task/automation `scope`, session `scope` column, WM `global` partition) keep their stored meaning; the rename is a follow-up.

**UI label:** **User**, everywhere data has no project (switcher destination, row badges, bell `workspace_label`, CLI `PROJECT` column). Replaces "Global" and "No project" as data labels. Spec: `user-scope-work`. Configuration-layer "user" (`--scope user`) is the same word on purpose.

### All projects

The breadth mode toggled by the topbar globe: every registered project plus [User scope](#user-scope) rows, within the current profile lens. It never widens the profile lens (that is **All profiles**). Client state in the destination store (`breadthMode: "all" | "focused"`, focus = a project or User); it binds the profile's reserved `global` desktop partition. Public reads: `all_workspaces=true` (+ repeatable `workspace_ids`, `@user` for User) on HTTP/UDS and `--all-workspaces` on CLI lists. Agent reads and changes across projects follow [Cross-workspace access](#cross-workspace-access). App tokens cannot use the new routes. Replaces "Global scope" as the mode name; the palette ID `scope.global.toggle` is unchanged. Spec: `all-projects`.

### Map

The Sessions view that groups sessions by computer. Offices, City and Islands show the same data and actions.
A crown marks a leader. Family lines can cross computers. Directed lines show recent messages, answers and files.
**Started by** identifies the creator of a session. It grants no control over that session.

### Agent look

The **head** identifies the agent in lists, tabs, notifications and the Map. A character is one head option.
Only an always-on agent can have a **body**. The Map and the look chooser show it.
The head and body have independent colors. A session without an agent look uses its provider identity.

### Computer section

The part of the Sessions List that shows one computer under **Separate**. The equivalent area in
Kanban is a computer band. The window's grouping applies inside each section or band.

### Computer layer

The Sessions window's layout for several computers. **Separate** gives each computer a section or
band. **Together** uses a shared view with computer labels. The **Computers** control sets this layer.

### Computer scope

The Sessions window's computer filter. **All computers** includes this computer and enabled remote
computers. One selected computer limits the view and supplies the default **Run on** for new sessions.
The window remembers its scope. A new window starts at **All computers**.

### Unrestricted grant

The AGENT.md field `workspace_access: unrestricted`, the only grant vocabulary in CompozyOS (see [Cross-workspace access](#cross-workspace-access)). Operator-authored only (`workspace_access_operator_only`; dropped from marketplace/extension sources). Resolved once per session into `effective_workspace_access`; agent-originated creations get `min(creator, definition)`; deferred records persist `grant_ceiling`. Permits reach across projects, User, profiles, aggregates and linked computers within explicit limits. CompozyOS records access as `workspace.access_granted` with source `agent_grant`. Does not change tool-risk approvals, the `global` desktop partition, other profiles' partitions, presence, or notification receipts. UI badge: **Unrestricted**.

### Desktop

One persistent virtual arrangement inside a workspace. A workspace may own multiple ordered desktops. Each desktop owns one ordered tab bar; a window belongs to exactly one tab of exactly one desktop. The active desktop, active tab and focused window are client-local projections. A desktop carries no sessions or tasks of its own.

### Tab

One entry of a desktop's tab bar. A tab holds one window or a split tree of windows; pinned tabs form a contiguous prefix of the bar. Tabs replaced floating windows, minimize, zoom, tiled islands and per-pane stacks in v0.7.0. The active tab is per client (`active_tab`); `active_tab_id` is only the default for new clients.

### Browser

A collection of browser tabs with a tab strip and a Start view.
The dock opens the workspace Browser. A top-level session and its subagents share a **session Browser** in that workspace.
Several windows can show the same Browser. Each window can show a different tab.

### Session Browser

The Browser that a top-level session shares with its subagents in one workspace and CompozyOS profile.
The tab field `home_session_id` identifies the top-level session. The workspace Browser has no home session.
Each session that opens tabs has a group. Tabs that the operator opens form one unlabeled group.
A change of control does not move a tab to another group.

### Browser tab

One web page that a project or User (`@user`) owns. User owns a new address opened directly from All Projects.
Each browser tab has a `tab_id` that starts with `brw_`. It belongs to one Browser.
A window can show the tab at `/browser/<tab-id>`. The tab can also run without a visible window.
Use **browser tab** when a desktop **Tab** also appears.
A background tab leaves the current page and keyboard focus in place. The legacy field `origin.background` does not report visibility.
The `audible` field reports sound from the page. The `muted` field records the mute setting for that tab.

### Asleep

The state of a persistent browser tab whose page has unloaded. The tab stays in its group and keeps its ID.
Listing the tab leaves it asleep. Selecting the tab or calling a tool that needs the page loads it again.
The API reports `state: "dormant"`. Use `state=asleep` to filter the tab list.

### Closed browser tab

A tab that has left the open list. Closing a Browser window alone leaves the tabs open.
Reopening an eligible tab restores its ID and group with a new `life`. The tab starts asleep.
A client can send the listed `life` with a close request to protect a reopened tab from a retry.

### Browser profile

A persistent browser profile shares cookies and web storage across projects and User within one CompozyOS profile on one computer.
Each Incognito tab has independent temporary storage.
Choose `default`, `incognito`, or a named browser profile with `--browser-profile` or `browser_profile`.
The separate `--profile` flag selects the CompozyOS **Profile**.

### Browser annotation

Structured feedback that an operator sends to a session about selected page elements.
The `browser-annotation` record can include element details, style changes and a cropped PNG on a white background.
Send and steer requests carry these records in `BrowserAnnotations`. A **Mention** links to a reference.

### Login handoff

An agent pauses with `compozy__browser_request_login`. The request appears in **Needs you**.
The operator can sign in, complete MFA or solve a CAPTCHA in the browser tab and return control.
The operator can also answer with a **Login import** for the site of the request.

### Login import

A copy of the operator's Chrome or Dia logins in the browser profiles **Default** and **Agents** of one CompozyOS profile.
A login is one site (registrable domain) with its cookies. The copy goes from the source browser to CompozyOS only.
**Keep in sync** copies later changes from the source browser.
The interface says "Browser logins" for the group and names the source browser, "Chrome" or "Dia", in each action. It never removes a login.
Say that a login is "imported". Do not say "signed in", because a site can refuse a copied login.
Say "login import", not "cookie import". The config key `browser.cookie_import_enabled` keeps its name.

### Browser runtime

The environment that runs a browser tab. The `desktop` runtime uses a local Electron `<webview>`.
The `headless` runtime uses daemon-managed Chromium and streams the page over WebSocket.

### Split

The tree of horizontal and vertical splits inside a tab whose leaves are windows. Shares are weights, not pixels; resizing acts only on the seam between two split members (`layout.resize`). **Move to new tab** (`window.move` with placement `tab`, shortcut `window.unsplit`) takes a window out of a split; there is no maximize, minimize or zoom.

### Window

A frame hosting one app's durably resumed route subtree. The window head is the route's `<Topbar>` with the window's controls injected: Close window, plus Move to new tab inside a split. Windows are presentation containers; the views inside them are the same `systems/*` views the routes render. A window is a tab of its own or a member of a split inside a tab; it only opens or closes. Its place in the tab bar or split is distinct from its internal pathname/search route.

### Desktop pager

The desktop indicators in the menubar tray, one dot per desktop, for switching the active client's desktop; an amber dot marks an off-screen desktop that needs you. Each dot has a menu (Rename, Move left, Move right, Close desktop, New desktop) and accepts a dragged tab; past seven desktops, overflow controls open Desktops Overview. The tray's All desktops button opens Desktops Overview, which also owns create, rename, reorder, tab moves, and delete with a destination; Rename and Close desktop from a dot finish on the overview card.

### Dock

The rail of app launchers along the left edge, below the menubar (a bottom tab bar in compact presentation). It mirrors the app inventory and carries running/focused indicators and badges bound to runtime projections (waiting sessions, awaiting-approval tasks). Its foot holds the profile switcher, the light/dark toggle, and Settings.

**UI noun:** "dock" (`aria-label="Dock"`, "Open an app from the dock"). See [Rail](#rail) for the shape name.

### Rail

The visual shape of the dock: the 60px column on the left edge (`--width-rail`, items `--size-rail-item`). Internal and design vocabulary only — tokens, design references, and component internals may say "rail"; product copy, aria labels, and docs for users say **dock**. Do not rename the dock to "rail" in UI text.

### Menubar

The top bar across the full window: CompozyOS mark (whose menu holds Settings), **All projects** globe, destination chip, app menus, then the tray — desktop pager, All desktops, the approvals bell, and the ⌘K palette. The globe sits between the mark and the chip and is the only owner of breadth (All projects vs the focus); the chip's switcher sets the focus: **All projects**, **User**, then projects. The chip reads the project name when a project is focused, **User** (`~`) when User is focused, or **All projects** while the globe is pressed.

**Naming:** the menubar's accessible name is "System bar"; "topbar" is only a prose description of its position. `<Topbar>` in `@compozy/ui` is the **window head**, not the menubar — never use "Topbar" to mean the menubar in code or specs.

### Theme

The painted color scheme of the web UI: `light` or `dark`. The stored **theme preference** is `light`, `dark`, or `system` (Settings › Appearance: **Light / Dark / System**; default **Dark**); `system` follows the operating system. The **resolved theme** is what is painted. The dock-foot toggle flips the resolved theme and stores an explicit `light`/`dark`. The preference is per browser (localStorage `compozy.theme`), never a `config.toml` key, and is applied to `<html>` (`data-theme` plus the `.dark` class) before first paint. Theme is presentation only; it never changes runtime state.

### Main and stack

A window arrangement (`main_stack` in `compozy layout arrange --arrangement`; **Window › Arrange › Main and stack** in the app): one window takes a 60% main column and the rest split vertically in the column beside it. In the app the focused window takes the main column; from the CLI the first listed window does. Sibling arrangements in the same menu: **Columns**, **Grid**, **Balance sizes**.

### Window manager

The daemon-authoritative, workspace-scoped topology and semantic command surface for desktops, tabs, splits, and windows. Durable mutations use revision checks and atomic commits. Browser geometry projection, active desktop, active tab, focus, and gesture previews remain client-specific where defined by the contract.

### Terminal

The daemon-owned command surface for visible, interactive, or supervised work. Use **Terminal** as the product name; never use **console** or **shell pane** as aliases. Provider-internal command execution remains session activity and is not a Terminal.

### Agent vault

The 1Password vault that the operator makes for agents. A read-only 1Password service account opens it. **Vault** alone means the CompozyOS store of encrypted secrets.

### Password request

The question of an agent to use 1Password fields for one command or one hidden prompt. The canonical noun is `credential request`. It is not a permission request, and no permission mode can approve it. In pt-BR, the web UI says "pedido de senha" and the phone app says "solicitação de senha".

### Approval device

A phone, a desktop app, or a browser that holds a key and can approve password requests. The canonical noun is `approver`. The operator confirms a new device with a code. Approval always needs the system check of the device. This is not the approval of a new remote device for access to a computer.

### Active access

The right of one session to use the approved fields. The canonical noun is `grant`. The scope is one use ("Once") or a time. Access for a time covers any command and any detected hidden prompt of that session. **Revoke** ends it, but a process that already has the value keeps it.

### Start again

The recovery when no device can approve. It needs a valid 1Password token on the computer that runs the agents. It removes all approval devices and the 1Password connections of all profiles, and it ends all active access. The CLI flag is `--reset-approvers`.

---

## Compatibility

### Compatibility regime

Which of the three SD-013 rules governs a changed surface, decided by who owns it: **user state** never breaks, **public surfaces** deprecate before they delete, **internal code** hard-cuts. The surface lists live in `CLAUDE.md` §Compatibility Policy and SD-013.

### Stability label

`stable` or `experimental`, applied to a public surface. Every surface shipped in a tagged release is `stable` unless its docs and CLI help say `experimental`; only `experimental` surfaces may change shape without a deprecation window.

### Deprecation window

The one release during which a public surface's old shape still works beside the new one and emits a warning naming the replacement. The old shape is deleted in the release after. Never longer, never stacked (N-2 is never accepted).

### Boundary shim

The translation that implements a deprecation window or an auto-migration: a config-loader alias, an HTTP/UDS decoder rule, a CLI verb-table entry, or a Goose migration. Lives at the edge, never as an `if oldShape` branch in domain code, and its comment and release note name the release that removes it.

---

## Verification & Testing

### `make gate`

Local gate for human contributors. It maps the branch diff to affected lint, test, codegen, and tooling lanes; it never runs the full monorepo gate implicitly. Agents do not run it: their checks run in PR CI.

### PR CI / `make gate-full`

PR CI is the required full delivery gate at the exact head SHA, and the only verifier of agent work. `make gate-full` is the optional local form for human contributors and retains the machine-wide capacity lock.

### `make codegen` / `make codegen-check`

Regenerate / verify drift on `openapi/compozy.json`, `sdk/client/src/generated/`, `sdk/go/client/`, and `openapi/sdk-samples.json`. The Web app imports API types from `@compozy/client`. Mandatory after any `internal/api/contract` change.

### Test Layers

- **Unit** (`make test`) — fast, race-enabled, per package.
- **Integration** (`make test-integration`) — `+integration` build tag, co-located.
- **E2E Runtime** (`make test-e2e-runtime`) — daemon-side Go harness against `acpmock`.
- **E2E Web** (`make test-e2e-web`) — Playwright against the daemon-served SPA.
- **E2E Desktop Nightly** (`make test-e2e-desktop-nightly`) — real-time desktop soaks, run by the release-PR `e2e-desktop-nightly` job; excluded from the per-PR desktop lane.
- **E2E Nightly** (`make test-e2e-nightly`) — heavy E2E, runs in release-PR `dry-run` job only.

### Real-Scenario QA

The practice of validating CompozyOS the way real users experience it, owned by the `qa-report` (planning, living docs) + `qa-execution` (persona-driven sessions, evidence) pair over the committed `docs/qa/` tree (`state.csv`, `bugs/BUG-NNNN` registry, journeys, charters, dated reports). For release-grade validation of the multi-agent runtime, the `eng-real-scenario-qa` skill adds the playbook harness: an isolated lab (via `eng-qa-bootstrap`), one in-persona operator kickoff, read-only runtime observation, and a strict deliverable/collaboration audit — exercising CLI + Web + API surfaces end-to-end.

---

## "What CompozyOS Is Not"

For positioning consistency on the marketing site and in docs:

- CompozyOS is **not an MCP replacement**. MCP integrates _into_ CompozyOS skills via `metadata.compozy.mcp_servers`.

---

## Surface Names

Aliases are UI labels, never renames. `capability` remains the only name in code, wire, docs, and CLI. Forbidden synonyms stay forbidden.

Canonical values stay in code, payloads, CLI, API, and reference docs; the alias is a UI label only. The canonical noun stays reachable one step deeper — tooltip, detail view, or inspector. An alias that appears in a config key, a wire payload, or a generated reference is a rename, and renames do not happen through this table.

This table mirrors the Surface Aliases table in `COPY.md` §6. The two are one table in two places: a change to either requires the same change to the other. This file owns the reservations; `COPY.md` owns the surface rules that use them.

| Canonical | UI surface alias | Notes |
| --- | --- | --- |
| `daemon` | "CompozyOS" / "CompozyOS is running" | Never "daemon" in end-user UI. |
| `workspace` | "project" | Alias may NOT be "environment" — reserved for process-level variables and operating-system context . |
| `event ledger` | "history" | Use only where the implementation actually exposes the event trail. |
| `tool registry` / `toolset` | "what agents are allowed to do" | A descriptive gloss, not a label swap. |
| `control surface` | — drop from UI | Internal vocabulary; stays the runtime term in specs and docs. |
| `capability` | keep + define on first use | Wire identity `(peer_id, capability_id)` unchanged. `recipe`, `procedure`, and `playbook` stay forbidden everywhere. |
| `session` | keep + gloss on first use | Already everyday English. |
| `terminal` | "Terminal" | First-class product surface. Never label it "console" or "shell pane". |
| `credential request` | "Password request" | Also for a one-time code. Never "permission". |
| `approver` | "Approval device" | `approver` stays in CLI, API, and reference docs. |
| credential `grant` | "Active access" | `grants` stays in CLI and API. Never "grant" or "lease" in the UI. |
| `Loop` | — pending owner decision | Do not alias. `workflow` is released as a forbidden synonym for `capability`, but the historical "workflow" positioning is still warned off (see [Loop](#loop)). |
| `job` / `trigger` (automation entities) | "Automations"; "scheduled automation" (job), "automation on an event" (trigger), "link" (webhook trigger) | One UI noun for both; `job` and `trigger` stay canonical in code, payloads, CLI, tool ids, config tables, and reference docs, one step deeper (Inspect). Never "rule", "workflow", or "recipe". See [Automation](#automation). |
| settings group `Operator` | "Personal" | Group label only. |
| settings section `Observability` | "Diagnostics" | Section label only. |
| settings section `Attention` | "Notifications" | Section label only. |
| Settings → Computers | "Computers" | Manage computers and remote access. |
| settings group `workspace` | "Basics" | Group label only. |
| settings group `runtime` | "Agents" | Group label only. |
| settings group `system` | "Advanced" | Group label only. |
| Loop `generation` | "round" | One iteration of a Loop run. Wire, CLI, and payloads keep `generation`. |
| Loop step `quarantined` | "set aside" | A step removed from scheduling after repeated failures; the UI verb is "Retry" (wire: requeue). |
| fork (built-in Loop) | "Copy and edit" | UI verb for forking a built-in Loop into the project. |
| extension dev overlay | "local development copy" | Menu verb "Unlink local copy". |
| session status tokens (`waiting-for-input`, `hung`, `unhealthy`, …) | "Needs your answer", "Stuck", "Having trouble", … | Display words only; the token stays on `data-badge`/aria. Color only states that need the user. |
| permission `approve-edits` / `auto` / `approve-all` | "Accept edits" / "Auto-review" / "Full access" | Labels only; wire values are unchanged, and `deny-all` and `approve-reads` keep their labels. Exception to one-step-deeper: the value is reachable in the site docs, `packages/site/content/docs/sessions/permissions.mdx` (a label → value table), not in the UI. |
| device kind `mobile` | "Phone" | Device lists show "Phone" and the model name. `mobile` stays in code, payloads, CLI JSON, and reference docs. |
| agent setup section | "Setup" | Section label on the agent home. No canonical wire noun. |
| `SOUL.md`, page slug `what-it-does` | "Instructions" | Setup row, page title, editor head, and aria. Exception: reachable at the page URL (`what-it-does`) and `agents/soul.mdx` in the site docs, not in the UI. Never "What it does" or "How it behaves". |
| `HEARTBEAT.md`, `check_ins`, page slug `check-ins` | "Heartbeat"; one scheduled run is "a heartbeat" | Setup row and page title; copy reads "Next heartbeat", "Recent heartbeats", "Heartbeat is off". Exception: reachable at the page URL (`check-ins`) and `agents/heartbeat.mdx` in the site docs, not in the UI. Code identifiers (`checkIns`, `check-ins-view.tsx`) keep the wire noun. Not the task-lease Heartbeat. |
| `MEMORY.md` | "Memory" | Setup row and page title; entries stay "notes" in copy. Exception: reachable in `skills/compozy/references/agent-memory.md` and the site agents docs, not in the UI. Never "What it remembers". |
| agent tools setup row | "Tools" | Setup row and panel title. No canonical wire noun. Never "What it can use". |

`Roles`, `Hooks`, and `Extensions` keep their names — glossary terms that already read plainly.

---

## Style

- File names: kebab-case for code/config.
- Identifiers in code: Go conventions (`PascalCase` exported, `camelCase` unexported).
- Capability/skill IDs: kebab-case.
- Commit prefixes: `feat:`, `fix:`, `refactor:`, `docs:`, `test:`, `build:` only.

### Check-in source

Something outside the built-in facts that an always-on check-in asks what is new before any model turn. It is an extension kind (`<extension>/<kind>`) or an operator-approved script in the agent's `sources/` folder. It returns keyed items and opaque state committed only with the check that saw them. It is distinct from a wake source (`timer`, `instance_check`) and from automation events.

### Check-in

One run of an always-on agent's Heartbeat. Collection gates and check-in sources run first; an empty or unchanged digest makes no model call. A check-in that reaches the model runs in a hidden session (internal name `triage`) and may call the agent's read tools, native and MCP, through the CompozyOS gateway, plus write tools listed in the approved check-in authority that the main session would run without asking. Provider built-in tools stay read-only. It never asks anyone anything and never creates an approval or clarify request. It answers with nothing to report or with proposals. `[agents.always_on].check_in_tools = "disabled"` makes check-ins tool-less again. UI: one scheduled run is "a heartbeat" (see Surface Aliases).

### Check-in authority

The part of `HEARTBEAT.md` that grants unattended power: `check_ins.allow_writes`, the call caps, every action (`id`, `title`, `instructions`, `auto_accept`), and the agent's MCP `read_only_tools` overrides. It takes effect only after the operator approves its sha256 digest; agent credentials never approve. Until then the whole block is ignored and check-ins get reads only. UI copy: "Check-in changes need your approval". Not a tool approval (`compozy__tool_approvals_*`) and not a source script approval.

### Check-in action

An operator-declared kind of proposal in `HEARTBEAT.md` `actions`, with instructions the main session follows when a proposal tagged with it is picked. Actions are offered to check-ins only while the check-in authority is approved. Not a CompozyOS command, Loop step or automation.

### Auto-accept

An action flag (`auto_accept: true`; UI "Do it without asking me"). The daemon picks matching proposals without the operator when the check-in authority is approved, bounded by `[agents.always_on].auto_accept_per_day` and the main session's queue. A schedule with an operator's [linked action](#linked-action) can run that action without the flag. A proposal it does not pick records why (`limit`, `queue_full`, `unapproved`, `no_main`) when the report is published. Not a permission mode and not "auto-approve".

### Pick

A pick queues one prompt to the instance's main session. The operator or auto-accept can pick each proposal once.
Only the operator can use `compozy__agent_instance_proposal_pick`. The CLI counts from one. Native tools, HTTP and UDS count from zero.
The UI shows “You picked” or “Auto-accepted”.

### Proposal disposition

An operator decision that changes attention without execution. Dismiss permanently closes a tracked action proposal.
Snooze defers attention until a future time within 90 days. Unsnooze restores attention immediately.
Picking a snoozed proposal clears its snooze. Dispositions do not consume the daily auto-accept limit.

## Always-on work

### Action review

At **Auto-review** (`auto`), the daemon can send a proposed tool call to the **Action review** model (`roles.action_review`).
The reviewer can allow the call, refuse it, or ask the operator.
If the reviewer cannot decide, the operator decides. A review cannot override a refusal from a permission rule.
**Reviewing** means that the model is working. It requires no answer.

### Inspection command

A terminal command that matches a known inspection pattern.
At Accept edits and Auto-review, a permitted inspection can run without a question.
Each command in a pipeline must qualify. Operators can add patterns in `tools.terminal.inspection`.

### Automatic decision

A decision that the daemon or reviewer made without asking the operator.
**Without a question** lists these decisions in Activity.
**Always ask** requires a question for a specific tool or command. Full access ignores this setting.

### Held action

A tool call that waits for a decision while the always-on agent continues its turn.
The same approval ID identifies the request in **Needs you**, the session and the phone.
The first decision closes the request. The default deadline is 72 hours.
Approval and execution have separate statuses. The daemon checks the approved call again before execution.

### Editable field and idempotency key

An **editable field** is an input the operator can change before approval. **Approve this version** approves the edited input.
A tool can declare the input that receives an **idempotency key** to identify repeated attempts at one operation.
These declarations do not grant permission to run the tool.

### Uncertain operation

An external action whose result the daemon cannot confirm.
The agent must check the result before another attempt. If evidence is unavailable, **Needs you** asks the operator what happened.

### Suspicious item

External content that appears to contain instructions for the agent.
A check-in isolates the item and continues with the other items.
The operator can inspect the text before releasing or discarding it.

### Schedule mode

| UI label | `delivery_mode` | Behavior for an always-on agent |
| --- | --- | --- |
| Do the work | `act` | Run the instruction within the limits of the agent and the schedule author. Only a schedule can start this mode. |
| Check quietly | `check` | Check the sources and report a relevant result. |
| Always send a report | `report_always` | Send a report even if nothing changed. |

A **routine suggestion** proposes a schedule from repeated requests. The operator can review and change the schedule before creating it.

### Follow-up

A commitment (`commitment`) or expected reply (`reply`) for one instance.
A conversation entry needs an exact quote. A manual entry can omit the quote and deadline.
The agent checks the source before a reminder. Only the operator can dismiss an item.

### Expected answer

The answer that closes a follow-up (`expects`): a reply (`reply`, default), an approval (`approval`) or a file (`item`).
The daemon records the answer as `accepted`, `refused` or `unclear`. Only the operator can close an approval by hand.
**UI label:** the panel names the answer, for example "Approval from Ana" / "Aprovação de Ana".

### Incomplete check

A check-in with at least one read that failed and did not succeed later (`read_status: "incomplete_read"`).
The report names the failed reads. An incomplete check never means that nothing changed.
It is not a failed read of a [check before a job](#check-before-a-job), which has its own result.

### Linked action

One approved [check-in action](#check-in-action) that a **Check quietly** schedule can run (`action_id`). Triage can only read and propose it.
The operator's link permits the run without `auto_accept`. Links from agents, packages and files need the flag.
**UI label:** "Then run" / "Depois, executar".

### Check before a job

A read of one source that decides whether a scheduled job starts. The wire, CLI and config name is `precheck`.
The first read sets a baseline. Later reads start the job only for a change. Each job keeps its own source position.
Use **check** in UI text and errors. Keep `precheck` for the field, the verb and `[automation.prechecks]`.
**UI label:** "Check first" / "Verificar antes". Do not call it a check-in, which is a run of the agent.

### Trigger template

A source reader with its fields, operators and sample that a trigger can use (`template_id`). It supplies the `source.changed` event.
Extensions can declare templates. It is not a prompt template.
**UI label:** "Ready triggers" / "Gatilhos prontos" for the choices in the editor.

### Filter rule and discarded event

A **filter rule** compares one event field with a value (`filter_rules`). All rules must pass. The older `filter` map compares exact values.
A **discarded event** matched the event and the scope but failed a rule. Only the operator can run it again.
**UI label:** "Only if" / "Somente se" for the rules, "Discarded events" / "Eventos descartados" and "Run anyway" / "Executar mesmo assim".

### Day card

One card for each agent and local day that joins the **Always send a report** schedules (`day_card`). Each schedule has a section.
A later report updates the card instead of adding another report to the conversation. Each report stays in the history.
**UI label:** "Today" / "Hoje" in the companion panel. Use "day card" / "cartão do dia" in text.

### Held proposal kind

A temporary pause for new proposals of one kind (`held_until`, `hold_reason`). Repeated dismissals or ignored proposals start it.
An **ignored** proposal appeared on the screen and got no answer for 24 hours.
A pick or the release control ends the pause. The pause does not hide approval requests, login failures or follow-ups with deadlines.
**UI label:** "Return to normal pace" / "Voltar ao ritmo normal" for the release control.

### Daily notice limit

The number of notices that one agent can send in its local day (`notices_per_day`). Reports and direct notices share it.
The day card keeps the notices above the limit without an alert (`held-daily`). Questions, approvals and failures do not count.
**UI label:** "Daily notices per agent" / "Avisos diários por agente" for the setting and "Notices without an alert" / "Avisos sem alerta" in the card. Use **notice** / **aviso**, not "notification", for this count.

### Phone notice

An agent notice that the computer also sends to the phone (`notice_pushes`, push kind `notice`). Only the default profile sends it, and each phone must enable it.
It is not a request: questions, approvals and password requests use "Needs you" and go first. A notice above the daily limit does not go to the phone.
A notice is **seen** when the operator interacts with the focused window that shows it. An open session alone is not sufficient.
**UI label:** "Agent notices" / "Avisos dos agentes" on the phone and in Settings.

### Linked Goal

A Goal that the operator starts in the main session of an always-on agent and that runs in a separate session.
The main session keeps the controls after a rotation. In a Git project, the Goal uses its own worktree.
In Portuguese, use "meta vinculada". Do not call it a background Goal or a subagent.

### Agent team

The open [Swarm](#swarm) that an always-on agent leads from its main session. The agent pays for its members.
**UI label:** "Team" / "Equipe" in the companion panel, and "Agent teams" / "Equipes dos agentes" in Settings.
A person in the team is a **member** / **membro**, not "integrante".

### Spend owner

The always-on agent that pays for a turn (`spend_instance_id`). The linked Goal, its children and the members of a team keep the same owner.
The daemon records it when the turn starts. A later change of session does not move a past cost.

### Reserve model

One model in the ordered list that an agent can use when its own model is unavailable. The field is `fallback_chain`.
A **temporary model change** (`limit_fallback`) uses the next reserve model when a provider limit lasts at least `min_wait`.
The original model returns after the limit resets. A personal model selection ends the temporary change.
**UI label:** "Reserve models" / "Modelos reserva". Keep "fallback" for the field, the config table and the reference docs.

### Desktop app permission

The permission of one agent to use one app on this computer, in one project and profile (`native_app_grants`).
**Read** lists windows and reads them. **Control** also opens the app and sends input. Only the operator can give it.
Full access and saved tool approvals cannot replace it. **Stop** blocks input until the next message to that agent.
**UI label:** "Desktop apps" / "Apps do computador", "Read" / "Ler" and "Control" / "Controlar". The wire name is `native_apps`.
Do not use "desktop app" alone for the CompozyOS program in the same paragraph. Write "the CompozyOS desktop app".

### First task

A short task from a fixed catalog that a person can run without a prompt (`first_task`). It has read limits and a three-minute limit.
It has no native tool. A **routine** from its result is a suggestion that only a person can accept.
In Portuguese, use "primeira tarefa".

### Agent import

A copy of an agent from Hermes, OpenClaw or OpenBot into a global definition. Only a person can start it.
The preview separates what enters from what stays out, with a reason for each item. Imported routines stay paused.
**UI label:** "Enters" / "Entra" and "Stays out" / "Fica de fora". Do not confuse it with a [moved session](#moved-session).

### Agent move

The change of an always-on agent to another linked computer (`agent instance move-to-computer`, `move_id`). Only one computer runs the agent at a time.
The agent keeps its instance ID, memory, schedules, triggers and pending work. Logins, approvals and the old conversation stay. Only a person can start, cancel or restore it.
- The **source** is the computer that the agent leaves. The **destination** is the computer that receives it (`target` in the API).
- The **owner generation** (`owner_generation`) tells which copy is current. Compozy Cloud keeps it. A copy with an older number stops.
- **Restore here** starts a local copy after the other computer leaves the account. It does not include later work.

**UI label:** "Move to another computer" / "Mover para outro computador", and "Restore here" / "Restaurar aqui". In Portuguese, the noun is "transferência".
Do not confuse it with a [moved session](#moved-session), which moves one conversation and its code, or with an [agent import](#agent-import).

### Agent delivery

A file, a report file or a pull request that an agent produced (`kind`). The `proof` field gives the strength of the evidence.
**Confirmed** (`proven`) means that the daemon observed the file change or the pull request. It does not mean that the work is correct.
**Stated by the agent** (`declared`) means that only the agent reported it. Do not write "verified" for either value.
**UI label:** "Deliveries" / "Entregas", "Confirmed" / "Confirmado" and "Stated by the agent" / "Declarado pelo agente".

### Memory change

One recorded edit of the memory of an agent, with its author and the lines that it touched. Only the operator can undo it.
**Undo** restores one change and keeps later notes. **Older versions** restores the complete file and removes later notes.
A **joined note** is the result of two notes that the daily maintenance (`memory_tidy`) united. It keeps the sources of both.
**UI label:** "Changes" / "Mudanças", "Undo" / "Desfazer" and "Older versions" / "Versões anteriores". In Portuguese, use "unir", not "juntar".

### Learned note

A memory entry that the background model derives from an operator message.
The **Learned** label identifies its origin. Automatic learning cannot change operator rules.
**Recall** adds relevant active notes to context. The **Archive** keeps expired and older notes available for search.

### Background work and monthly limit

**Background work** (`roles.background`) selects a model for tasks such as check-ins and automatic memory.
A **monthly limit** caps autonomous work for one instance or all agents by token count or known cost.
**At least** means that some usage has no price. The operator can continue working during a budget pause.

### Delivery check

A check for evidence that the agent completed a request. Activity shows **Done**, **Waiting**, **Blocked** or **Needs you**.
**Delivery not checked** means that verification was unavailable.
The **gap** (`gap`) names the missing result or proof. The **next step** (`next_action`) suggests one action and gives no permission.
It checks one turn. An [agent delivery](#agent-delivery) is an item in the list of finished work.
The **repeat limit** stops consecutive identical tool calls with identical results. Waits and monitors do not count.

### Approval reminder

A phone notification about a pending decision. **Quiet hours** delay reminders.
The computer owns the settings for all its phones.

## Case tracking

### Case

One problem, followed from its first signal to its result, with every session that worked on it.
Only check-in sources open cases today. Nobody claims, schedules or runs a case: it is not a Loop run.
A batch of signals is not a case, and a proposal is not a case.

**UI label:** "Case" / "Caso". The product term. Never "incident" or "trail".

### Signal

One keyed item that a check-in source returned. It is the origin of a case. What an agent told the
operator is a report, never a signal. A terminal signal (`SIGINT`) is a different concept.

**UI label:** "signal" / "sinal".

### Case step and attempt

A **step** is the work of one agent, in one role, for one caller in a case. An **attempt** is one try at
a step, in one session. Loops also have steps: say "case step" when both appear.

**UI label:** "step" / "etapa", "attempt" / "tentativa". A link between agents reads "{A} asked {B}",
never "hand-off": `handoff` belongs to Network.

### Case result

A recorded fact about how the work ended: the source or the operator says the problem is solved
("resolved"), a pull request is open or merged ("delivered"), or an agent states no action or a move to
Spec Cycle. A finished turn and the text of a reply are never results. Only the source or the operator
says "resolved".

**UI label:** "result" / "resultado".

### Case evidence

How a case knows a link: **recorded** (a stored fact joins both ends), **derived** (a fixed rule joins
them, and the case names the rule) or **missing** (something is known to be absent). The wire value of
the third kind is `unknown` or a gap.

**UI label:** "Recorded", "Derived", "Missing record" / "Registrado", "Derivado", "Registro ausente".
Never "gap" on an end-user surface.

### Quiet heartbeat

A heartbeat that called no model. It is grouped as source failed, outside active hours, did not run,
nothing changed or nothing found. A heartbeat that called a model and found nothing is not quiet.
**Check-in** stays the canonical noun in code and wire. "Quiet check" is a Heartbeat delivery mode.

**UI label:** "quiet heartbeat" / "heartbeat silencioso".

## Result view

A native tool result contract selected by `result_view`: `compact` is the default projection
and `full` is the complete record. Single-result tools do not accept the selector.
This differs from registry `ToolView`, which combines a descriptor with availability and
policy diagnostics; it is not a returned-record selection.

### Value completion

TAB completion that offers live identifiers a command argument or flag accepts, such as a
session ID, workspace reference, agent name, provider, model, profile, task, loop,
automation, worktree, folder, extension, computer, vault ref or toolset. Distinct from
static command and flag completion, which comes from the command tree. Value completion is
read-only and never starts the daemon.

### Completion candidate

One value offered by value completion, optionally paired with a human description shown by
shells that support completions with descriptions. The value is the exact token the command
accepts; the description never carries secret material.
