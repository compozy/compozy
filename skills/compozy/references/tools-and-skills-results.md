# Tools And Skills: Results, Approval Tokens And Errors

Read `references/tools-and-skills.md` first. It has the safety rules and the list of families.

## Operator Profile Scope

For operator tool and toolset commands, use `--profile <name>` with `--workspace <id>` to select
both boundaries. HTTP/UDS tool and toolset routes accept the `profile` query selector; they require
one profile and reject `all_profiles=true`. An approval token belongs to its minting profile as well
as its tool, session, workspace, agent, and input. Keep that scope unchanged when invoking it.

In the shell of a managed session, do not run `tool approve`, and do not approve your own request with
`approvals resolve`, `session approve` or `session clarify answer`: the daemon refuses with
`approval_self_denied` or `session_approve_outside_lineage`. Call the tool itself, and CompozyOS asks the
operator. Below `approve-all`, change a remembered decision with `compozy__tool_approvals_set` or
`compozy__tool_approvals_revoke`, not with `compozy tool approvals`.

For an operator, prefer `tool approve --input <json>` with the same input the call will use. Approval issuance binds
native workspace names, paths, and inherited operator workspace selection to the same canonical
input as dispatch. The returned `input_digest` describes that bound input. If supplying both input
and `--input-digest`, the supplied digest must match the submitted JSON before binding. Digest-only
approval requires the digest of the already-bound input. Approval digests exclude `result_view`:
compute a supplied digest on the input without the selector, or pass `--input` and let the daemon
compute it. A pre-call hook that changes the final
input still requires a matching approval; tokens remain single-use.

## Tool Presentation Metadata

Descriptor presentation is optional and workspace-scoped. Extension manifests use
`friendly_verb` and `preview` under `[resources.tools.<name>]`; MCP tool `_meta` uses
`compozy/friendly_verb` and `compozy/preview`. CompozyOS resolves the active descriptor through the current
workspace's registry projection.

`friendly_verb` is one line and at most 80 runes. `preview` accepts only `auto`, `none`, `command`,
`path`, `delegate`, `query`, or `arg:<field>`; an argument strategy must select a non-sensitive
scalar field. The daemon selects and redacts the preview before presenting tool activity.

MCP declarations embedded in installed Marketplace/ClawHub skills are disabled. Do not write the
retired `skills.allowed_marketplace_mcp` key. Installed skill content/provenance and manual or
extension-provided MCP servers retain their existing behavior.

## Session-Scoped Tools

Session-scoped native tools (`compozy__monitor_create`, `compozy__monitor_list`, `compozy__monitor_cancel`, `compozy__notify`, and `compozy__agent_memory_*`) resolve the caller session from dispatch scope, never from input. Without one, `tool_info`/`tool_list` report `unavailable` with reason `session_required` and `callable: false`, and invocation retains `tool_invalid_input` / `schema_invalid` in v0.8.7 with `operator_cause: session_id is required`; in v0.8.8 the public error changes to `tool_denied` / `session_required`. Pass `--session <id>` or call from a session; do not add a `session_id` input field.

## Hosted Tool Descriptions

Hosted MCP descriptions include the authored instructions and canonical ID. Discovery tags, search
hints and toolset membership remain available through tool descriptors and provider search metadata,
without repeating them in every loaded tool description. Provider-visible server names are unchanged.

## What compact keeps

A compact result keeps what a caller needs to act:

- identity (`id`, names, the workspace or parent it belongs to);
- state, and anything the caller must not miss: pending interactions, failures, stop reasons, limits
  reached, truncation and pagination cursors;
- the fields a follow-up call takes as input.

The full result adds large content the caller already holds or can fetch on demand: permission
policies, option catalogs, supervision and diagnostic internals, embedded definitions.

Every field in a compact result is in the full result at the same path with the same value.

`compozy__tool_list` compact rows keep descriptor `id`, `risk` and `has_result_views`,
availability, callable/approval decisions and reason codes; page fields stay unchanged.
List rows have no description in either view. `compozy__tool_search` compact rows keep
`description` and the two `output_views` digests instead of `has_result_views`.
Pass `result_view: "full"` for the complete discovery records. `compozy__tool_info`
stays whole and exposes both view schemas and digests.

## Errors

| Condition                                             | Code                 | Reason                            | Dispatch message                                                                       |
| ----------------------------------------------------- | -------------------- | --------------------------------- | -------------------------------------------------------------------------------------- |
| Unknown `result_view` value                           | `tool_invalid_input` | `schema_invalid`                  | `tool "compozy__session_status" input "result_view" must be one of "compact", "full"`  |
| `result_view` is not a string                         | `tool_invalid_input` | `schema_invalid`                  | `tool "compozy__session_status" input "result_view" must be one of "compact", "full"`  |
| `result_view` sent to a single-result tool            | `tool_invalid_input` | `schema_invalid`                  | `tool "compozy__skill_view" returns a single result and does not accept "result_view"` |
| Loop node `result_view` is a template                 | lint                 | `result_view_not_literal`         | `node "inspect" params.result_view must be a literal "compact" or "full"`              |
| Loop reference reads a field outside the compact view | lint                 | `result_view_field_requires_full` | `result_view_field_requires_full`, naming the source node and path                     |
| A hook changed `result_view` on a Loop node's call    | `tool_denied`        | `result_view_pinned`              | `tool "compozy__session_status" result view is pinned to "full" by the caller`         |

Tools that report input errors as `invalid_request` keep that code for the first three rows. In every
case the tool does not run. The first three rows apply to native tools only: an extension or MCP tool
that has its own input named `result_view` is not inspected and behaves as before.

A path that neither view accepts keeps the existing Loop error `unresolvable_path`.

CLI and HTTP/UDS errors retain the code and reason but redact the dispatch message to
`invalid tool request` for input errors or `tool invocation denied` for denials. The table
shows dispatch diagnostics, not a guaranteed verbatim CLI message.

## Approvals

`result_view` does not change which approval applies. An approval you remembered for a call matches
the same call with `result_view: "full"` or `"compact"`, and approvals remembered before the upgrade
keep matching. The approval prompt shows the input as sent, including the selector. If you mint a
one-shot approval token from an input digest instead of an input, compute the digest on the input
without `result_view`.

Managed-session MCP advertises no `outputSchema` for native tools. Input schemas retain
`result_view` where supported; results keep `structuredContent` plus serialized JSON text.
Read both contracts through `compozy__tool_info`, CLI tool info, or HTTP/UDS descriptors (`output_views`).
`compozy mcp serve` uses a separate `compozy_host__*` Host API projection without views or output schemas.
Hooks see `has_result_views` on pre-call, post-call and post-error tool references;
post-call adds `result_view`. A pre-call `tool_input` patch selects the returned view
for the agent too. Leave calls with `pinned_result_view` unchanged; select the view
in the Loop node instead.
