---
name: proto
description: Author, set up and debug @protohq/cli prototypes, drafts, flows, existing Storybook stories and the canvas. Use when editing `*.proto.tsx`, `src/drafts/`, `*.flow.ts`, `proto.canvas.tsx` or `proto.config.ts` and its Vite, Storybook or Vitest guards, when running the `proto` CLI or MCP tools, or when `proto check`, `proto dev` or a capture fails. Not for UI edits that touch no prototype, nor for gallery review comments (proto-apply-comments).
---

# proto

`@protohq/cli` is a prototype gallery and review loop for React + Vite apps. A prototype renders
the app's **real, shipped views** with fixture props, one state at a time. People open the gallery,
pin comments to rendered elements, and each comment records the JSX source chain of what they
clicked. Agents fix that source and answer through the CLI or MCP. **People approve; agents never
do.** The point is that the reviewed screen _is_ the code that ships, so there is nothing to
translate from a mockup afterwards.

This skill is the shipped contract and is replaced by `proto init --skills` on upgrade. Put
project rules (which views exist, where fixtures live, which specs to use) in the project's
`AGENTS.md` or `CLAUDE.md`, not in this file.

Local authoring, human review in the gallery and static builds are Free. Local `comments *`,
`screenshot`, `evidence`, the four References agent commands and all local MCP calls require Pro access.
The same applies to `proto audit except`, `proto audit review submit`, `proto audit review run` and `proto rules propose`.
Proto Cloud checks each operation online before it runs. An Editor seat in a Pro
workspace covers unlimited operations. Without a seat, the account has a one-time allowance of 100 free
operations that never resets. Proto validates audit reports locally before the access check.
If Proto Cloud cannot confirm access, Proto stops the operation. Starting `proto mcp` uses no operations.

The Free CLI commands `proto design sync`, `proto audit run`, `proto audit show` and `proto audit review <slug>` work offline.
They use no agent allowance. The local MCP tools for these commands require online access.

Interactive `proto dev`, `proto start`, `proto init` and `proto mcp` startup need a free
account. Sign in with `proto login` using Google, GitHub or an email link. A stored login lets
these commands start when the sign-in check cannot reach Proto Cloud. A truthy `CI` skips only
the Free startup sign-in rule. Use `PROTOHQ_TOKEN` from a seat holder for Pro operations in CI.
Headless Free commands such as `proto check` and `proto build` and the Vite, Storybook and Vitest
integrations need no login or network access.

On the CLI, read allowance notices on stderr, including with `--json`. On MCP, read the last
text item beginning with `[Proto]`. Relay the notice to the person once per stage: first use,
low (20 or fewer left), and used up. On `plan_required` or `seat_required`, stop the paid step,
quote the returned message and follow `next` with its URL: upgrade, ask an owner to upgrade, or
ask an owner for an Editor seat. Continue with Free CLI commands such as `proto check` or
`proto url`, or direct the person to the gallery for human review. If you only have MCP,
stop using Proto tools until access is restored. Every MCP tool call is Pro.
Use `proto whoami --json` to inspect `agentAccess` without spending an operation.

## Mental model

- **Component prototype**: `<view>.proto.tsx` beside the view it composes. It imports the view
  and picks props per state. It contains no markup of its own: any lowercase JSX tag (`<div>`)
  is a `markup` problem. Layout belongs in the view.
- **Draft**: `src/drafts/<slug>/index.proto.tsx`, an exploration that may use free markup. Drafts
  never get the production `Frame`.
- **App map.** Screens groups component prototypes by module (`meta.spec`) and page
  (`meta.route`). Each page shows screens, state links, roles and flows that visit it. Drafts
  appear in Drafts. Configure `routes` to see which app routes have no screen.
- **Stages.** Proto derives the stage from the prototype kind, review state and approval
  fingerprint. Drafts are Exploring, even after approval. A screen starts In review. A human
  approval makes it Approved. A change in the screen's source files after approval makes it
  Changed since approval when Proto can compare the files. A review file that Proto cannot read
  or parse, or whose key differs from its file name, gives `unknown`. Local `proto dev` shows
  screen stages in the app map and screen headers when stage data is available.
- **Flow**: `flows/<id>.flow.ts`, a journey across prototype states and external pages.
- **`meta` is data, never code.** `export const meta = definePrototype({...})` (and
  `export const flow = defineFlow({...})`) is read from the syntax tree and never executed. Only
  string, boolean, array and object literals are allowed: no variables, numbers, spreads,
  template strings or computed values.
- **Base origins.** Proto serves project galleries at `http://127.0.0.1:4400/p/<label>/`.
  `PROTOHQ_PORT` selects Proto's remembered port (default 4400); `/` lists all projects. Prototypes render on a separate project preview
  origin, compiled by the app's own `vite.config.ts` in the `proto-render` mode, one state
  per iframe document. The two talk only through a validated `postMessage` protocol. App CSS
  loads on the render origin only.
- **Canvas and Frame.** `proto.canvas.tsx` exports `Canvas` (providers around every state; it
  receives `theme` and `role`) and an optional `Frame` (production chrome around component
  prototypes that are not `standalone`).
- **Hosted sharing.** Run `proto login`, select a workspace with `proto workspace use <slug>`,
  then publish with `proto share <slug>` (or `--flow <id>` / `--all`). Manage snapshots with
  `share list`, `share invite <slug>` and `share revoke <slug>`. Read `references/hosted.md`
  before cloud operations and `references/errors.md` for generated error and exit codes.

- **Review state.** Each prototype (key = slug) or flow (key = `flow-<id>`) is `in_review` or
  `approved`. Approval records the commit and is a human act. A new comment on an approved
  prototype puts it back in review. Comment ids are `<key>-<n>`.
- **Guards.** The production boundary (`proto()` in `vite.config.ts`) fails the app build when
  prototype-only code reaches it. The network guard fails `proto check`, `proto build` and
  Storybook/Vitest with `protoPresentation()` when a prototype, draft or story reaches a module
  listed in `guards.forbidRuntimeImports`; it cannot see a global `fetch` or an unlisted client.
  Matching rules: `references/setup.md`, section Guards.

## One address, project terminals

`proto dev` starts Proto in the background if needed, prints the project's `/p/<label>/` URL and
home URL, then serves this project until Ctrl-C. Another app uses the same address with a different
label. Ctrl-C stops only this project. The home groups projects by state (running, starting,
stopped); switch projects from the first breadcrumb or the Projects group in search. Colliding
tab titles use `Title · label`; the home is `Projects · Proto`. Unsent comment drafts belong to
their project; old browser drafts are not migrated. The connection overlay clears on reconnect;
a changed project instance reloads the gallery.

For agents: `proto status --json` inspects without starting anything; `proto start --json` and
`proto stop --json` are idempotent and return at once. Stopping Proto leaves project terminals
alive and waiting for the next start. After an unexpected stop, project terminals restart Proto
on the same port. `proto dev --json` writes one stdout JSON line and keeps serving; later
lifecycle messages and warnings go to stderr. `proto forget <label> [<label>...]` removes stopped
checkout entries and frees their preview ports. These commands are CLI-only.

`proto url <slug>` returns a gallery link; `proto url <slug> --bare` discovers the separate
preview address after the project has run once. Neither starts anything. Captures reuse a ready
project (also while Proto is stopped), or temporarily serve it without starting Proto in the
background. Do not calculate preview addresses. To change Proto's port, stop it first, then use
`PROTOHQ_PORT=4500 proto start`; the last port is remembered for later runs.

Startup diagnostics: `~/.config/protohq/daemon/daemon.log`. Codes include `port_in_use`,
`daemon_unavailable`, `daemon_version_mismatch`, `state_unavailable`, `project_busy` and
`project_offline`; read `references/troubleshooting.md` for the corresponding recovery.

## Proto or Storybook

- **Proto**: screens and journeys that people review and approve: states of a real view inside
  the app chrome, flows across states, comments anchored to source, evidence for a spec.
- **Storybook**: the component catalog, args and controls, per-component interaction and a11y
  tests. Proto can host its existing CSF stories for browsing and review; addon panels and
  addon-vitest stay in Storybook. Root guards are explicitly configured per story root.
- **Neither**: a UI change with no prototype to update. Edit the view and run its own checks.

## Hard rules

1. **Never weaken a guard to make something render.** Do not remove `forbidRuntimeImports`
   entries, set `guards.productionBoundary: false`, drop `proto()` or `protoPresentation()`, or
   move a file out of a guarded path. A guard failure means a view reaches data access. Move
   that access to the route and pass props instead.
2. **Prototypes compose views with fixtures.** When a state needs something the view cannot show,
   add a prop to the view. Never copy the view's JSX into the `.proto.tsx`.
3. **Import the view's own module.** Do not import a barrel that also re-exports routes, hooks or
   API clients. It drags the data layer into the graph, and the network guard fails it as
   `network_import` once those modules are listed.
4. **Only people approve or reopen reviews.** Ask the person to approve in the gallery or
   with `proto review approve <key>`. Chat approval and comment resolution do not count.
   To accept changed code, the person reopens the review, then approves it again. Agents never
   approve or reopen reviews or run `review unlock`. Delete comments only when a person asks.
5. **Use supported CLI or MCP commands for review data.** Leave `proto/review/**` and the
   gallery's review API to Proto. Leave gallery review to people. Use the current CLI and
   follow `next` when access is denied. Pinning an older CLI or setting `CI` to bypass the
   paid check is prohibited.

## Working loop

1. Orient: `proto list --json`, `proto flow list --json`, and `proto check --json` for the
   current problems. Add `--app <dir>` in a monorepo.
2. Scaffold: `proto new --in src/<path>/<view>.tsx` (component prototype),
   `proto new <slug> --draft` (draft), or `proto flow new <id>` (flow).
3. Edit, then run `proto check --json` until it exits 0, with an empty `problems` and no `error`.
   Warnings never fail. The compile step, and with it `network_import`, only runs once the
   registry problems are gone.
4. Look at every state you touched: with `proto dev` running, open
   `proto url <slug> --state <id> --bare`, or capture `proto screenshot <slug> --state <id>`
   (`--theme dark`, `--width <px>`), which starts a temporary server when none is running.
5. Run the project's typecheck and the view's own stories or tests: `check` does not type-check.

The work is done when `check` passes and the touched states render as intended. Approval stays
with people.

Invoke the binary the way the project does: `bunx proto`, `npx proto`, or a package script such as
`bun run proto <command> --app app`.

## Audit and agent review

If the project uses `DESIGN.md`, run `proto design sync` after design changes.
Use `proto design sync --check` to check the lock without writing it. Commit `proto/design.lock.json`.

An audit has three layers. See the [CLI reference](references/cli.md#prototype-audits) for flags and JSON.

- Layer 1 runs deterministic checks in Chromium. Presets cover layout, a11y, typography, tokens, motion, runtime and anti-slop.
- Layer 2 is the Pro visual audit. It uses a monthly workspace quota, not the agent allowance. Use `--no-visual` for zero cloud requests.
- Layer 3 is the agent review of the local packet. Only Layer 1 failures and incomplete runs change the `--strict` exit code.

Use `--no-cdp` to skip forced focus, hover and reduced motion probes. The result is partial and Proto keeps the saved record.
Mark private content with `data-proto-redact`. Also mark each canvas, image or text that a script fills from private content. Proto discards a tile when it cannot verify the mask.

1. Run `proto audit run <slug> --json` for a full audit in Chromium.
2. Use `proto audit show <slug>` to read the last complete record.
3. Inspect each finding at its source. Verify repairs at the affected widths, roles, states and themes.
4. To propose an eligible exception, use `proto audit except <id> --reason <text> --prototype <slug>`.
5. Run `proto audit review <slug> --json` to inspect or generate the local packet.
   Use `--prototype <slug>` for the names `run` and `submit`.
6. Inspect every shot and its element map. Compare the shots with the resolved comments and known findings.
7. Write the report in the [CLI reference format](references/cli.md#audit-review). Use only shot and element IDs from this packet.
8. For each `guidance` rule you judge, include its `ruleId` and one verdict of `pass`, `fail` or `unsure`.
9. For `fail` or `unsure`, include the zero-based `shot` index and an `element` ID from that shot.
   Exception: for a rule in `missingEvidence`, a version 2 report returns `unsure` with `"shot": null` and `"element": null`.
10. Submit the report with `proto audit review submit <packet> --file <path>` or the local MCP tool `proto_audit_review_submit`.

Inspect the shots in `highPriorityShots` first. For a rule in `missingEvidence`, a version 2 report can return `unsure` with null targets.
Packet inspection works offline. A missing or stale record causes a full local audit with `visual.skipReason: "offline_review"`.
If redaction discards all tiles, Proto reports `no_safe_captures`. Check the redaction marks and repeat the audit.

Only a person can accept exceptions, set a baseline or confirm or dismiss suggestions.
For a connected review, a person can inspect the provider with `proto agent models <id>`.
The person saves a choice with `proto agent use <id> [--model <value>] [--effort <value>] [--speed <value>]`.
The same value flags on `proto audit review run <slug>` apply to one review only.
`--all-shots` attaches every shot instead of only the high-priority shots.
The agent confirms the values before the prompt. The record shows them in `record.review.by`.
Do not start another agent to review your packet.

## Project rules and Origin

Read `proto rules list` offline before you change a prototype. Only `active` rules in scope apply.
With `audit.owners` in `proto.config.ts`, select **Origin** in **Audit** to inspect kit, shared and local source files.

- For a `container` finding, check the direct parent of the repeated components.
- For a `text-fits` finding, fix the clipped text. No exception or baseline can waive this rule.
- Read the active `guidance` rules in the review packet. They guide the review and produce no automatic findings.
- A `decision` rule asks the Pro visual evaluator one `noul`, `choice` or `score` question. A flag creates a suggestion.

For a repeated correction, use `proto rules propose --file <path> [--from <comment-id>]` with a [JSON proposal](references/cli.md#project-rules).
A Pro proposal runs a dry-run on new redacted captures and records the `impact`.
The local MCP tools are `proto_rules_list` and `proto_rules_propose`. `proto_rules_propose` also takes an inline `proposal` object.
Only a person can approve, reject or retire rules in **Rules**.
A reviewer can also create an active decision rule there with **New decision rule**, or from a confirmed visual suggestion.
The **Built-in audit presets** panel shows the effective Layer 1 presets. Change them in `proto.config.ts`.
In `proto check`, `rule_invalid` fails the check. The `rule_target_missing` warning identifies a missing source file.

After `proto share`, inspect `audit` in the JSON result for failed assets and console errors from thumbnail renders.
Findings do not block publication. A null summary means that no thumbnails rendered.

## Review rounds

Use `proto-apply-comments` to verify and answer feedback. End a batch of verified fixes with
`proto comments round create --delivery <json> --json` and send the returned link first.
Use [the round contract](references/cli.md#review-changes) for exact IDs, optional evidence,
related screens and recovery. Use the same share and successful publication receipt on Cloud.
Questions stay open. People own checks and approval.

## Drafts

Name the extracted view and its component prototype after the draft slug to keep the review key.
Remove the draft in the same commit. Keep the state ids that still describe the screen.
See [Drafts](references/authoring.md#drafts) for the steps and the effect on approval.

## References

Use References to review visual candidates in the local gallery. A board contains numbered
rounds for one subject. The gallery is Free. The four agent commands require Pro agent access.

- Use `proto refs push <manifest>` to publish a round.
- Use `proto refs answers <board>[/<round>]` to read the person's answers.
- Use `proto refs list` to search the project's library.
- Use `proto refs show <reference-or-board>` to read provenance and history.

**Never answer for the person.** Ask the person to record answers in the gallery. Use the
supported CLI or MCP commands. Never edit board JSON or call the References API directly.

Read the [References guide](references/references.md) before you curate or publish a round.

## Skill files

Read only the one you need:

- `references/authoring.md`: before writing or editing a prototype, draft, flow or canvas
  (meta fields, states, fixtures, URL state, flow nodes and edges).
- `references/setup.md`: when installing proto, editing `proto.config.ts`, or wiring Vite,
  Storybook or Vitest (config keys and defaults, guards, the render origin, skills install).
- `references/cli.md`: when you need a command's flags, JSON output, exit codes, error codes or
  the MCP tools.
- [`references/shortcuts.md`](references/shortcuts.md) for command IDs, default keys and the
  procedure to edit the keymap.
- `references/troubleshooting.md`: when `check`, `build`, `dev`, Storybook or a capture fails,
  or the gallery renders something unexpected.

For gallery review comments (a comment id like `login-form-7`), use the `proto-apply-comments`
skill.

## Existing Storybook stories

Add `stories.roots` to `proto.config.ts`: each root requires `id`, `stories` globs, `preview`
and `vite`; optional `dir` defaults to `.`, `title` to id, `themeGlobal` to `theme`, `static`
and `guards.forbidRuntimeImports` to empty. Paths are relative to `dir`. The root Vite config
installs React, CSS and aliases without `proto()`; `.storybook/main.ts` is never executed.
In each root, install matching versions of `storybook` and `@storybook/react-vite` from the
10.6.x or 11.x line. Never rewrite CSF.
Each story root gets a separate reserved origin that stays with the project, independent of
root ordering. Discover running addresses with `proto status --json`. Stories use their preview, not `proto.canvas.tsx`.
`sb.mock` is inert (`story_mock_unsupported`); do not claim module mocking works.

- `proto stories list --root <id> --filter '<story-id-glob>' --json` returns roots and files.
  No config returns empty arrays (human: `No stories configured.`), exit 0.
- `proto stories run --root <id> --filter '<glob>' --theme dark --json` runs selected roots only.
  Options: `--concurrency` (6), `--timeout` ms (30000, clamped 1000–120000).
  The timeout counts the story's own stages; story-server compile time pauses it (up to
  120000 ms extra), so a cold cache is not a story failure. `play` waits are not extended.
  JSON: `summary` and `stories` rows (`id`, `root`, `stage`, `status`, `hasPlay`, `durationMs`,
  `error`). Registry problems do not prevent selected stories running, but exit 1.
  Exit 0 all pass, 1 failure/empty filter, 3 missing Playwright. A ready project is reused through its
  lock and verified server instance; interrupt closes only owned resources without a partial report.
- `proto stories url <id>` links `/p/<label>/?c=<component>&story=<id>`.
- MCP: `proto_stories_list`, `proto_stories_run` (requires root or filter), `proto_stories_url`.
- `check` validates story config/index only. Guards run in the story server/runner, without
  inheriting the app prototype guard. Local builds include lazy story roots under
  `__stories/<root>/`, including local `story--` review snapshots when requested; story problems
  and missing/unsupported peers fail them. MSW needs a base-aware worker URL and scope confined
  to that root (see the package README). Remote builds omit stories with `stories_not_built`;
  story problems/missing peers do not fail remote builds.
  Reference `static` mounts and `publicDir` assets base-relative (e.g. via `import.meta.env.BASE_URL`) so they work in local static builds.
- Component comments use `story--<slug>`; `comments add` requires `--state <story-id>` from that
  component plus `--note` and `--selector`. Remote review does not accept story keys.

Errors: `invalid_input` exit 2 (unknown root, missing/invalid state); `story_not_found` exit 1;
`project_offline` exit 1 (the project stopped during capture); `storybook_missing` / `storybook_unsupported`
exit 3 (install supported peers); `playwright_missing` exit 3 (install Chromium).
