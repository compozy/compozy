# Extension Authoring

Write a CompozyOS extension. Lifecycle mechanics — generation handles, instance scoping, dev overlays,
reload semantics, logs, install trust, publish credentials — live in
`references/extensions.md`. Native tool IDs and risk flags live in
`references/native-tools-management.md`. Read this file for what goes in the code.

## Contents

- Code-first model
- Templates
- Declaration shape
- Ready callback lifecycle
- Permissions and consent
- Provide surfaces
- [Tool approvals and hooks](#tool-approvals-and-hooks)
- Contributed commands
- Transcript components
- Command palette contributions
- Generated manifest
- Structured workflows

## Code-First Model

The SDK declaration is the single source of truth. `compozy extension build` starts the built binary
with the `__describe` argument, reads the contract it prints, and generates
`dist/gen-<hash>/extension.toml`. Never hand-write or hand-edit a manifest for a subprocess
extension: the next build overwrites it. Hand-written manifests are for resource-only extensions,
which run no extension process. When a native resource-only manifest declares at least one skill,
agent, Loop, automation, or layout path, `build` validates and copies those resources without running
build or describe commands. Executable extension contracts — including hooks, tools, MCP servers,
and command groups — still require `package.json` or `go.mod`.

There is no second place to declare identity, schemas, permissions, tools, hooks, or commands, so
schema-digest drift cannot occur. Manifest generation is deterministic; identical source produces a
byte-identical manifest.

Published SDKs, both version-matched to the daemon: `@compozy/extension-sdk` on npm and
`github.com/compozy/compozy/sdk/go`. `build` writes `min_compozy_version` as the higher of the SDK
release floor and the floor the extension declares in its SDK definition
(`ExtensionDefinition.MinCompozyVersion` in Go; empty keeps the SDK floor). Declare at or above the
floor of the SDK release you build against: `build` checks semantic-version syntax and clamps
against the daemon's embedded SDK floor, but cannot detect a declaration below your own SDK
release's floor, so declaring lower understates compatibility.

SDK definitions declare install inputs with `inputs` (TS) / `Inputs` (Go) in the manifest
`[[inputs]]` grammar, each env binding listed in `requires_env`; describe emits them only when
non-empty and then raises `min_compozy_version` to at least 0.7.9. `build` validates them like TOML
inputs and fails on a secret default or an unlisted binding name.

## Templates

`compozy extension init <name> --template <template> [--dir <path>]` writes source plus
`package.json` or `go.mod` and nothing else.

| Template                  | Use for                                                            |
| ------------------------- | ------------------------------------------------------------------ |
| `tool-provider-ts`        | Agent-callable tools in TypeScript (default).                      |
| `tool-provider-go`        | Agent-callable tools in Go.                                        |
| `transcript-component-ts` | A static transcript component and a bound tool in TypeScript.      |
| `transcript-component-go` | A static transcript component and a bound tool in Go.              |
| `view-provider-ts`        | A programmable palette view with React.                            |
| `loop-watch-source-go`    | The `loop.watch_source` provide surface.                           |
| `heartbeat-source-go`     | Check-in source polling with bounded keyed items and opaque state. |

## Declaration Shape

Go:

```go
extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
	Name: "hello", Version: "0.1.0", Description: "…",
	Subprocess:  compozysdk.DescribeSubprocess{Command: "./bin"},
	Permissions: compozysdk.PermissionsConfig{Requires: []compozysdk.HostAPIMethod{"sessions/list"}},
})
compozysdk.Tool[searchInput](extension, "search", compozysdk.ToolOptions{
	Description: "…", ReadOnly: true, InputSchema: searchInputSchema,
}, handleSearch)
extension.Run(context.Background())
```

TypeScript uses `new Extension({...})`, `extension.tool<TInput>(name, options, handler)`, and
`extension.start()`. Hook resources run through their declared one-shot subprocess executor; the
persistent extension protocol has no hook-execution method.
Register `extension.hook(event, options, handler)` in TypeScript or `extension.Hook(event, options, handler)` in Go.
The SDK declares the event and handles `--hook <event>` before startup. Return a patch for the single input object.
The build rejects each `supported_hook_events` entry without a registered handler.

Registering a tool adds `tool.provider` to `capabilities.provides` automatically; do not declare it.
The handler name plus the extension name produce the tool ID `ext__<extension>__<tool>`: each segment
lowercased, `[a-z0-9]` kept, every other run of characters collapsed to a single `_`, and `__`
reserved as the separator.

`InputSchema` is a JSON Schema object. Provide `OutputSchema` only when the tool has one; the digest
of each is computed by the SDK and re-verified by the daemon.

For U+2028 and U+2029 in schema keys or values, `__describe` and `provide_tools` accept the
TypeScript SDK's literal UTF-8 digest and the Go SDK's escaped digest for the same schema. Published
tool identities and stored Loop schema pins use the escaped digest.

Registration closes at `initialize`. Register every tool, hook, watch source, and command group
before `Run`/`start`.

## Ready Callback Lifecycle

The TypeScript SDK selects protocol 1 when `supported_protocol_versions` includes it.
Use `extension.onReady((host, session, { signal }) => ...)` to start work after initialization.
Pass `{ signal }` to Host API methods. Shutdown and stdin closure abort the signal.
Register cleanup with `extension.onClose`. The default stdio runtime exits after a one-second grace period.
Use `exitOnClose: false` when another application owns the process.

Reserve stdout for JSON-RPC. Write diagnostics to stderr.
Check `supported_protocol_versions` for protocol 1 when the daemon prefers a newer version.
Go `OnReady` callbacks start after the SDK writes the initialization response. Register them before `Run`, treat `ctx.Done()` as
the stop signal, and return promptly. On shutdown, the SDK cancels accepted callbacks and takes one
bounded drain snapshot at the request deadline or negotiated runtime timeout. Observable completion
wins when completion and deadline are both ready; `Run` reports non-cancellation failures captured
by that snapshot, while failures recorded after a deadline decision are excluded. A callback that
outlives that decision may outlive `Run`. Registrations after shutdown or runtime closure are ignored.

## Permissions And Consent

The default Host API limit is 10 calls per second with a burst of 20.
`view/patch` permits 60 per second with a burst of 120 per profile and workspace.
Use `sdk.RetryAfter(err)` for `-32002` and `429`. Retry only safe operations.
View handlers have three seconds. Publish slow results later.
By default, `sessions/events` returns the latest 200 matching events in sequence order.
For the full history, start with `forward: true`, `limit: 200` and `offset: 0`.
Set `offset` to the last sequence on each page.
Each JSON-RPC frame must fit in 10 MiB. An oversized result fails only its own call.
Use `sdk.NewToolFailure` for public domain errors. Keep private details out of messages.
The Go SDK accepts `webhook_secret_value` only for trigger creation and updates.
Use `extensiontest.NewHost` for tests with real frames, deadlines and grants.

`permissions.requires` is the single authored list: the Host API method paths the extension calls,
validated against the closed Host API method set at build, validate, install, and load. An unknown value is a
hard error, never a silent no-op. Go exports typed method constants. TypeScript exports `HostAPIMethod` and `HostAPIMethodMap`.

CompozyOS derives operator-facing consent areas (`area:access`, such as `sessions:read` or
`sessions:write`) from that list. Consent areas are a display and policy projection and are never
authored. `compozy extension validate <dir> -o json` returns `consent_areas`; show that to the user
before proposing an install.

Grant ceilings by install source: dev links (`workspace`), local-path installs (`user`), and bundled
extensions get every declared method. Published installs (`curated`, `github`, `git`) run under the
marketplace tier, limited to `logs.read`, `observe.read`, `session.read`,
`skills.read`, and `tool.read`; anything outside is dropped at grant time with a recorded diagnostic.
Design a mutating extension as a local or dev-linked install, not a published one.

### Durable session input

An extension that guides a busy session must use the daemon-owned input operations. `sessions/prompt`
accepts `mode` (`queue`, `interrupt`, or `steer`). Both `interrupt` and `steer` require
`expected_turn_id`; its result reports
`status` and `delivery`. Treat those fields as the admission decision. A transcript marker only records
history; it is not an action result.

| Intent                                          | Host API method           | Permission      |
| ----------------------------------------------- | ------------------------- | --------------- |
| Read pending input in dispatch order            | `sessions/inputs/list`    | `session.read`  |
| Replace a queued input and its durable identity | `sessions/inputs/replace` | `session.write` |
| Remove a queued input                           | `sessions/inputs/cancel`  | `session.write` |
| Promote a queued input into steering            | `sessions/inputs/promote` | `session.write` |

Goal-engine prompts are excluded from these operator queue reads and mutations. Control Goals
through their dedicated lifecycle operations.

Read `origin.kind` on queued inputs and `sessions/read` user excerpts when present. A
`session` origin includes `session_id`. An `extension` or `component` origin includes
`provenance`. Queue entries can also carry `owner_kind`, `synthetic_kind` and
`coalesced_wakes`. Older entries may lack origin. Never infer a sender from message text.

Every mutating input operation names `workspace_id`, `session_id`, and `queue_entry_id`. Replace and
promote also require fresh `text`, `message_id`, and `idempotency_key`; promote requires the current
`expected_turn_id`. Read the list again after an action instead of maintaining a private queue or
assuming an input was delivered from its position alone.

### Prompt a session from a tool

Declare `sessions/prompt` with `session.write` and `sessions/prompt/status` with
`session.read` when an extension submits a prompt and tracks its admission. Pass the current
tool request's `invocation_id` to have the daemon stamp the origin. Agent session origins
carry a sender header and follow the daemon's hop and pair limits.
The header gives the recipient the message ID for `in_reply_to` when available.
A session-less invocation carries operator origin. Use the stamped `caller.kind` to identify a human tool caller and
`subject_session_id` to identify a session the human selected.

For background prompts, omit `invocation_id`. For a generated notice triggered by a tool
call, pass its `invocation_id` with `extension_notice: true`. The host validates the call
and attributes the notice to the bound extension. Leave this flag unset when relaying the
caller's message.

The host checks profile and workspace ownership for prompts, session events and queue operations.
Without an invocation, the host adds the extension sender header. Its queued notices follow
operator and session messages, wait through instance pauses and cannot be edited or promoted.
Use the original invocation for messages you forward on behalf of its caller.

Set `wait: "admission"` to return after acceptance or queueing. Set `when_busy: "queue"` to
deliver after the current turn. Send this field without `mode`. Read
`sessions/prompt/status` with the workspace, session, and idempotency key after an uncertain
delivery. Reuse the message identity and idempotency key when repeating the same admission.
For a pre-upgrade Swarm notice with an operator receipt, recover by status. Resubmitting it as
an extension notice returns `session_prompt_idempotency_conflict`. Keep the original receipt.
Pass `refuse_if_stopped_by: ["human"]` when a wake must respect an operator stop. The host
returns `session_stopped` before starting a turn if the last stop actor matches.

Declare `session.subscriber` and implement `sessions/changed` to receive the latest snapshot
for sessions annotated with your extension’s namespace. Compare `stop_seq` and `stopped_by`
even after a session resumes. Repair missed notices with `sessions/list` and include archives.

Declare `sessions/usage/summary` with `session.read` to read usage for a group.
Pass `workspace_id` and `annotation: { namespace, key }` with your extension's
namespace and the exact group key. Each matching session in the acting profile
returns `{ session_id, usage }` with the existing `sessions/usage` shape, including
archived sessions. Check `complete` before treating the sum as final. It is false
when any session has no reported total tokens.
Add `turns: [{ session_id, turn_ids }]`, with at most 200 turn IDs, to get
`{ session_id, turn_id, total_tokens }` for each turn that has a token report.

Swarm can validate a managed integration checkout with `worktrees/get` and the active `landing_invocation_id`.
It can pass `landing_worktree_id` to `sessions/children/create` alone for shared work or with `worktree.base` set to `caller_head` for an isolated copy.
The host checks the workspace, profile, state and repository. This grants no ownership.
For guarded removal, use `landed_in.session_id`. Only Swarm can use `landed_in.worktree_id`. The extension must own the source.

Use `worktrees/get` with `session.read` to inspect a working copy your extension created.
Use `worktrees/remove` with `session.write` for guarded removal, and pass
`landed_in: { "session_id": "sess-…" }` when removal requires the commits to be present in
another session’s checkout.

### Loop execution inspection and result pages

Declare `loops/executions/list`, `loops/executions/get`, and `loops/executions/result` with
`loop:read` when an extension needs to inspect daemon-owned Loop execution attempts or read the exact bytes of an execution result (`has_result: true`). Every call is bound to the extension's trusted profile and
workspace; cross-workspace reads are rejected. For `loops/executions/result`, send `run_id`,
`execution_id`, byte `offset`, and page `limit`. Continue from `next_offset` until `eof`; join the
base64-decoded bytes before decoding UTF-8 text.

The retired `tasks/*` Host API methods and `task.read`/`task.write` permissions were removed in
CompozyOS v0.8.5. Existing extension manifests declaring them still load with a diagnostic warning
and receive `host_api_retired` if they invoke a retired method.

### Durable session runtime

Use `sessions/runtime/set` and `sessions/runtime/clear` with `session.write` when an extension must
change next-prompt runtime intent. Both require `workspace_id`, `session_id`, and the current
`expected_revision`; set also requires the complete runtime selection. They return `SessionStatus`,
do not start or reconfigure ACP, and reject a stale revision. Read session status again after a
conflict rather than retrying the old selection.

### Session catalog archive

Use `sessions/archive` and `sessions/unarchive` with `session.write` to control catalog visibility
without deleting history. Only stopped sessions can be archived. `sessions/list` excludes archived
rows by default and accepts `archive` as `exclude`, `only`, or `include`. Archived sessions remain
available through direct read methods, but must be unarchived before a prompt or resume operation.

### Extension-owned child sessions

Declare `sessions/children/create` and call it with the active tool invocation ID. The host uses
the invocation's session as the child parent. Supply your extension name as the annotation
namespace and reuse the same annotation tuple and creation intent on retries. An ordinary parent with an
enforced session policy or spawn budget cannot use this method.

For an always-on agent, read `instance_team` in the active main session's `sessions/status` result.
Only that session can create children. Each child needs an exclusive worktree and inherits the agent and parent restrictions.
Set `require_child_eligible` and list local tool names in `required_child_tools` when you call `sessions/annotate`.
A lead annotation blocks main session rotation until you record its outcome or clear the annotation.
Reuse the same creation receipt at capacity. For `instance_child_limit`, inspect `live` and `limit` before a new request.

For a separate checkout, pass `worktree` with `base: "caller_head"` to pin the caller's commit. Keep the same ID on retries.
To reuse a ready checkout, pass `worktree_id` alone with a new annotation name.
The ownership rules of `worktrees/get` apply. The host preserves local changes and reports the current branch.
A detached HEAD gives an empty branch. Only ordinary sessions can omit both fields to share the parent's checkout.

Use `sessions/annotate` with the invocation ID and `expect_key` to update the caller's annotation.
Set `require_child_eligible: true` to apply the child-session eligibility checks before changing the annotation.
When the group ends, set `outcome` on the annotation of kind `lead` to `delivered`, `partly`,
`cancelled`, or `finished`. Use `finished` when the group reported no outcome. Set `left` to the number
of open items for the operator. The session list and the board show both values. Other kinds
cannot have them. Omit both fields to clear them when the lead starts a new group.
Read your extension's annotations through `sessions/list` with `annotation: { namespace, key? }`
in the matching workspace. Follow `next_cursor` until `complete` is true. Pass `archive: "include"`
if the reader needs archived sessions.

### Session conversation excerpt

Declare `sessions/read` and pass one explicit `session_id` with `workspace_id`. An extension
bound to the workspace can omit `workspace_id`. The method requires `session.read` and checks
profile and workspace ownership. The result gives the redacted title, creation and last-update
timestamps, the count of retained user and assistant messages with visible text, and excerpts
from the latest 12 such messages in transcript order. `has_older` marks older messages. The title is
capped at 256 UTF-8 bytes and each excerpt at 1,024 UTF-8 bytes after redaction. Tool payloads,
reasoning and text nested under tool calls are excluded. Choose the session IDs and build the
digest in the extension.

## Provide Surfaces

Closed set, validated at build, install, and load.

| Provide                         | Extension must implement                                | Public       |
| ------------------------------- | ------------------------------------------------------- | ------------ |
| `tool.provider`                 | `provide_tools`, `tools/call`                           | yes          |
| `model.source`                  | `models/list`                                           | yes          |
| `loop.watch_source`             | `watch/poll`                                            | yes          |
| `heartbeat.source`              | `heartbeat/source_poll`                                 | yes          |
| `view.provider`                 | `view/open`, `view/event`, `view/close`                 | yes          |
| `transcript.component_provider` | `component/render`                                      | experimental |
| `forge.provider`                | `forge/capabilities`, `forge/status`, `forge/pr_create` | yes          |

Missing a required service method fails the build.

Every `watch/poll` response requires a stable `event_key`. The runtime trims it and normalizes its
Unicode to NFC, one canonical byte form. Invalid UTF-8 and values over 256 bytes are rejected before
a Loop starts. Redelivery of the same source key and event key returns the existing Loop run as a
structured suppression instead of starting duplicate work.

A `forge.provider` reports which Git remotes it serves, its pull-request vocabulary, availability,
default branch, compare URL template, and PR template paths. Register `forge/capabilities`,
`forge/status`, and `forge/pr_create` together with `ForgeProvider` in Go or `registerForgeProvider`
in TypeScript. Served capabilities name the provider/remote, request noun, open/view labels,
`supports_draft`, optional `{base}`/`{head}` compare template, ordered template paths, and a
credential source of `binding` or `gh` when available. Status returns pull-request identity/state,
merged evidence, and fetch time, and may add `checks` (at most 64 `failed_names`) and optional `reviews`
(submitted reviews without their text, unresolved `threads` with the `commit` each was opened on,
`unresolved_threads`, `truncated`), which pull request monitors read. Omitting `reviews` leaves them not
observable; `reviews_unavailable` reports a read that failed this time. Create accepts head/base/title plus optional body/draft and returns
`created` or `opened_existing` with a positive number and absolute URL. Use only
`credential_absent`, `credential_expired`, `rate_limited`, or `unsupported_remote` as safe causes;
never return credential values. A `rate_limited` capabilities or status result may carry `retry_after`;
the daemon then calls that provider for no forge read until that time (one minute when absent), and
reuses an available capabilities answer per remote set for ten minutes. `remote_urls` holds the forge
address: the daemon replaces an SSH host alias of `github.com`, `gitlab.com` or `bitbucket.org`, and a
remote on another host arrives unchanged.

A `heartbeat.source` item can carry `case_key` and `status`, which feed case tracking. Send them only
when the request lists them in `features`. Their rules are in `references/agent-definitions.md`.

## Tool approvals and hooks

Declare `approval` in the tool registration. Use `Approval` in Go.
The build writes `[resources.tools.<handler>.approval]` in the generated manifest.
For a payment tool with string inputs `memo` and `request_id`, use these options.

```json
{
  "approval": {
    "payment": true,
    "editable": [{ "path": "/memo", "label": "Memo", "kind": "text" }],
    "idempotency_key": "/request_id"
  }
}
```

For MCP tools, use `compozy.com/payment`, `compozy.com/editable` and `compozy.com/idempotency_key` in `_meta`.
A payment needs the operator below Full access. Use JSON Pointers to declared fields.
Only existing values can change. Choose `text`, `multiline` or `email_list`.
Never make credentials or the key editable. The service must prevent duplicate effects for the same key.

Use asynchronous hooks to observe these events.

- `permission.reviewed` reports the verdict and reason without the arguments.
- `approval.held` records a pending action. Read `execution_status` on `approval.executed` for its result.
- `operation.uncertain` identifies an effect that needs verification.
- `turn.delivery_checked` reports the delivery state of a request.
- `agent.instance.content.held` identifies suspicious content that needs a decision.
- `agent.instance.follow_up.changed` reports a change in a follow-up.

## Tool Visibility

`visibility` of a tool is `model` or `operator`. Use `operator` for an action that only a person can do. A tool that omits
`visibility` has `operator`, so set `model` on each tool that an agent calls. An `operator` tool does not enter the tool list
of a session. A person calls it from a session panel or with `compozy tool invoke`. A call from an agent, an app, an
automation or the daemon returns `tool_denied` with the reason `visibility_denied`. The `compozy tool` commands in the
shell of a managed session count as calls from an agent. Deny lists, source policy and approval still apply to the person.

## Contributed Commands

A command is presentation metadata on a tool. Add a `command` block to the tool registration
(`verb`, `summary`, optional `example`, and a `flags` map of CLI flag name to top-level input-schema
field), and declare parent groups with `extension.CommandGroup(path, summary)` /
`extension.commandGroup(path, summary)`.

Build and manifest load both enforce: `/`-joined paths with maximum depth 2; groups non-executable
and never leafless; unique paths per extension; no leaf that is also a group prefix; no group-level
flags; and flag names outside the reserved host set `agent, approval-token, cmd, help, input, json,
o, output, session, workspace`.

Flag projection accepts only scalars (`string`, `boolean`, `integer`, `number`), nullable scalars,
enums of the projected scalar, and arrays whose `items` is one supported scalar (repeatable flag).
Objects, nested arrays, tuples, `oneOf`/`anyOf`/`allOf`/`not`, conditional schemas, and unresolvable
`$ref` are rejected at build with an `--input` remediation.

`compozy extension exec <ext> --cmd <path>` performs exactly one
`POST /api/tools/ext__<ext>__<tool>/invoke`, so policy, approvals, risk gates, and
`trusted_workspace` apply unchanged. Agents do not need `exec` — call the tool ID directly.

## Transcript Components

Use `transcript-component-ts` or `transcript-component-go` with the exact SDK version that
matches the daemon. This authoring surface is experimental. Declare the component in
`resources.transcript.components` with a local `id`, PascalCase `name`, `title`, and an object
`props_schema`. Set `args` explicitly in positional order and include every required schema
property. Leave `args` absent or empty to expose it only through tool binding.

Register the matching renderer with `extension.component(id, handler)` in TypeScript or
`ext.Component(id, handler)` in Go. It provides `transcript.component_provider` and implements
`component/render`. Use builders from `@compozy/extension-sdk/transcript` or
`github.com/compozy/compozy/sdk/go/transcript` to return a v1 block. Bind a tool with
`resultComponent` (TypeScript) or `ResultComponent` (Go), then populate its structured result
with props that satisfy the component's schema. Describe raises the compatibility floor to
0.8.5 for transcript declarations. Live components additionally require `view.provider` and
a TypeScript extension.

After a bound hosted tool succeeds, CompozyOS passes its structured result to the renderer.
A text-only result supplies `{}`. Rendering has a three-second limit. The session retains the
validated snapshot, or a render error, when the extension updates or is no longer available.
The tool response follows the ordinary hosted call path.

Run `compozy extension components <extension> --json` to get component IDs, OpenUI names,
bound tools, argument order, and status. Run `compozy extension component render <component-id>
--props @props.json --json` or pass inline JSON to preview the validated block without saving it.
If the CLI reports `component_props_invalid`, fix the property named by the JSON pointer.

In agent messages, use an `openui` fence with positional arguments and a `root` assignment.
For example, `root = Card("Issue", [Ext_Linear_IssueCard("ENG-142")])`. The startup component
catalog lists available extension signatures. Use `Link(title, url)` and `Copy(title, text)`
for actions written directly in a fence. The session retains resolved snapshots across reopen,
including after an extension update or disable. Set `session.component_catalog = false` to
omit the startup catalog from new sessions.

Extension-rendered blocks can add `tool`, `navigate`, and `prompt_session` actions. Reference a
tool by its local name or its canonical ID under the rendering extension. Tool actions run under the
session policy with operator attribution. For `prompt_session`, request `sessions/prompt` in
`permissions.requires` and supply the exact message the operator sees before confirming. Use
`"$active_draft"` to send the currently selected draft body. The message carries
`component:<component_id>` provenance. Availability follows the current extension and session state.

For a live transcript component, set `live = true` and register the React component with
`registerReactComponents` from `@compozy/extension-react/transcript`. It registers both the
snapshot renderer and the live renderer, so do not call `extension.component` for the same ID.
Read stored props with `useComponentProps`. The `view/open` request identifies the surface as
`transcript` and includes the local component ID, agent session ID, and block ID. Return a block
on open, then send blocks or revision-fenced patches. Declare `view/patch` in
`permissions.requires` for updates pushed between handler replies. The host accepts the
`toast`, `copy`, and `open_url` effects.

## Command Palette Contributions

Set `resources.cmd_palette` in the SDK definition to add commands, default shortcut suggestions, and
extension-owned views. IDs are local in source and become `ext.<extension>.<id>` at runtime. Tool
actions may reference only tools from the same extension; declarative views require a read-only
source tool. Invalid contributions fail build, validation, install, or dev reload instead of entering
the live catalog.

For a programmable view, start with `view-provider-ts`, declare `program: true`, and map view IDs to
React components with `registerReactViews` from `@compozy/extension-react`. This registers the
`view.provider` surface (`view/open`, `view/event`, `view/close`). Add `view/patch`
to `permissions.requires` when the provider pushes frames. Each attached client owns an isolated
session. Marketplace extensions can request `view/patch` for their own sessions.
Data hooks use this permission to publish updates. Each handler receives `{ signal }` last.
Use `useViewSignal()` to cancel work when the session closes.
Go extensions can implement the same service methods. For the dedicated Go and TypeScript panel
APIs, see [Session Panels](session-panels.md).

The shared view-session transport forwards optional client capabilities to `view/open`. A custom
client declaring `resync` can request a full payload after a marked SSE frame and send
`visibility` with a boolean argument. A client declaring `collection` can receive revision-fenced
collection frames. The [transport reference](https://compozy.com/docs/extensions/cmd-palette)
describes the fields and limits.

Default shortcuts never override core or operator bindings. A conflict stays dormant and Settings
reports the owner. Enabled unhealthy extensions keep their palette entries visible but unavailable
with the health reason. Use `compozy cmd-palette list|inspect --workspace <workspace> -o json` to
inspect the projected result. Full authoring examples and validation rules:
[Command Palette Contributions](https://compozy.com/docs/extensions/cmd-palette).

## Generated Manifest

What `build` writes, for reading rather than editing: `[extension]` (`name`, `version`,
`description`, `min_compozy_version`, `requires_env`), `[capabilities] provides`,
`[permissions] requires`, `[subprocess]` (`command`, `args`, `env`, `secret_env`,
`health_check_interval`, `shutdown_timeout`), `[resources.tools.<handler>]` (id, handler, backend
kind `extension_host`, canonical `input_schema`/`output_schema`, risk metadata, optional `command`),
`[resources.cmd_palette]`, `[[resources.hooks]]`, `[[resources.command_groups]]`, and `[[profiles]]`.

Resource-only extensions hand-write only `resources.skills|agents|loops|automation|layouts`. An
automation resource using the removed `memory.consolidated` event fails validation in v0.6.1.
Resource paths resolve inside the extension root; `{{config_dir}}` is that root and
`{{env:NAME}}` reads the daemon process environment. A template or an `env:` reference cannot read
`COMPOZY_VAULT_KEY` or a `COMPOZY_INTERNAL_*` variable. Bind each credential through `secret_env`.
Provenance lists each daemon variable that the manifest reads as `daemon_env:<NAME>`. Hooks, tools, command groups, MCP servers,
dynamic resource publication, and subprocess behavior require a supported code toolchain.

When one extension ships both a Loop and tools, actions in that Loop may call only tools owned by
the same extension without a global external-source grant. The daemon takes the owner from installed resource
metadata, pins it in the Run snapshot, and still applies availability, permission, risk, approval,
schema, and drift checks. Tools owned by another extension remain under normal policy. Do not enable
`tools.policy.external_default` merely to let an extension-owned Loop call its own tools.

Every static resource accepts an optional `profile` placement. Omit it for every profile; name a
profile to publish only when that profile exists and the extension is enabled there. An absent named
profile leaves the placement dormant.

`[[profiles]]` declares `name`, optional `color` plus one of `icon` (any Lucide icon name) or `emoji`, optional
`[profiles.defaults]` (`agent`, `provider`), and optional `[[profiles.credentials]]`
(`provider`, `slot`). Install preview reports create versus bind and credential needs. Installation
creates a missing declaration once without activating it; an existing name binds without seeding;
updates never mutate an existing profile; removal leaves the profile and credential requirements.

Install enables kit resources by default. `compozy --profile <profile> extension enable|disable
<name>` changes only that profile. Required environment variables are names in the manifest; bind
them to Vault references through the extension secrets surface, which never returns values or
references.

## Structured Workflows

Every command supports `-o json`. Report the structured field, never prose.

New extension, first success (three operator actions after the daemon is running):

```
compozy extension init hello --template tool-provider-go -o json   -> directory, template, files
compozy extension dev hello -o json                                 -> dev, workspace_id, generation_hash
compozy tool invoke ext__hello__search --workspace . --input '{"query":"x"}' -o json
```

`dev`, `reload`, `logs`, and `remove` infer the workspace from the working directory. `tool invoke`,
`extension list`, and `extension status` default to global scope: pass `--workspace` to reach a
dev-linked instance's tools, and read dev instances through `GET /api/extensions?workspace=<id>` or
an agent caller whose session binds the workspace — a dev-only instance never appears in
`extension list`.

Pre-install review:

```
compozy extension build <dir> -o json      -> generation_hash, generation_dir, manifest_path
compozy extension validate <gen-dir> -o json -> issues[] (path/line/column/field/severity), consent_areas[]
```

Resource-only development uses the same commands. Start from a handwritten native manifest with at
least one `resources.skills|agents|loops|automation|layouts` path; `build`, `dev`, `reload`, and
`dev --watch` publish changes without executing extension code.

Iterate:

```
compozy extension reload <name> <dir> -o json   -> new generation_hash
compozy extension logs <name> -o json           -> stream_epoch, logs[]
compozy extension status <name> -o json         -> published instance: state, health, consecutive_failures, restart_backoff_ms
```

Resume logs with the paired cursor rules in `references/extensions.md#logs-and-watch`; a sequence
without its `stream_epoch` is not a valid cursor.

Publish and consume:

```
compozy extension publish <gen-dir> --repository <owner/name> --tag <tag> -o json
compozy extension install github:<owner>/<name>@<tag> --allow-unverified --yes -o json
compozy extension commands <name> -o json
compozy extension exec <name> --cmd <path> [projected flags] -o json
```

Agent-native equivalents are `compozy__extensions_{init,build,validate,dev,reload,logs,publish}`.
`compozy__extensions_dev` and `compozy__extensions_reload` never build: call
`compozy__extensions_build` first and pass its `generation_hash`.

Stop and report instead of guessing when `validate` returns any `error` severity, when a permission
is rejected as unknown, when a build reports a command-tree or flag-projection failure, or when a
reload reports `activation_failed` (the last-good generation is still serving).

### Check-in source polling

Declare `heartbeat.source` and register kinds with `extension.HeartbeatSource` in Go or
`extension.heartbeatSource` in TypeScript. Both helpers include `heartbeat_source_kinds`
in describe and initialize results and negotiate `heartbeat/source_poll`.
Each kind declares `kind`, `title`, optional `description`, and `params_schema`.
The catalog prefixes the local kind with the extension name, for example `example/issues`.

Each item requires a unique stable `key` matching `[A-Za-z0-9][A-Za-z0-9._:/#@+-]{0,199}` (ASCII, at most 200 bytes) and a nonempty `title` of at most 200 Unicode characters. `summary` is at most 1 KiB; the daemon shortens longer summaries at a UTF-8 boundary. `attributes` JSON is at most 2 KiB, and `url` is at most 2 KiB of UTF-8. Invalid keys, titles, attributes or URLs fail the poll with `source_output_invalid`. `[agents.heartbeat.sources].max_output_bytes` caps script stdout and the encoded extension result before summary shortening (`source_output_too_large`); `max_state_bytes` bounds opaque state. Item text is redacted and fenced as untrusted input before triage.

The daemon validates `context.sources[].with` against `params_schema` before polling.
The request contains `version: 1`, `source_id`, the local `kind`, `params`, committed `state`,
`limits` (`max_items`, `max_summary_bytes`, `max_state_bytes`), `workspace` (`id`, `root_dir`),
`now`, and `dry_run`. Return `{items: [], state, more: false}`. Items have a stable `key`,
`title`, and optional `summary`, `url`, and `attributes`. Omit `state` to keep the cursor.
Advance it only over returned items; the daemon commits it with the completed check.
Dry runs must not mutate provider state. Return JSON-RPC error data `{code: "rate_limited"}`
for rate limiting. Other process failures become `source_extension_failed`.

Kinds resolve within the selected workspace and profile. User scope uses the profile-global
instance; an extension enabled only in another workspace is unavailable. Discover available
kinds and limits with `compozy agent heartbeat sources <agent> --workspace <workspace> -o json`
or `compozy__agent_heartbeat_sources`.
