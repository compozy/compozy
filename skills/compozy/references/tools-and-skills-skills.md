# Tools And Skills: Skills

Read `references/tools-and-skills.md` first. It has the safety rules and the list of families.

## Skill Loading

`compozy__skill_view` returns the complete verified document once in the canonical result's
`structured.content`, with a short display summary. The document stays inline
under the default 256 KiB result budget, without heuristic display redaction altering it. Use `outline`
and `section` to read a long reference in parts. Hosted MCP preserves its standard JSON text and `structuredContent` projections.

Scan roots allow groups at any depth (300 `SKILL.md` max); frontmatter `name` stays identity. Scaffold
with `compozy skill create <name> --group <path>`. Managed sessions resolve skill search/view through
the harness and never fall back to the operator CLI or direct file reads.

Repeated `<current-available-skills>` or `<compozy-situation-context>` sections may be `unchanged`.
Reuse the latest full section for that ACP session and workspace; live surfaces remain authoritative.
Situation timestamps are UTC; the `clock` section carries the user's `timezone`, `utc_offset`, and
local `now` every turn. Show times to the user in that zone.

`metadata.compozy.when` offers a skill only when every gate family passes. `platforms` and
`environments` match any value; `requires_tools` and `requires_capabilities` require all values.
Platform means canonical Go OS, tools come from the callable session projection, and capabilities
come from the effective authored agent. Environment gates fail closed because the daemon
provides no environment context.

Inactive skills stay manageable and readable with structured reasons but are absent from catalogs.
Keep administrative `enabled` separate from runtime `activation.active`.
Tool-gated skills re-evaluate on the next projection without a daemon restart.

## Session tool grants

An operator's admitted slash command on an extension skill can grant the receiving session access
to tools declared in the skill's `allowed-tools`. Only tools published by the providing extension
qualify. The grant applies at the agent allow-list. Session ceilings, deny lists, tool placement,
source policy, and approvals apply independently. Agent skill loads leave grants unchanged.

`compozy__session_describe` returns active `tool_grants`. Operators can list active and revoked
grants with `compozy__session_tool_grant_list` or `compozy session tool-grant list <session-id>`.
Revoke one with `compozy__session_tool_grant_revoke` using `session_id` and `grant_id`, or use
`compozy session tool-grant revoke <session-id> <grant-id>`. The next tool resolution uses the
updated grants. Replaying the original admission receipt preserves the revoke.

Extension children receive delegated consent with `grant_own_tools: true` when the invoking session
holds an active grant from the same extension. Each child grant is revoked independently.

## Skill Sources And Exposure

The watcher checks skill and agent metadata on `skills.poll_interval` (default `3s`) and reuses
unchanged directory discovery. Workspace/profile roots are derived from configuration without
resolving every skill. Daemon workspace snapshots have a one-second maximum discovery age;
successful watcher refreshes invalidate them immediately.

A load and a slash invocation scan the skill body, and a critical finding blocks the skill. The
finding shows the matched text, and a load finding also shows its line in `SKILL.md`. In a local
skill, a rule that forbids an action before it names it ("Never print secrets", "Do not run
`rm -rf`") is not a finding. A list of actions below a heading such as "Never:" is still a finding,
so put the prohibition in each item. Marketplace skills, extension skills and skill proposals get no
exception: describe the forbidden action in other words.

Scan roots beyond CompozyOS's own come from `skills.sources` (folder conventions) and
`skills.custom_sources` (exact directories), resolved live through four config overlays.
`compozy__config_set` and `compozy__config_unset` write both keys at user and workspace scope and
refuse agent and profile scope with `config_scope_not_allowed`. Before reasoning about which roots
are active or proposing a source change, read the Skill sources section of `references/configuration.md`.

Inspect with `compozy skill sources -o json` or `GET /api/settings/skills`. Per root read `exists`,
`readable`, `scanned_count` (candidates found), `skill_count` (winners contributed), `truncated`,
`skipped_links`, `collisions`, and per-root `native_readers`. A root with `readable: false` omits its
counts, and an omitted count means unknown — report it as unknown. Skill catalogs, sources, and
settings answer for exactly one profile — the session's own — and no all-profiles skill view exists.

Expose links a user-owned or workspace-owned skill into an enabled preset root. Operators use
`compozy skill expose|unexpose <name> --to <targets>` and `compozy skill create <name> --expose
<targets>`; there is no native expose tool, so a managed session uses `POST
/api/skills/{name}/expose|unexpose` over HTTP or UDS under the same authorization gate as skill
enable/disable. Profile- and workspace-profile-owned skills refuse with `profile_skill_not_exposable`
before any filesystem write, and custom sources are never valid targets. Every failure is one
`expose_failed` envelope carrying per-target `results[]`; a multi-target expose rolls completed
targets back. CompozyOS never copies skill content and never removes a link it does not own.
Links of a deleted skill stay until `unexpose`, which still accepts the name of that skill.

Skills whose winning copy already lives in a root the session's own provider reads natively are
omitted from that session's injected catalog only — `claude` reads the `claude` origin. No provider
reads the `agents` origin directly. Claude also omits a winning skill when its exact `SKILL.md` file is exposed under the same name in a native skill root (for example a symlink from `.claude/skills` to `.agents/skills`). Missing exposures and different homonyms remain injected; exposure changes are checked each turn. All skills remain in the command catalog, in every list, and in explicit reads.

The bundled runtime skill named `compozy` is reserved. Same-named external definitions may keep a
source-qualified command such as `/agents:compozy`, but that command resolves the daemon's current
bundled body and resources. External copies never replace this control-plane contract.

## Session Command Catalog

Read the command catalog for the exact session before referring an operator to a slash command:

    compozy session commands <session-id> -o json

The HTTP/UDS equivalent is `GET /api/workspaces/{workspace_id}/sessions/{session_id}/commands`.
Inside a bound session, resolve canonical `compozy__command_list` and pass `session_id`. The catalog
contains daemon controls, ACP-advertised commands, and only the enabled, active skills effective for
that session. `/run` is reserved and absent.

Daemon and ACP controls are standalone prompts. An operator prompt beginning with an available
agent-lane token (`/<name> [args]`, preserving advertised case and qualification) is delivered to ACP without context augmentation, resume replay,
or the startup prefix. Those sections remain pending for the next ordinary prompt. Advertisements belong to the current
agent process and are cleared when it is replaced. Before that process advertises a command, its
slash-shaped text follows ordinary prompt delivery. Input hooks still
apply; a rewrite that removes or changes the leading command token follows normal prompt delivery.
Command arguments stay literal, including slash-shaped skill tokens. Agent-authored prompts and
commands mentioned in the middle of prose keep ordinary prompt delivery.
Skill tokens can appear after any whitespace boundary,
including in the middle of a prompt; repeated references to one exact skill activate it once. Bare
tokens name the effective bundled, marketplace, user, profile, additional, workspace,
workspace-profile, or agent-local winner. The active profile and workspace-profile layers follow the
selection rules in `references/profiles.md`. Extension skills use `/extension-id:skill`; Marketplace
skills use `/registry-id:skill`; a skill shadowed by a same-named winner stays invocable as
`/origin:skill`, with a deterministic `origin-<hash>` prefix when two roots share one origin.

Slash activation belongs to authenticated operator prompt ingress. Agent-authored prompts and
`compozy__session_prompt` keep slash-shaped text literal. When a catalog row identifies a skill, pass
its opaque `id` as `command_id` to the session-bound `compozy__skill_view`; this reads the exact source
without exposing or reconstructing a filesystem path. The result keeps `skill.source` as the same
source string a name read returns and adds `skill.command_source{kind, id, key, scope, origin}` with
the exact command source identity. If that source is no longer effective, treat the unavailable
result as terminal and read the catalog again.

An invoked skill body above 24,000 bytes, or one that no longer fits the 64,000-byte turn budget,
is not inlined. Its `<skill>` entry carries `<deferred-instructions command_id="..." bytes="...">`
instead; call `compozy__skill_view` with that exact `command_id` and no `file` before acting, then
follow the returned body as if it were inlined. Oversized skills never fail prompt dispatch.

## Bundled Skill Resources

The bundled `compozy` skill ships `SKILL.md` plus flat `references/*.md` resources.

Bundled `spec-cycle` globally publishes exactly `cy-create-spec`, `cy-spec-page` and `git-rebase` to managed sessions. It provides the always-on `orchestrator` and on-demand `spec_conductor`, `code_implementer`, and `reviewer` agents, with no Loops. Its tools are `ext__spec_cycle__attach` and `ext__spec_cycle__panel_read`, which feed the read-only Spec Cycle session panel (`references/session-panels.md`), and `ext__spec_cycle__render_overview`. That tool takes `spec_dir` (absolute) and optional `summary_reviewed`. It checks `_overview.md` against the spec files, adds facts from those files, and writes one self-contained `_overview.html` for a person to read before approval. It reports every problem with its line number and writes nothing on a problem. When spec files changed after the summary text, it names them; pass `summary_reviewed: true` after a review that needs no text change. `cy-create-spec` makes this page with `cy-spec-page` before it asks for approval. Agents carry their own delivery procedure and require no skill; after the operator approves a spec, `cy-create-spec` offers to start `spec_conductor` and never starts it without an explicit yes. Operators inspect skills with `compozy skill list|view`; managed sessions use native skill tools. Workspace definitions shadow only locally.

## Skill Provenance And Shadows

Full skill list/search results (`result_view: "full"`) and skill detail payloads include resolver provenance. `provenance.precedence_tier` names the winning tier — `bundled`, `marketplace`, `user`, `profile`, `additional`, `workspace`, `workspace_profile`, or `agent_local` — and installed-from metadata identifies extension ownership when present. The separate `origin` field names the source root's convention or custom slug and is empty for CompozyOS-native skills; `compozy__skill_list`, `compozy__skill_search`, and `compozy__skill_view` all carry it, and `compozy__skill_view` adds reconciled `exposures[]{target, path, status}` with status `healthy`, `missing`, `broken`, or `foreign_conflict`. Tier and origin are independent: never infer one from the other.

Except for the reserved `compozy` runtime skill, multiple declarations use normal precedence and
record losing declarations as shadows. Use these surfaces before assuming which skill body is active:

    compozy skill where <name> --workspace <ref> --for-agent <agent>
    GET /api/skills/{name}/shadows?workspace=<ref>&for_agent=<agent>

The response shape is `SkillShadowsRecord` / `SkillShadowsResponse`: `winner` is the effective declaration, and each entry in `shadows` carries `path`, `tier`, `resolved_to_winner`, and `detected_at`. The winning entry is marked `resolved_to_winner: true`; lower-precedence declarations remain visible with `false`.

Do not diagnose skill drift from filesystem paths alone. Use the resolver view so workspace, agent-local, built-in, marketplace, extension, and additional-path precedence are all considered.

Marketplace install can write files and still fail discovery verification when the effective skill is
disabled, shadowed by a higher-precedence declaration, missing marketplace provenance, or reporting a
different slug. Treat a marketplace unavailable or not-discoverable install result as terminal until
local state changes. Use `compozy skill where <name>`, inspect the winning source and path, then enable
the installed skill, remove or rename the shadowing declaration, or remove the broken install
directory before retrying.

A successful marketplace install or update may carry `cleanup_diagnostics` after its filesystem commit.
Treat each `operation` as a cleanup warning, not as rollback or permission to retry the mutation. JSON
keeps the structured array; human and TOON output list the operations. Inspect the named cleanup step
and local staging state before performing manual cleanup.
