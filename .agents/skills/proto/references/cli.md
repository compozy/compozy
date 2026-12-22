# CLI, JSON, exit codes and MCP

Contents: invocation · commands · JSON shapes · exit and error codes · MCP.

## Invocation

```sh
proto <command> [positionals] [options] [--json] [--app <dir>] [--verbose]
```

- `--json` prints exactly one JSON value on stdout, which is the contract. Human output is for
  people and may change. Exception: `proto mcp --json` startup failures write the JSON error
  envelope to stderr and leave stdout empty, because stdout belongs to JSON-RPC.
- App selection: `--app <dir>` (relative to the working directory, or `apps/<dir>`). Without it,
  the CLI walks up to the nearest `proto.config.ts`, then tries a single `apps/*/proto.config.ts`.
  Several candidates fail with `app_required`.
- Unknown flags, missing flag values and extra positionals exit 2.
- `proto --help`, `proto -h` and `proto help` list the commands. Add `--help` or `-h` after a
  command, or run `proto help dev` for the usage, arguments, flags, and defaults of a command.
  With `--json`, command help returns `{ command, summary, usage, arguments, options }`.
  Top-level `proto --help --json` returns `{ commands, plans }`. `commands` stays a `string[]`
  of command names. `plans` maps each local command name to `"free"` or `"pro"`. Cloud
  commands appear in `commands` and use their own service rules.
- `proto version` and `proto --version` print the installed version. Add `--json` for `{ version }`.
- Paths in output are usually relative to the app root. `proto build` returns the absolute
  `dist-proto` path. `proto refs list` and `proto refs show` return absolute paths in `image`.
- `--remote` works only on the comment and review commands and on `url`. Every other command
  exits 2 with `This command does not support --remote`.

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

The published CLI uses the production login at `https://api.protohq.design` for agent checks
and allowance status, regardless of `PROTOHQ_API_URL`. The sign-in probe sends the CLI
version, platform and architecture, device kind, and hostname in `User-Agent`.

The probe checks account identity without an `X-Proto-Workspace` header. A rejected environment
token must be unset or replaced; `proto login` does not override `PROTOHQ_TOKEN`. If the stored
credentials file is corrupt, its error names the path and `proto login` replaces it after approval.

## Commands

Local CLI commands below are Free except `comments *`, `screenshot`,
`evidence`, the four References agent commands and the `mcp` entry, which help labels `(Pro)`.
Use `--remote --share <slug>` for hosted comments under the share's access rules.
All MCP tool calls count as Pro operations, including those with Free CLI equivalents.

Read and check:

| Command                                                                | Result                                               |
| ---------------------------------------------------------------------- | ---------------------------------------------------- |
| `proto list [--spec <id>] [--kind draft\|component] [--stage <stage>]` | `{ prototypes, flows, pages, uncoveredRoutes }`      |
| `proto check`                                                          | `{ problems, warnings, error? }`; exit 1 on problems |
| `proto url <slug> [--state] [--theme light\|dark] [--role] [--width]`  | `{ url }` of the gallery screen                      |
| `proto url <slug> --state <id> --bare`                                 | `{ url }` of the render origin document (`chrome=0`) |
| `proto flow list`                                                      | `{ flows }`, with nodes and edges                    |
| `proto flow show <id>`                                                 | `{ id, title, steps, edges, problems, warnings }`    |
| `proto flow coverage`                                                  | `{ uncovered: [{ proto, state }] }`                  |

- `--stage` accepts `exploring`, `in_review`, `approved` or `changed`. It filters prototype
  rows only. An invalid value returns `invalid_input` and exits 2.
- Human `list` output shows a stage column. With `routes` set, it lists any routes without
  screens after the rows. The gaps use all screens, regardless of filters.
- `--width` only affects the gallery URL. The bare render document takes the window's width, so
  use the gallery URL or `screenshot --width` to see a specific width. With `--remote`, `url`
  ignores `--bare`.
- A flow with any problem is left out of `list`, `flow list` and `flow show`, which then fails
  with `Unknown flow`. Read its problems in `proto check --json`, filtered by `flow`.

Write files:

| Command                                                                                   | Result                                                                         |
| ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `proto new --in <view.tsx> [--spec <id>]`                                                 | `{ file, slug, url }` (component prototype)                                    |
| `proto new <slug> --draft [--spec <id>]`                                                  | `{ file, slug, url }` (draft)                                                  |
| `proto flow new <slug> [--spec <id>]`                                                     | `{ file, slug, url }`; the slug is the flow id                                 |
| `proto screenshot <slug> [--state --theme --width --height --scroll-x --scroll-y --role]` | `{ path, width, height }` (PNG, custom frames also return scrollX and scrollY) |
| `proto evidence <slug> [--state --theme --width --role]`                                  | `{ path }` (static HTML without scripts)                                       |

Captures default to the first state, `light` and a width of 1440, use a 900px tall viewport and
write `<evidence.dir>/<slug>/<state>--<theme>--<width>.png` or `<evidence.dir>/<slug>/index.html`.
They need Playwright Chromium. They reuse a ready project through its lock and verified instance,
even while Proto is stopped, or serve it temporarily without starting Proto in the background.
Evidence HTML uses source paths without local origins. Another capture or a startup can block
reuse for up to 60 seconds (`project_busy`); losing the project fails with `project_offline`.

### Reference commands

These commands use the local project. Each command accepts `--app <dir>` and `--json`. Proto
checks Pro agent access for `push`, `answers`, `list` and `show` before it reads project data.
Each admitted call uses one agent operation, including a dry run or a failed manifest check.

| Command                                                                                                  | JSON result                                                                                                                             |
| -------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `proto refs push <manifest> [--dry-run]`                                                                 | `{ board, round, created, dryRun, candidates, added, linked, seen, warnings, problems, url }`                                           |
| `proto refs answers <board>[/<round>]`                                                                   | Round metadata, `totals`, `alive`, `pending`, `candidates` and `families`.                                                              |
| `proto refs list [--spec <id>] [--answer yes\|maybe\|no\|none] [--origin found\|made] [--filter <text>]` | `{ references, boards, problems }`                                                                                                      |
| `proto refs show <reference-or-board>`                                                                   | `{ reference, uses }` for a reference. `{ board, title, spec, rounds }` for a board.                                                    |
| `proto refs import --from <ref-picker-root> --filter <legacy-project> [--dry-run]`                       | `{ dryRun, collections, boards, rounds, candidates, placed, references, newImages, answers, placedAnswers, problems, alreadyImported }` |

- For `push`, pass an app-relative manifest path under `proto/refs/.staging/`. The result counts
  candidates in `candidates`, new references in `added` and reused references in `linked`. `seen`
  shows other references from the same source page for a new image. Its entries provide context
  for the round. A repeat of the latest round returns `created: false`.
- A dry run returns `dryRun: true` and `created: false`. It writes no board or image and reserves
  no gallery label. With no reserved label, it returns `url: null`. Any admitted `refs` command
  can create `proto/refs/.gitignore` if the file is absent.
- `answers` reads the latest round when you omit `/<round>`. `alive` lists candidate numbers with
  Yes or Maybe. `pending` lists candidate numbers with no answer. Each candidate has its `n`, `ref`,
  `answer`, `note` and answer metadata. `families` groups totals by visual family.
- `list` scopes `uses` and `status` to the selected spec when you pass `--spec`. The status uses
  the first answer it finds in this order (`yes`, `maybe`, `no`). The status is `none` when the
  reference has no answers in scope. `--answer` filters that status. `--filter` searches `title`,
  `credit`, `via`, `family` and `tags` without regard to case.
- `show` returns the full answer history for each use of a reference. For a board, each entry in
  `rounds` has the `answers` result shape. `list` and `show` return `image: null` and
  `imageMissing: true` when the image is absent from the machine.
- `push` and `list` report unreadable boards in `problems`. A direct read or push to an unreadable
  board fails with `refs_file_invalid` or `refs_file_unsupported`.
- `import` is a Free, local CLI command for the operator. Pass the Ref Picker package root to
  `--from`. Pass the exact project name to `--filter`. Use `--dry-run` to check the counts before
  import. The command reads the source folder and runs offline.
  Proto keeps duplicate references, missing images and unmatched answers in `extra.legacy`.
  A note without a decision stays in `extra.legacy`. The candidate stays pending.
  Proto skips boards with matching import metadata and reports other board conflicts in `problems`.
  If `refs_import_source_invalid` occurs, check the Ref Picker folder and its collection files.

If `refs_manifest_invalid` occurs, read `error.issues`. Each issue has a JSON pointer `path` and a
`message`. Correct the manifest and push again. If `refs_provenance_ignored` appears in `warnings`,
remove the provenance fields from the `ref` candidate. Proto uses the stored provenance.

See the [References guide](references.md) for the manifest and review steps.

### Review comments

Review comments use the local store by default; add `--remote --share <slug>` for the hosted share. Each
command returns `{ comment }` unless noted:

- `proto comments list [--status open|resolved|all] [--slug <key>] [--spec <id>] [--state <id>]
  [--author-kind agent|reviewer] [--waiting]` returns `{ comments }`. `--status` defaults to
  `open`.
- `proto comments show <id>` returns the comment with its whole thread.
- `proto comments add <slug> --selector <css> --note "…" [--source <path:line:col>] [--state]
  [--theme] [--role] [--width]` adds an element comment.
- `proto comments add flow-<id> [--node <node>] --note "…"` comments a flow step, or the whole
  flow without `--node`.
- `proto comments reply <id> --note "…"`.
- `proto comments resolve <id> [--note "…"]` and `proto comments reopen <id> [--note "…"]`.
- `proto comments edit <id> --note "…" [--message <n>]` edits your own message.
- `proto comments attach <id> <file>` and `proto comments detach <id> <attachment-id>` change your
  own message.
- `proto comments attachments <id> [--out <dir>]` downloads the images and returns `{ files }`
  (default `.tmp/proto/<id>/`).
- `proto comments delete <id>` returns `{ deleted }`. Run it only when a person asks.
- `proto review status <key>` returns `{ key, status, updatedAt, open, events }`.

- `--waiting` keeps threads whose last message is from an agent, which are waiting on a person.
- `--message <n>` is one-based. Without it, `edit`, `attach` and `detach` act on your latest
  message. Someone else's message fails with `message_not_owned`.
- Images are PNG, JPEG, WebP or GIF, at most 5 MB each and 6 per message.
- `--author` defaults to `agent`. Never pass `--author reviewer` to speak as a person.

Run by people, never by agents (none of these is an MCP tool):

| Command                                       | What                                                |
| --------------------------------------------- | --------------------------------------------------- |
| `proto review approve <key> [--confirm-open]` | Approve. Open comments require `--confirm-open`     |
| `proto review reopen <key>`                   | Put an approved review back in review               |
| `proto review unlock <key> --force`           | Operator recovery of a lock left by another machine |
| `proto login` / `proto logout`                | Sign in to Proto Cloud or remove the CLI session    |
| `proto migrate --from <dir> [--dry-run]`      | Rewrite v1/v2 review files to v3                    |

Local prototype approval records a fingerprint when Proto can resolve and read all source files.
To accept changed code, a person reopens the review, then approves again. Approving an already
approved key returns the current review without replacing the fingerprint. Review command output
excludes the fingerprint.

Proto Cloud requests, including device login, report the CLI version in `X-Proto-Client`,
its platform and architecture in `X-Proto-Platform`, and its kind in `X-Proto-Device-Kind`.
The device approval screen and account device list display these self-reported facts. The kind
is `ci` for a truthy `CI` value other than `false` or `0`, `laptop` on macOS, Windows, or
Linux with a display, and `server` elsewhere.

Process lifecycle:

| Command                             | What                                                                 |
| ----------------------------------- | -------------------------------------------------------------------- |
| `proto init [--skills] [--force]`   | Scaffold the app and/or install the agent skills (`setup.md`)        |
| `proto start`                       | Start Proto in the background; `{ url, started, pid, version }`      |
| `proto stop`                        | Stop Proto; `{ stopped, waiting }`; project terminals stay alive     |
| `proto status`                      | Inspect without starting anything; `{ daemon, projects }`            |
| `proto forget <label> [<label>...]` | Remove stopped checkout entries and free their preview ports         |
| `proto dev [--open]`                | Project gallery on the shared Proto address                          |
| `proto build [--remote]`            | `dist-proto/`: read-only static gallery, or the remote build         |
| `proto mcp`                         | Start the Pro local MCP server over stdio without using an operation |

`proto whoami --json` includes a read-only `agentAccess` field. Its shape is
`{ via: "seat", workspace: { slug } }` for a seat holder, or
`{ via: "allowance" | "none", allowance: { granted, used, remaining }, next: { kind, url } }`.
The seat may belong to another Pro workspace. If only the agent status read fails, the field
is `null` and the rest of the response still describes the signed-in account.

## Design tokens

Run `proto design sync` to compile `DESIGN.md` into `proto/design.lock.json`.
Proto checks the app directory first, then the repository root.
Use `audit.design.path` in `proto.config.ts` for a different source relative to the app.
Set `audit.design` to `false` to ignore the source and lock.

Proto reads three source formats. The JSON field `mode` identifies the format.

- `frontmatter`: YAML front matter with `version: 1` at its root, and `colors`, `canvas`, `pairs`, `typography`, `rounded`, `spacing`, `motion` and `voice`.
- `markdown`: no front matter. Proto reads hex, `oklch` and `rgb` colors, font families, radii, spacing and voice lists from tables, sections and CSS fences.
  Dark values come from a `Dark` column, a `.dark` block or a dark media query. Proto skips other color forms such as `hsl()`, and the colors that depend on them.
- `prose-only`: no tokens. Proto keeps the prose for review and skips the token checks.

Without `version: 1`, Proto ignores the front matter, reads the Markdown body and warns with `design_front_matter_ignored`.

```yaml
---
version: 1
colors:
  bg-canvas: { light: "#fbf9f5", dark: "#1c1917" }
  text-primary: { light: "#1c1917", dark: "#fbf9f5" }
canvas: bg-canvas
pairs:
  - { text: text-primary, background: bg-canvas, large: false }
typography:
  families: ["Figtree"]
rounded: [4, 8, 12]
spacing: { base: 4 }
motion: { maxDurationMs: 300 }
voice: { not: ["Lorem ipsum"] }
---
```

Put hex colors in quotes. YAML reads an unquoted `#` as a comment. Front matter rejects unsupported color forms.

Use `proto design sync --check --json` to check the lock without writing it.
A missing or stale lock gives exit 1 in this mode. Other warnings allow exit 0.
Inspect `lintIssues` for the code, path, severity and message. Correct design errors before you sync again.
The sync command exits 1 for `design_file_not_found`, `design_invalid_token_value` and `design_broken_ref`.
Use `proto_design_sync` with `check: true` for the same check over local MCP.
Commit `proto/design.lock.json` with `DESIGN.md`. Only a successful sync writes the lock.

`proto check` reports the design diagnostics in this table. Audits read the current source, even when the lock is stale.

| Code                          | Result  | Action                                                               |
| ----------------------------- | ------- | -------------------------------------------------------------------- |
| `design_broken_ref`           | problem | Correct the missing token reference or the reference cycle.          |
| `design_invalid_token_value`  | problem | Correct the token value, the source syntax or `audit.design.path`.   |
| `design_contrast_low`         | warning | Increase the contrast of the declared pair. Use 4.5 normal, 3 large. |
| `design_front_matter_ignored` | warning | Add `version: 1` to use the front matter for design tokens.          |
| `design_orphaned_token`       | warning | Use the color in `canvas`, a pair or another color, or remove it.    |
| `design_lock_stale`           | warning | Run `proto design sync`.                                             |

## Prototype audits

Install the Playwright peer and Chromium in the app. Use `proto audit run <slug> --json` for one prototype.
Without a slug, `proto audit run` checks missing and stale records. Use `--all` to include current records.

- Read each result in `audits`. Check `incomplete`, `failedRenders`, `summary` and `findings` before you use the result.
- Use `--state`, `--role`, `--width` or `--theme` for a partial run. It preserves the full record.
- Use `--strict` to exit 1 for incomplete runs or open failures. Pending exceptions still count.
- Read the last complete record with `proto audit show <slug> --json`. This CLI command works offline.
- Propose an exception with `proto audit except <id> --reason <text> [--prototype <slug>]`. Omit `--prototype` for project scope.
- Leave decisions to a person in the local Audit tab. Never edit the record or decisions file by hand.

`proto check` warns about a stale record with `audit_stale`. Repeat the full audit to refresh it.
`audit_review_pending` identifies a current packet that needs a report. Neither warning changes the exit code.
The local MCP tools include `proto_audit_run`, `proto_audit_show` and `proto_audit_except`.

### Deterministic checks

Layer 1 measures each render in Chromium. It needs no network access and no account.
Each check belongs to one preset in `audit.presets`. Set a preset to `false` to turn off its checks.

| Preset       | Domain                                                              |
| ------------ | ------------------------------------------------------------------- |
| `layout`     | Clipped text, overlap, horizontal overflow and page layout          |
| `a11y`       | Contrast, control names, focus rings, keyboard access, target sizes |
| `typography` | Font families, line height, labels and visible copy                 |
| `tokens`     | `DESIGN.md` palette, radii, spacing and theme parity                |
| `motion`     | Transitions, layout animation and hover layout shift                |
| `runtime`    | Failed assets and console errors                                    |
| `antiSlop`   | Decorative patterns for review. These checks report `info` only     |

Set `audit.checks` to change the level of one check. Use `fail`, `warn`, `info` or `off`.
A disabled preset ignores the overrides of its checks. `audit.design.colorTolerance` sets the OKLab tolerance for palette drift.

Proto measures reduced motion first. Then it forces CSS `:focus-visible` and `:hover` states.
`audit.capture.maxInteractiveSample` limits the controls per render. The default is 60.
A failed probe adds `probe_incomplete` and prevents publication of the record.
Use `--no-cdp` to skip these probes for one run. Proto returns a partial result and keeps the saved record and packet.
Set `audit.capture.cdpStates: false` to skip the probes for the project.

### Visual audit

Layer 2 is a Pro visual evaluation. It needs an Owner, Admin or Editor seat in a Pro workspace.
Each billed seat adds 2,000 calls per month to the workspace quota. Each uncached batch uses one call.
This quota is separate from the agent allowance.

Proto checks the allowance before it reads the visual cache or sends images.
Without access or quota, the audit continues locally. Read the reason in `audits[].visual.skipReason`.

- Use `--no-visual` for zero cloud requests and zero visual cache reads.
- In CI, Proto skips visual checks with `ci_default`. Use `--visual` or set `audit.visual.runInCi: true` to request them.
- Set `audit.visual.enabled: false` to turn off visual checks, also with `--visual`.
- Read `audits[].visual.shots` for the verdicts and `audits[].review.suggestions` for flagged checks.
- Visual suggestions never change the `--strict` exit code. A low craft score only raises the review priority.

Mark private content with `data-proto-redact` before an audit. Also mark each canvas, image or text that a script fills from private content. Proto masks password and sensitive autocomplete fields.
Proto discards a tile when it cannot verify the mask. The reason is `redaction_uncertain`.
Above 1.5 viewport heights, Proto captures up to three tiles per cell. Set `audit.capture.fullPage: "viewport"` for one tile.

## Project rules

Use `proto rules list --json` offline to read `rules` with their status, scope and origin.
Use `proto rules propose --file <path> [--from <comment-id>]` to submit a JSON proposal.
For example, save this proposal as `names.json` in the app root. Replace the source path with a file in the app.

```json
{
  "id": "names",
  "title": "Show full customer names",
  "kind": "text-fits",
  "scope": { "prototypes": ["*"] },
  "textFits": { "source": "src/components/customer-name.tsx" }
}
```

Use a unique lowercase slug of at most 64 characters for `id`. Set `title` to 1–120 characters.
Use prototype slug patterns in `scope.prototypes`. An optional `reference` names a `prototype` and a `state`. Both fields are required.
Include only the fields for the selected kind.

- `text-fits` requires `textFits.source`. Clipping in that file fails the audit. Neither a baseline nor an exception can waive the finding.
- `container` requires `container.child` and `container.parent` file paths. Set `container.min` to 2–20 children. The default is 3.
- `guidance` requires `guidance.text` of 1–500 characters. The rule supplies review instructions without an automatic finding.
- `decision` asks the visual evaluator one question. It requires `decision.mode` and `decision.instructions` of 10–500 characters.

Use app-relative source paths. Proto checks the default state of each prototype in scope for measurable rules.
Proto writes `proto/rules/<id>.json` with the status `proposed`. Omit `status`, `origin`, `proposedBy` and `impact` from the proposal.
Only a person can approve or reject a proposal or retire an active rule in the gallery.

### Decision rules

This `choice` decision flags shots where helper text belongs in a tooltip.

```json
{
  "id": "helptip-opportunity",
  "title": "Move verbose helper paragraphs into HelpTip",
  "scope": { "prototypes": ["*"] },
  "kind": "decision",
  "decision": {
    "mode": "choice",
    "instructions": "Evaluate explanatory subtitles and helper text visible on the main surface.",
    "criteria": {
      "concise": "Visible text is crisp and earns its space on the main surface",
      "helptip_opportunity": "Explanatory prose adds clutter and belongs in a HelpTip tooltip",
      "not_applicable": "Minimal text screen"
    },
    "flagWhen": ["helptip_opportunity"],
    "minConfidence": 0.72
  }
}
```

| Mode     | Required fields                                      | Flag                                                     |
| -------- | ---------------------------------------------------- | -------------------------------------------------------- |
| `noul`   | `instructions`                                       | `flagWhen` is `"true"` (default) or `"false"`            |
| `choice` | `criteria` with 2–10 keys and unique labels          | `flagWhen` lists criteria keys. `unsureWhen` is optional |
| `score`  | `criteria` as 2–10 unique labels, lowest score first | `flagBelow` is greater than 0 and at most the last index |

- Set `minConfidence` from 0.50 to 0.99. It replaces `audit.visual.minConfidence` for this rule.
- Set `pair` to `light-dark` to compare matching light and dark tiles.
- Set `pair` to `reference` to compare a reference screen. Then add a top-level `reference` with `prototype` and `state`.
  A reference without a state causes `invalid_rule`.

With an eligible Pro seat, the proposal runs a dry-run on new redacted captures. Each uncached batch uses one visual call.
The `impact` adds `flaggedShots` and `evaluatedShots`. Proto omits `impact` when it cannot evaluate the draft.
Without Pro access, Proto saves the proposal without `impact`.

### Proposals over local MCP

`proto_rules_list` takes `{}`. `proto_rules_propose` takes one of two forms:

- `{ "file": "<path>", "from": "<comment-id>" }`. The `file` path is relative to the app root. `from` is optional.
- `{ "proposal": { ... } }`. The proposal object uses the same fields as the JSON file.

Both forms use the same validation and return the same `rule` or error as the CLI.
A call with both `file` and `proposal`, or with `proposal` and `from`, returns `invalid_input`.
An inline proposal cannot set `origin` or `originPrototype`. Proto returns `invalid_rule`.
Each call uses one agent operation. The CLI proposal also uses one operation. Invalid requests consume no operations.

| Code                    | Action                                                                     |
| ----------------------- | -------------------------------------------------------------------------- |
| `invalid_rule`          | Correct the indicated proposal field.                                      |
| `rule_exists`           | Inspect the existing rule before you choose another ID.                    |
| `audit_unknown_comment` | Use an existing local comment ID for `--from`.                             |
| `rule_invalid`          | Repair the stored rule file that caused `proto check` to exit 1.           |
| `rule_target_missing`   | Check the missing source path. This warning does not change the exit code. |

## Audit review

Packet inspection never starts an agent or submits a report.
If you get `audit_review_disabled`, check the `audit.review` setting in `proto.config.ts`.
The local MCP tool `proto_audit_review` takes exactly one selector, `slug` or `prototype`.
Use `prototype` for the names `run` and `submit`. Each call needs online authorization, even for a cached packet.

1. Run `proto audit review <slug> --json` to inspect or generate a local packet.
   Use `proto audit review --prototype run` or `proto audit review --prototype submit` for those literal names.
2. Inspect each PNG in `shots`. Check the resolved comments and known findings.
3. Write a JSON report. Copy the packet's `id` to `packet` and copy its `revision`.
4. Run `proto audit review submit <packet> --file <path> --json`. The MCP tool `proto_audit_review_submit` takes `packet` and the `report` object.

The CLI inspection works offline. It selects one of these paths:

- A current record and a current packet: Proto returns the cached packet.
- A current record without a packet: Proto captures new redacted shots and links a new packet. The findings, visual results and decisions stay the same.
- A missing or stale record: Proto runs a full local audit. The new record has `visual.skipReason: "offline_review"`.

The packet has `version: 2`. Each entry in `shots` has its `index`, `tile`, `offsetY`, `cell`, `priority` and element map.
The `file` of each shot is an absolute PNG path. Proto writes `packet.json` in the same directory.
`highPriorityShots` lists the shot indices to inspect first. `visualSummary` is `null` without visual results.
`guidance` lists the unresolved rules for this prototype.

If redaction discards all tiles, the audit result has `review.captureIssue: "no_safe_captures"`.
Mark the private content again or remove it. Then repeat the full audit. The guidance stays unresolved.

```json
{
  "packet": "rp_3f9a1c0d22e4",
  "revision": "c41f09d2",
  "critique": [
    {
      "shot": 0,
      "element": "e1",
      "category": "hierarchy",
      "note": "Increase the size of the total."
    }
  ],
  "guidance": [{ "ruleId": "totals", "verdict": "fail", "shot": 0, "element": "e1" }]
}
```

Use at most 10 critiques. Each critique needs a zero-based shot index, an element ID from that shot and a note of 1 to 300 characters.
Use `hierarchy`, `composition`, `kit-use`, `consistency` or `content` for the category.

Use the example verdict only if the packet includes the `totals` rule and shot 0 contains `e1`.
Return one verdict for each rule you judge in the packet's `guidance` array. Use `[]` if you judge none.
A `pass` counts toward rule usage. A `fail` or `unsure` requires a shot index and an element ID and creates a suggestion.
The only exception is a targetless `unsure` in a version 2 report, described below.
You can add a `note` of 1–300 characters. Unknown or duplicate rule IDs cause `review_report_invalid`.
Each valid report replaces the previous report for its packet. Only a person can confirm or dismiss suggestions in the gallery.
Suggestions and the `audit_review_pending` warning do not change the strict result. If the packet expires, request a new packet.

The report above is version 1. A version 2 report adds `"version": 2` and uses the same fields.
Use version 2 when a rule in the packet's `missingEvidence` has no shot or element.
For that rule, return `unsure` with `"shot": null` and `"element": null`. Proto records the usage and creates no suggestion.

```json
{
  "version": 2,
  "packet": "rp_7a2c91e04b12",
  "revision": "b1dd0dd9-c36b-4940-b112-bcf6c37910e8",
  "critique": [],
  "guidance": [
    { "ruleId": "helptip-opportunity", "verdict": "unsure", "shot": null, "element": null }
  ]
}
```

Version 1, available evidence, `fail` verdicts and critiques reject null targets with `review_report_invalid`.

## Connected agent

A person manages providers with the Free CLI commands below. Append `--json` before the `--` separator for structured output.
Proto stores the connected provider and custom commands in `~/.config/protohq/agent.json`.

- `proto agent list` shows the installation status and saved choice of each provider. It starts no agent.
- `proto agent check [id]` checks the provider and stores the list. Inspect `status`, `fix`, `choice`, `models` and `failure`.
- `proto agent use <id>` selects the provider. `proto agent use --none` clears the selection.
- `proto agent add <id> [--name <text>] -- <command> [args...]` registers a custom ACP provider without a restricted mode.
- `proto agent remove <id>` removes a custom provider, its choice and its list.

Use `proto agent models [id] [--refresh]` to inspect the models, efforts and speeds of the provider.
Without an ID, Proto uses the connected agent. A check starts the agent without a prompt.
It reads the options of each model and restores the initial settings. The check limit is 60 seconds.
Proto reads the stored list unless the list is missing or you specify `--refresh`.

The table marks the saved model with `✓`. A dash means the model has no such option.
A question mark means Proto could not determine the values. The list contains at most 500 models.
The list becomes stale after 24 hours, a failed check or a run that finds an unavailable value.
A failed check keeps the previous list and adds an error. With no previous list, `proto agent models` returns the check error.

- Save a choice with `proto agent use <id> --model <value> --effort <value> --speed <value>`.
- Omit a flag to keep that setting. A model change clears incompatible settings.
- Use `--default-effort` or `--default-speed` to clear one setting.
- Use `--default-model` to clear all three settings. You can then specify an effort or speed in the same command.
- Use `--effort default` or `--speed default` for the model default. The model value `default` selects that exact agent value.
- Use `--model`, `--effort` or `--speed` on `proto audit review run` to change only that run.

Proto checks new values before it saves them. A failed check or an unavailable value leaves the choice and selection unchanged.
Proto stores choices in `~/.config/protohq/agent-models.json` and lists in `~/.config/protohq/agent-catalog.json`.
The lists contain a digest of the command and arguments. They omit the command and arguments.
These files apply to all projects. Earlier versions ignore them.

The JSON from `proto agent models` includes `provider`, `choice`, `supported`, `current`, `currentEffort`, `currentSpeed`, `total`, `models`, `checkedAt`, `stale` and `error`.
A null `efforts` or `speeds` list means unknown. An empty array means the option is absent.
The run records the requested `choice` and the confirmed `model`, `effort` and `speed`.
On a model error, inspect `failure`, `failedOption` and `failedModel`. Proto sends no prompt on this failure.
The accepted report stores the confirmed values in `record.review.by`. A manual submission omits them.

Only a person starts `proto audit review run <slug> [--agent <id>] [--ask] [--all-shots]`. No MCP tool starts an agent.
`--agent` selects a provider for one run. With `--ask`, an interactive terminal can request permission for one action.
Without an interactive prompt, Proto denies requests that need a decision.
Proto attaches the shots in `highPriorityShots`, or all shots when that list is empty. `--all-shots` attaches every shot.
The agent report uses the original packet indices.
If redaction discarded all tiles, the result is `{"run":null,"reason":"no_safe_captures","suggestions":[]}`. Proto starts no agent.
A connected review costs one agent operation, even if Proto must repeat the local audit.
Use `--json` to read `run` and `suggestions`. See [error codes](errors.md) for failures.

## Review changes

After verifying a fix, start from the open thread. Save the latest reviewer message ID before
answering. This example uses `jq` and `uuidgen` to create one local delivery. Replace the
comment ID and the note with the one you just verified.

```sh
original=$(proto comments show people-1 --json) &&
printf '%s' "$original" | jq -e '.status=="open" and .thread[-1].author=="reviewer"' >/dev/null &&
note="Added Clear filters to the empty state. Verified at 834 px." &&
reply=$(proto comments resolve people-1 --note "$note" --json) &&
delivery=$(printf '%s' "$reply" | jq -ce --argjson prior "$original" --arg note "$note" --arg id "$(uuidgen)" '
  .comment
  | select(.status=="resolved" and .thread[:-1]==$prior.thread)
  | select(.thread[-1].author=="agent" and .thread[-1].body==$note)
  | {id:$id,items:[{commentId:.id,requestId:$prior.thread[-1].id,replyId:.thread[-1].id}]}
') &&
printf '%s' "$delivery" | proto comments round create --delivery - --json
```

Send the returned `url` first. It opens the request, reply and original view. A local link
renders the current working copy. Start `proto dev` in that app if it is offline, and
restart an older server with the matching CLI. A hosted link opens the retained version.
Reviewers can check, skip or request changes on the same thread. Personal checks are separate
from resolution and human approval. Use **Comments → Rounds** for project history or
**History** on one screen. J and K move between requests. C toggles pins and outlines without closing
the discussion. To change this shortcut, remap `round.markers` in Settings → Shortcuts.
When both captures are available, press B to compare, then hold B for Before. Release to
return to After. Choose **Live preview** to interact with the result.

Keep one fresh UUID and the exact input for each verified batch. Include 1–1,000 unique
comments, up to 1,000 optional `affected` entries and at most 1 MiB of UTF-8 JSON.
Each related screen needs a delivered prototype slug and a 1–280 character reason.
Only include screens where you verified the same change. Direct requests take precedence.
Leave questions open and report them separately. With zero verified fixes, omit the round.

For hosted delivery, use `--remote --share <slug>` throughout. Include the exact numeric
`version` and lowercase SHA-256 `snapshot` from the successful publication of the verified
change. Publishing needs separate authority. Never substitute another version on
`snapshot_stale` or send a hosted link after a failed publication. For example, given
these IDs on the directory share and this publication receipt, run

```sh
cloud='{"id":"a708413d-96e1-41c3-a815-c2630709b4ec","version":7,"snapshot":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","items":[{"commentId":"people-1","requestId":"38e03dac-fa27-45e4-89bd-a8bf52535826","replyId":"f8f12788-9cd0-4803-bcf0-8b7730a8d140"}],"affected":[{"slug":"teams","reason":"Uses the same empty-state action."}]}'
printf '%s' "$cloud" | proto comments round create --remote --share directory --delivery - --json
```

If the response is lost, use `proto comments round show <uuid> --json` or repeat create
with the same payload and ID. Never resolve again to recover a link. On `round_conflict`,
inspect the existing delivery. On `round_item_changed`, reread the thread and verify the
answer. Use `proto comments round list --limit 50 --json` and pass `nextCursor` back as
`--cursor` for older deliveries. The page size is 1–100. Add the same remote flags for
hosted reads. A pruned preview leaves the discussion available.

For an optional comparison, the reviewer first chooses **Include current frame** and sends
the preview with the request. For a local After, match the original theme, role, state,
dimensions and scroll in CSS pixels, for example
`proto screenshot people --state empty --theme dark --role admin --width 834 --height 900 --scroll-x 0 --scroll-y 0`.
Inspect the PNG and attach it to your verified answer with `proto comments attach <id> <png> --message <n>`
using its one-based message number. Hosted After images must come from the authorized delivered
preview or exact published artifact. Leave evidence out when either frame is unavailable or mismatched.

Create returns `{id,createdAt,version,snapshot,counts,url}`. Local version and snapshot
are null. Counts include items, screens, views, flows, stories and affected. Show adds
ordered `items` and `affected`. Each item carries its one-based group, state, comment and
message IDs and nullable evidence. An unavailable position contains only group and state.
List returns `{rounds,nextCursor}`. Local MCP takes structured delivery JSON and never
reads stdin or a file for this operation. Personal checks have no CLI or MCP operation.

## Project URLs and lifecycle JSON

`proto dev` prints a project URL `http://127.0.0.1:4400/p/<label>/` and home
`http://127.0.0.1:4400/`. Each project's foreground terminal owns its server; Ctrl-C stops only
that project. `start` and `stop` are idempotent, return at once and support `--json`.
`proto status --json` returns `daemon: null` when Proto is stopped and project states including
`waiting` for live terminals. Running rows carry `cliVersion`, `behind`, `renderOrigin` and
`storyRoots` preview addresses, plus identity, folder, URL, PID and timestamps.

Git rows also carry `checkout` with `project`, `kind`, `name`, `branch` and `head`. The `project`
key matches across checkouts of the same repository and app path. `kind` is `main` or `worktree`.
`name` is the worktree folder name or `null`. Detached checkouts have a short commit in `head`
and `null` in `branch`. Human status shows the branch or short commit.

`proto forget` accepts labels from `proto status`. It works while Proto is stopped and leaves
checkout folders and review data on disk. A later `proto dev` registers the folder again.
`--json` returns `{ removed: string[], refused: { label, code }[] }`. Refusals use
`project_in_use` for a live attachment or project lock and `project_not_found` for an unknown
label. The exit code is 1 if any label is refused. The CLI can still remove other labels in the
same command. `forget` is unavailable through MCP or the browser.

```console
$ proto dev --json
{"url":"http://127.0.0.1:4400/p/acme-web/","home":"http://127.0.0.1:4400/","label":"acme-web","projectId":"9f2c41d07ab3e655","state":"running","renderOrigin":"http://127.0.0.1:24400"}
$ proto start --json
{"url":"http://127.0.0.1:4400/","started":false,"pid":4242,"version":"0.2.0"}
$ proto stop --json
{"stopped":true,"waiting":["acme-web"]}
```

With no known projects and Proto stopped, `proto status --json` returns
`{"daemon":null,"projects":[]}`. `dev` keeps serving after its one stdout JSON line; later
lifecycle messages and warnings use stderr.
A second `dev` exits 0 with `state: "already_running"` and may have `renderOrigin: null` while
startup finishes. After `stop`, projects wait for `start` and reconnect; an unexpected stop
triggers recovery on the same port.

`PROTOHQ_PORT` chooses Proto's port (default 4400), remembered when unset. To change it, stop
Proto, then run `PROTOHQ_PORT=4500 proto start`. `proto url <slug>` and `proto stories url <id>`
never start anything and return `/p/<label>/?p=<slug>` and
`/p/<label>/?c=<component>&story=<id>` at that address. `proto url <slug> --bare` returns a
reserved preview URL after the first project start, or `project_offline` before it. The preview
address stays with the project; never derive it from Proto's port.

## JSON shapes worth knowing

- `list` adds these fields to each prototype:
  - `stage`: `exploring`, `in_review`, `approved`, `changed` or `unknown`. `unknown` indicates an
    unreadable or invalid review file, or a review key that differs from the file name.
  - `approval`: `{ at, commit, by }` while the review is approved, including for drafts. Each
    field can be `null`. Without a current approval, `approval` is `null`.
  - `changes`: `null` without a current approval. Otherwise, it has `status` set to `none`,
    `changed` or `unknown`. `changed` adds a sorted `files` array of paths relative to the app.
    `unknown` adds `reason` (`incomplete`, `unreadable` or `no_fingerprint`).
- `list.pages`: `{ spec, route, prototypes, states, flows }[]` for the returned component rows.
  `spec` and `route` can be `null`. Pages follow module order, then route, with `null` routes last.
  `prototypes` and `flows` are sorted id arrays. `states` is a count.
- `list.uncoveredRoutes`: configured routes that no component prototype declares, in config order.
  Proto uses all screens for this field, regardless of filters. Without `routes`, the field is `null`.
- `check` problems: `{ code, file, message, slug?, line?, column?, flow?, node?, chain? }`. Codes:
  `duplicate_slug`, `reserved_slug`, `invalid_slug`, `invalid_meta`, `duplicate_state`,
  `markup`, `unknown_spec`, `unknown_role`, `network_import`, and the flow
  codes `flow_outside_root`, `invalid_flow_id`, `missing_flow`, `invalid_flow`,
  `unknown_prototype`, `unknown_state`, `duplicate_node`, `invalid_node`, `unknown_node`,
  `duplicate_edge`, `unreachable`, `dead_end`. A compile failure that is not a guard violation
  comes back as `error` (a string), also with exit 1.
- `check` warnings never change the exit code. Codes include `uncovered_state`, `canvas_missing`,
  `specs_unavailable`, `route_not_listed` and `changed_since_approval`.
  - `route_not_listed` reports a component prototype route missing from the configured inventory.
  - `changed_since_approval` reports a prototype with `changes.status` of `changed`, including a
    draft. An unknown change state gives no warning. See [Troubleshooting](troubleshooting.md).
- A comment: `{ id, slug, status, createdAt, updatedAt, resolvedAt, context, target, thread }`.
  - `context`: `{ commit, state, theme, role, viewport: { width, height } }`.
  - `target` for an element or region: `{ kind: "element" | "region", selector, testId, tag,
    text, source, sourceChain, rect, rectNormalized, offset }`. For a flow step:
    `{ kind: "node", node, label }`, where `node: null` means the whole flow.
  - `source` is the nearest app-relative `path:line:column`. `sourceChain` (up to 8) walks from
    the clicked element out to the composing prototype. Only paths under `src/`, the flows
    directory and the canvas file appear, so design-system internals in `node_modules` never
    show up.
  - `thread`: `[{ id, at, editedAt, body, author: "reviewer" | "agent", authorName?,
    attachments }]`.

## Diagnose local serving

Inspect `proto status --json` and `~/.config/protohq/daemon/daemon.log`. `port_in_use` means an
address is occupied or preview ports cannot be allocated; `daemon_unavailable` means Proto did
not start or answer; `daemon_version_mismatch` requires upgrading this project's package;
`state_unavailable` means the private state cannot be used. `project_busy` means another command
or startup holds the project; `project_offline` means it stopped or lacks a preview address.
See `troubleshooting.md` and the generated `errors.md` for exact recovery and messages.

## Exit and error codes

| Exit | Meaning                     | Typical codes                                                                                                                                                                                                                                                                                |
| ---- | --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0    | ok (warnings allowed)       |                                                                                                                                                                                                                                                                                              |
| 1    | problems or user error      | `invalid_config`, `slug_taken`, `comment_not_found`, `message_not_owned`, `invalid_source`, `port_in_use`, `daemon_unavailable`, `daemon_version_mismatch`, `state_unavailable`, `project_busy`, `project_offline`, `not_a_vite_app`, `key_busy`, `attachment_*`, `review_has_open_comments` |
| 1    | project setup               | `not_initialized`                                                                                                                                                                                                                                                                            |
| 2    | usage                       | unknown command or flag, a missing required argument (`selector is required`), `app_required`                                                                                                                                                                                                |
| 3    | missing optional dependency | `playwright_missing`; the MCP SDK for `proto mcp`                                                                                                                                                                                                                                            |
| 4    | remote or auth              | `not_logged_in`, `auth_required`, `invalid_credential`, `service_unavailable`, `scope_denied`, `plan_required`, `seat_required`, `cli_outdated`                                                                                                                                              |

Errors print `{ "error": { "code", "message", ... } }` with `--json`. Parser usage errors have
only a `message`. Invalid values for `--stage` include the `invalid_input` code. `key_busy` means
another writer holds the review lock. Retry the command.

For agent operations, `plan_required` and `seat_required` include `allowance` and
`next: { kind, url }`. Human output ends with the next action. Relay the message and URL, then
stop the paid step. The action is `upgrade`, `ask_owner_upgrade` or `ask_owner_seat`.
An agent check's `rate_limited` (exit 1) includes `retryAfter` in seconds. Wait at least that
long before retrying. The CLI issues one check per operation. For `proto login --json`,
`rate_limited` instead includes `retryAfterSeconds`.
`login_interrupted` means a token exchange may have completed during a timeout or outage. Run
`proto login` again.

## MCP

`proto mcp` (needs `@modelcontextprotocol/sdk`) serves the app selected at startup over stdio. Use
`--app` in the server command. Stdout belongs to the protocol.

- Tool names (generated from the catalog): `proto_list`, `proto_design_sync`, `proto_audit_run`, `proto_audit_show`, `proto_audit_except`, `proto_audit_review_submit`, `proto_audit_review`, `proto_rules_list`, `proto_rules_propose`, `proto_stories_list`, `proto_stories_run`, `proto_stories_url`, `proto_check`, `proto_url`, `proto_flow_list`, `proto_flow_show`, `proto_flow_coverage`, `proto_new`, `proto_flow_new`, `proto_refs_push`, `proto_refs_answers`, `proto_refs_list`, `proto_refs_show`, `proto_comments_round_create`, `proto_comments_round_show`, `proto_comments_round_list`, `proto_comments_list`, `proto_comments_show`, `proto_comments_add`, `proto_comments_reply`, `proto_comments_resolve`, `proto_comments_reopen`, `proto_comments_attach`, `proto_comments_detach`, `proto_comments_edit`, `proto_comments_attachments`, `proto_comments_delete`, `proto_review_status`, `proto_screenshot`, `proto_evidence`.
- Inputs use the CLI flag names as fields, and positionals keep their catalog names: `slug`
  (also the flow id of `flow new`), `id` (a comment id, or the flow id of `flow show`), `key`,
  `file` and `attachment`. For example, `{ "id": "login-form-7", "note": "Fixed." }`. Store tools
  accept `"remote": true`.
- `proto_list` accepts `stage` with the same values as `--stage`. Invalid tool arguments return
  `invalid_input` before the access check.
- The audit tools use their own inputs. `proto_design_sync` takes `check`.
  `proto_audit_run` takes `slug`, `state`, `role`, `width`, `theme`, `all`, `stale`, `strict`, `jobs`, `visual`, `noVisual` and `noCdp`.
  `proto_audit_review` takes exactly one of `slug` or `prototype`. A missing or mixed selector returns `invalid_input`.
  `proto_rules_propose` takes `file` with optional `from`, or one inline `proposal` object.
- Each audit tool returns the same JSON as the CLI. Proto checks agent access before it reads a packet, also for a cached packet.
  These tools never start an agent, and the remote MCP server does not expose them.
- Results are the same JSON as `--json`. Errors come back as `isError` with the same `error`
  body. The last text item can be an allowance notice prefixed with `[Proto]`. Relay that
  notice once per stage (first use, low, used up). On the CLI, notices go to stderr.
- Not exposed: `init`, `dev`, `start`, `stop`, `status`, `build`, `mcp`, `migrate`,
  `refs import`, `review approve`, `review reopen`, `review unlock`, `audit review run`, the `agent`
  commands and cloud management commands.
  `proto_comments_attachments` always writes to
  `.tmp/proto/<id>/`.

Remote store operations require `--remote --share <slug>` and a cloud session from `proto login`.
Local MCP uses `remote: true` with `share`. Bearers cannot approve or delete remote reviews.
Read [hosted operations](hosted.md) before publishing or using remote MCP, and the
[generated registry](errors.md) for all error codes and exit codes.

The References tools use the local MCP server. For `proto_refs_push`, pass `file` relative to the
app root and use `"dry-run": true` for a dry run. For `proto_refs_answers`, pass the board or
`board/round` in `id`. For `proto_refs_show`, pass the reference or board ID in `id`.
`proto_refs_list` accepts `spec`, `answer`, `origin` and `filter`. The person records answers in
the gallery.
