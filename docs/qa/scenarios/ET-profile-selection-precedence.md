---
id: ET-profile-selection-precedence
area: ET
title: Resolve profiles with stable precedence and immutable session binding
persona: Ada
journey: J-operate-profiles
expected: A command resolves --profile before COMPOZY_PROFILE, the one remembered selection shared by every workspace, and default; archived remembered choices fall back with a note, sessions retain their creation profile, sessions created by an agent session bind the caller's profile, and daemon, doctor, and update ignore selection.
entry_points: root --profile; COMPOZY_PROFILE; compozy profile current|use|list; compozy session create|list; compozy daemon|doctor|update; compozy__profile_list|current; compozy__session_create|session_spawn|subagent_delegate
qa_status: pass
bug_ids: BUG-20261002-session-jsonl-profile-resolution; BUG-20261002-profile-archive-fallback-provenance
fix_status: fixed
retest_status: pass
fix_commits: 42db6579f
evidence: docs/qa/evidence/2026-10-02-untested/profile-empty-jsonl.json; docs/qa/evidence/2026-10-02-untested/profile-populated-jsonl.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-profile-cli-lifecycle
---

Flagged by Profiles task 04. The final QA tasks own the real-user walk, evidence, and verdict.

Walk:

1. Upgrade a home that remembers different per-workspace choices: confirm the Global choice is seeded
   from the most recent one, and that a command inside a workspace with its own old choice reports the
   Global choice without a warning. Run `compozy profile use <name>` and confirm every
   workspace and the outside-workspace lens now report that choice; then override
   it with `COMPOZY_PROFILE` and root `--profile` and verify source and workspace. Confirm that
   `PUT /api/profiles/selection` with `scope: "workspace"` answers `400`.
2. Archive the remembered profile and verify fallback to `default` with
   `archived_remembered_fallback`; explicit selection of the archived profile must fail.
3. Start sessions under two profiles from separate terminals, change remembered selection, and prove
   each session remains bound to its creation profile through CLI/API/native reads.
4. From an agent session bound to a non-default profile, create children with
   `compozy__session_create`, `compozy__session_spawn`, `compozy__subagent_delegate`, and an in-session
   `compozy session create`; confirm every child binds the caller's profile and appears in that
   profile's Web session list.
5. Produce an empty JSONL listing and retain the `profile_resolution` frame.
6. Set an invalid profile environment value and prove `daemon`, `doctor`, and `update` behave exactly
   as they do without profile selection.

Expected evidence: paired terminal transcripts, selection rows, session status payloads, native-tool
results, JSONL frames, and machine-command exit/output parity.

2026-10-02: Workspace selection changes preserve both sessions' original owners through native reads.
The empty and populated session JSONL catalogs omit the promised profile-resolution frame; filed
BUG-20261002-session-jsonl-profile-resolution. Archive fallback and machine-command parity remain
pending after this session ended for repair.

2026-10-02 completed replay: Profile selection, archived fallback, immutable session owners, empty/populated JSONL, and machine-command parity passed through real CLI/HTTP/UDS/native surfaces. Fix 42db6579f; affected local gate passed. See the current dated report for exact receipts and limitations.

qa-impact: 2026-10-18 issue #792. The remembered selection is one global slot (legacy per-workspace
slots resolve in the CLI with a deprecation warning until v0.5.0), and agent-created sessions bind the
caller's profile. Steps 1 and 4 changed;
re-walk them.

qa-impact: 2026-12-25 the per-workspace choice that expired in v0.5.0 no longer resolves in the CLI, and
the API refuses `scope: "workspace"`. Step 1 changed; re-walk it.

QA impact 2026-12-09 (profile-runtime): the remembered profile is also the daemon's config layer for
effective runtime reads. With `compozy profile use pv1`, `compozy agent info <agent> -o json` and
`compozy agent list -o json` must report the model/provider `compozy config get --scope profile`
returns for `pv1`, without a daemon restart; `--profile pv2` keeps selecting the resource catalog
and must not swap the runtime layer; `--workspace` keeps the workspace and workspace-profile layers
above the remembered one; `default` adds no layer. Automated coverage lives in
`internal/settings/config_apply_state_test.go`, `internal/api/core/agent_handlers_test.go`,
`internal/api/core/agent_conversions_test.go`, and `internal/cli/config_display_test.go`. The live
walk of this addition remains owned by the next QA cycle.

QA continuation 2026-12-10, SHA 3760cb6748f0685d624aa16d0accabe24ebd4c8e: operator CLI observed remembered-profile runtime switching, matching config reads, default, workspace override, and distinct config hashes. Catalog isolation, workspace-profile precedence, and internal profile-lookup failure recovery remain unverified; this partial continuation does not replace the historical scenario verdict. See `docs/qa/reports/2026-12-10-profile-runtime-2231-operator-tcp.md`.

QA continuation 2026-12-10, exact SHA 3760cb6748f0685d624aa16d0accabe24ebd4c8e: CLI and loopback HTTP agreed on runtime models for remembered pv1, pv2, and default; workspace override and rejection of a missing profile were observed. The CI lookup-error recovery test passed on this SHA. Distinct profile catalog, workspace-profile precedence, nonempty global runtime without a remembered selection, and live fault recovery remain unverified. The partial result does not replace the historical scenario verdict. See `docs/qa/reports/2026-12-10-profile-runtime-2231-exact.md`.

QA impact 2026-12-11 (profile-runtime redaction): a remembered profile may set `[redact].enabled`.
The daemon now freezes process redaction from the effective boot config (global base plus the
remembered profile layer), so runtime logs and persisted event summaries follow the profile value,
including across restarts. Automated coverage lives in
`internal/daemon/boot_runtime_foundation_test.go` and `internal/logger/logger_test.go`; the live
walk of this addition remains owned by the next QA cycle.

QA impact 2026-12-11 (profile-runtime skills isolation): the remembered profile may also set
`skills.disabled_skills`. The shared skills registry keeps the profile-free global base, and a
profile's disabled list applies only to scopes resolved under that profile, so a workspace or
session bound to another profile keeps its skills enabled. Profile-only skill reads load the
selected profile's skills settings, while live registry updates use the captured profile-free
generation instead of rereading the global file. The live apply gate compares that captured base
against the policy the registry actually installed, so a global-only change to
`skills.disabled_skills` is applied even when the profile-aware snapshots hide it. Automated
coverage lives in `internal/daemon/boot_finalize_test.go`, `internal/api/core/skills_scope_test.go`,
and `internal/daemon/settings_runtime_applier_test.go`; the live walk of this addition remains owned
by the next QA cycle.

QA impact 2026-12-11 (profile-runtime canceled config load): a request that owns its lifetime
reads configuration through the context-aware loader, which observes the caller's context before
every layer read. A canceled request stops at the next layer boundary, including before the
workspace-profile overlay, so it performs no further file read and a malformed overlay cannot
replace the cancellation with a parse error. The returned error names the canceled stage while
`errors.Is(err, context.Canceled)` still holds, and the transport keeps its client-closed
classification. This is an internal read-path contract with no observable CLI, HTTP or UDS
payload change, so the walk of this addition is covered by automated coverage in
`internal/config/config_load_test.go`; the live walk remains owned by the next QA cycle.

QA impact 2026-12-14 (profile-runtime interrupted rename): a daemon interrupted between the
database update and the filesystem move of a profile rename leaves the remembered profile
reserved by an unfinished lifecycle operation. The daemon must still boot and still apply the
remembered profile's config layer: the boot settles the interrupted operation before the layer
read, because the layer lives in the profile's directory and an interrupted rename keeps it
under the previous directory name. The reservation gate for new work is unchanged — a reserved
profile still cannot own new sessions or agents — and a profile that is genuinely unresolvable
still fails the boot instead of falling back to the global layer. Automated coverage lives in
`internal/profile/remembered_profile_test.go` and `internal/daemon/boot_profile_layer_test.go`;
the live walk of this addition remains owned by the next QA cycle.

QA impact 2026-12-15 (profile-runtime rename name lock): a rename moves the profile directory
that carries the profile's config layer. The remembered profile's name and that directory now move
together: the name lookup takes the read side of a read-write lock and a rename takes the write
side across the database update and the filesystem move. A concurrent config read that lands in
the window between those two moments must not keep the empty view it sees, because that view is
indistinguishable from a profile that declares nothing — the read would keep serving the global
settings after the rename completed. A load whose profile layer directory is absent is therefore
never cached and never served from the cache. Automated coverage lives in
`internal/profile/rename_name_lock_test.go` and `internal/config/profile_layer_cache_test.go`; the
live walk of this addition remains owned by the next QA cycle.

QA impact 2026-12-15 (profile-runtime skills scope): the shared skills registry outlives one
profile — every workspace and session reads from it. Its creation is therefore gated on the
profile-free base, never on the remembered profile's layer. A remembered profile that sets
`[skills] enabled = false` must not leave the installation without a registry: the live updates
that follow a profile switch cannot rebuild a registry that was never created, so the skills of
every other profile would stay lost. The profile's own choice now reaches only the scopes
resolved under that profile, and a scope without a configuration layer inherits the shared base.
Automated coverage lives in `internal/daemon/boot_skills_profile_scope_test.go`; the live walk of
this addition remains owned by the next QA cycle.

QA impact 2026-12-15 (profile-runtime skills scope, agent projection): a profile that sets
`[skills] enabled = false` must not receive the bundled runtime skill in its agent prompt. The
bundled runtime skill is reserved by design — the canonical bundled definition wins over any
authored copy of the same name — but that reservation is not a way around an explicit skills-off.
The switch now lands last on the agent projection and on the slash-command candidate projection,
exactly as it already did on the workspace projection. Walk: open a session under a profile whose
layer sets `[skills] enabled = false` and confirm the agent prompt carries no available-skills
entry for the bundled runtime skill and that the skill is not invocable as a slash command;
confirm a session under a profile that never declared the switch still carries it. Automated
coverage lives in `internal/skills/registry_profile_scope_test.go` and
`internal/daemon/boot_skills_profile_scope_test.go`; the live walk of this addition remains owned
by the next QA cycle.
