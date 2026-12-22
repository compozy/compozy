# `_overview.md` format

`_overview.md` is the authored source of the spec page. The `ext__spec_cycle__render_overview` tool reads it, checks it against the spec files, adds facts from those files, and writes `_overview.html` in the same directory.

## Page shape

````markdown
---
title: Go back in a session
summary: You pick an old message and return to the point before it.
lang: en
---

```spec:facts
- { icon: undo-2, tone: good, title: The conversation returns, text: Later turns leave. }
```

# Understand

## The problem {#problem source="_spec.md#overview"}

Prose in Markdown.

```spec:compare
rows:
  - { before: You must send a replacement., after: You discard without a new message. }
```
````

- Frontmatter keys: `title`, `summary`, `lang`. All are required. `summary` is one or two sentences. `lang` is a BCP 47 tag, such as `en` or `pt-BR`.
- Blocks before the first H1 are the lead of the page. Use one `spec:facts` block and optionally one `spec:strip` block there.
- After the first H1, put all text in a section. The tool rejects text between a later H1 and its first H2.
- Each H1 is a group of the table of contents. Each H2 is a section. H3 and deeper are prose headings inside a section.
- Each H2 has an `{#id source="..."}` attribute. `source` is a space-separated list of paths in the spec directory. Each path has an optional heading anchor, such as `_spec.md#business-rules` or `adrs/adr-001.md`. The tool rejects a missing file or heading, and a path outside the spec directory. When an anchor does not resolve, the error lists the valid anchors of that file. When the file has more than 20, the error lists the 8 nearest.
- An anchor follows the GitHub rule. Write the heading text in lowercase and keep letters, digits, `_` and `-`, accents included. Change each space to `-` and remove other punctuation. A repeated heading gets `-1`, `-2` and so on. For example, `## Regras de negócio` is `_spec.md#regras-de-negócio`, and its second occurrence is `_spec.md#regras-de-negócio-1`. An explicit heading ID stays as written.
- Required section IDs: `problem`, `change`, `scope`, `delivery`, `confirm`. Other section IDs are free. Each ID occurs one time only.
- Put `spec:excluded` in `scope`, `spec:delivery` in `delivery`, and `spec:confirm` in `confirm`.
- A component is a fenced block with a `spec:<kind>` info string and a YAML body. Unknown kinds and unknown keys are errors.
- Text values accept inline Markdown: `**bold**`, `*italic*`, `` `code` `` and links. Raw HTML shows as text.
- Write links inline, such as `[text](url)`. The tool rejects link reference definitions, such as `[text]: url`, because components split the prose.
- Prose can contain fenced code blocks with a normal info string, such as `go`. Only `spec:<kind>` fences are components.
- Quote a YAML value that contains `: `, `#`, `{`, `}`, `[` or `]`, or that starts with `` ` ``, `*` or `-`. Inside `{ ... }` and `[ ... ]`, also quote every value that contains a comma: an unquoted comma starts a new key there. Use block scalars (`|`) for code.
- `tone` is `good`, `bad`, `warn` or absent. `good` means "stays, returns or is allowed". `bad` means "leaves, is lost or is blocked". `warn` means "needs attention". Absent means neutral. Use tone only for these meanings.
- `icon` is a name from [Icons](#icons). An unknown name is an error.
- Every cited `US-`, `UT-`, `IT-`, `E2E-` and `ADR-` ID must exist in the spec files.
- Do not write counts, dependencies, test totals or the list of ADRs and files. The tool reads them from the spec and draws them. A story or test marked `(withdrawn)` keeps its ID but does not count.

## Components

Use a component only when it shows an idea better than a paragraph. One idea gets one component. A section with only prose is valid.

### `spec:facts`

Three or four short highlights with an icon. Use it in the lead for the main promises of the spec. Do not use it for a list of features.

```spec:facts
- { icon: undo-2, tone: good, title: The conversation returns, text: The message and all later ones leave. }
- { icon: lock, title: No undo, text: You confirm one time and it is done. }
```

Fields: `icon`, `tone`, `title`, `text`.

### `spec:strip`

A row of cards. An optional marker draws a vertical line after one card, and an optional arrow links two cards. Use it for a short sequence or for a cut in a sequence, such as "the conversation continues from here". Do not use it for more than six cards.

```spec:strip
items:
  - { label: Message 1, text: Audit the slow queries }
  - { label: Message 2, text: Fix the pagination }
  - { label: Message 3, text: Add dark mode, tone: bad, caption: Leaves }
  - { label: Message 4, text: Rewrite login, tone: bad, caption: Leaves }
marker: { after: 2, text: The conversation continues here }
arrow: { from: 4, text: Rewind to here }
```

Fields: `items` (`label`, `text`, `caption`, `tone`), `marker` (`after`, `text`), `arrow` (`from`, `to`, `text`). Positions are 1-based. When `arrow.to` is absent, the arrow ends at the marker.

### `spec:compare`

A two-column table of today and after the change. Use it in `problem` when each pain has a direct answer. Do not use it when the rows do not pair.

```spec:compare
rows:
  - { before: Edit message forces you to send a new message., after: You discard without a new message. }
  - { before: The agent must stop first., after: Stop and rewind is one step. }
```

Fields: `before` and `after` (column headings, optional, the page language gives a default), `rows` (`before`, `after`).

### `spec:change`

The same conversation or list before and after, as two windows. Use it to show the visible result of the change. Do not use it for an abstract rule.

- An item with `turn: true` is one turn of the conversation. `text` is the message of the person, and `detail` is the reply line of the agent below it. The reply icon is `bot` by default.
- An item without `turn` is a plain row: `icon`, `text`, and `detail` at the right. Use plain rows for files and states.
- An item with `tone: good`, no `icon` and no `detail` draws a cut line, such as "the conversation continues here".

```spec:change
before:
  heading: Before
  title: Faster session list
  items:
    - { turn: true, text: Fix the pagination, detail: Changed 3 files }
    - { turn: true, text: Add dark mode, detail: Changed 1 file, tone: bad }
    - { icon: pencil, text: "`web/src/tokens.css`", detail: changed, tone: bad }
after:
  heading: After the rewind
  title: Faster session list
  items:
    - { turn: true, text: Fix the pagination, detail: Changed 3 files }
    - { text: The conversation continues here, tone: good }
    - { icon: check, text: "`web/src/tokens.css`", detail: as before, tone: good }
```

Fields per side: `heading`, `title`, `items` (`turn`, `icon`, `text`, `detail`, `tone`).

### `spec:steps`

Numbered actions of a person, each with an optional small screen. Use it for the main flow of a user. Keep product interface text, such as button labels, in the product language. Do not use it for steps of the system: use `spec:phases`.

```spec:steps
- title: Pick the message
  text: Hover the first wrong message and click **Rewind to here**.
- title: Check and confirm
  text: The dialog lists every file that changes.
  screen:
    title: Discard 2 turns (4 messages) from here onward
    choices:
      - { label: Conversation and files, selected: true }
      - { label: Conversation only }
    lines:
      - { text: web/src/tokens.css, detail: Modified }
    buttons:
      - { label: Cancel }
      - { label: Rewind, main: true }
```

Fields: `title`, `text`, `screen` (`title`, `lines` as items, `choices` with `label`, `text`, `selected`, `buttons` with `label`, `tone`, `main`).

### `spec:options`

Two to four alternatives side by side, with points for each. Use it when the person or the system chooses between modes. Set `main: true` on the default or recommended option. Do not use it for decisions with rejected alternatives: use `spec:decisions`.

```spec:options
- icon: message-square
  title: Conversation only
  text: Always available.
  points:
    - { text: Files stay as they are }
- icon: files
  title: Conversation and files
  text: Only when it is safe.
  main: true
  points:
    - { text: Files return to before the message, tone: good }
```

Fields: `icon`, `title`, `text`, `main`, `points` (items).

### `spec:decide`

An ordered list of yes or no questions. One answer goes to the next question. The other answer stops at an outcome. Use it for an eligibility rule with conditions in a set order. Do not use it for fewer than two questions.

```spec:decide
questions:
  - ask: Does the project use Git?
    text: Without Git there is no copy to restore.
    stop_on: "no"
    stop: { title: Files stay, tone: bad }
  - ask: Did only this session change the folder?
    stop_on: "no"
    stop: { title: Files stay, text: A restore would delete work of the other session., tone: bad }
end: { title: Files return, tone: good }
```

Fields: `questions` (`ask`, `text`, `stop_on` as `"yes"` or `"no"`, `stop` as outcome), `end` (outcome). An outcome has `title`, `text`, `tone`. Quote `"yes"` and `"no"`: YAML reads them as booleans without quotes.

### `spec:timeline`

Rows of events on shared columns. Events with the same `at` line up across rows. Use it when two or more actors act in time, such as copies before and after each message. Do not use it for one actor: use `spec:strip`.

```spec:timeline
- label: Message 3
  events:
    - { at: 1, icon: camera, text: Copy before, tone: good }
    - { at: 2, icon: bot, text: Agent works }
    - { at: 3, icon: camera, text: Copy after }
```

Fields: `label`, `events` (`at` as a required 1-based column, `icon`, `text`, `tone`).

### `spec:limits`

Numbers with their default and allowed range. Use it for configurable limits that change what the person sees. Do not use it for internal constants.

```spec:limits
- { label: Time of the copy before a message, value: 5, unit: s, min: 0.5, max: 30, text: Above the limit the message continues without a copy. }
- { label: Copies per session, value: 100, min: 10, max: 1000, text: Above the limit old copies are deleted. }
- { label: Time a copy is kept, value: 336, unit: h, min: 1, max: 2160, value_label: 14 days, min_label: 1 hour, max_label: 90 days, text: Above the limit the copy expires. }
```

Fields: `label`, `value`, `unit`, `min`, `max`, `value_label`, `min_label`, `max_label`, `text`.

- `value` is required. Set `min` and `max` together or omit both. When they are set, `value` must be between `min` and `max`. Each number must be between -1e15 and 1e15.
- `value`, `min` and `max` share one base unit. They only place the point on the slider.
- When a raw number reads badly, such as 336 hours, add `value_label`, `min_label` and `max_label`. Each label replaces its shown number. A `min_label` or `max_label` without its number is an error.
- A range of 100 times or more uses a log scale.

### `spec:phases`

Groups of consecutive system steps that share one result on failure. Use it to explain what is safe when something fails in the middle. Do not use it for a person's actions: use `spec:steps`.

```spec:phases
- title: Checks
  steps: [Check the conversation, Stop the agent, Reserve the folder]
  failure: { title: Nothing changed, text: The conversation and the files stay as they were., tone: good }
- title: Restore
  tone: warn
  steps: [Restore the files]
  failure: { title: The files return, text: The safety copy reverses the restored files., tone: warn }
```

Fields: `title`, `tone`, `steps` (strings), `failure` (outcome). The page shows "Failed here?" before `failure.title`. Write the result in the title, not the question.

### `spec:decisions`

ADRs in plain words: what the spec chose, why, and what it dropped. Use it in a decisions section for the ADRs that change what the person approves. The tool adds a compact list of every other ADR, so do not explain each ADR. When no ADR needs an explanation, write `[]` to show only the list.

```spec:decisions
- adr: ADR-002
  title: The rewind is final
  chosen: The rewind applies at once and has no undo.
  why: An undo state would show in every screen, the API and the CLI.
  dropped:
    - { text: Undo and redo until the next message, why: It adds a third state, "rewind pending". }
```

Fields: `adr`, `title`, `chosen`, `why`, `dropped` (`text`, `why`). Each `adr` must have a file in `adrs/`.

### `spec:tabs`

Code samples in tabs. Use it to show the same operation on two or more surfaces, such as CLI, API and agent tools. Keep each sample to a few lines. Do not use it for a full reference.

```spec:tabs
- label: CLI
  code: |
    compozy session checkpoints sess-a1b2c3d4
  text: Lists the checkpoints.
- label: Agent
  code: |
    compozy__session_checkpoints { "session_id": "sess-a1b2c3d4" }
```

Fields: `label`, `code`, `text`. Use at most 8 tabs.

### `spec:callout`

One highlighted note. Use it for one consequence that the reader must not miss. Use at most one in a section.

```spec:callout
tone: warn
title: Sessions in the same folder
text: Only the conversation returns. Each session needs its own worktree to restore files.
```

Fields: `tone`, `title`, `text`.

### `spec:excluded`

Items out of scope, each with an optional reason. Put it in `scope`.

```spec:excluded
- { icon: ban, text: Undo a rewind, why: The rewind is final. }
- { icon: ban, text: Restore files in projects without Git }
```

Fields: `icon`, `text`, `why`.

### `spec:confirm`

Points the reader must check before approval. Each point links to the section that explains it. Put it in `confirm`. These points are your reading of the spec, not text of the spec.

```spec:confirm
- title: There is no undo
  text: A person who goes back one message too far loses that part of the conversation.
  section: decisions
```

Fields: `title`, `text`, `section` (a section ID of this page).

### `spec:delivery`

Plain names for the slices of `_slices.md`. The tool draws the slice road with waves, dependencies and tests. Put it in `delivery`. `milestone` marks what works after that slice. A slice without a label shows its clipped scope.

```spec:delivery
- { slice: S1, label: Go back in the conversation, milestone: You can rewind the conversation without the screen. }
- { slice: S2, label: Copy the files }
```

Fields: `slice` (an ID of `_slices.md`), `label`, `milestone`.

## Icons

The page embeds a fixed set of Lucide icons. Use only these names. The list must match `KnownIcon` in `overview/icons.go`.

<!-- icon-list -->

`arrow-right`, `arrow-up`, `arrow-left-right`, `ban`, `bell`, `bot`, `braces`, `calendar`, `camera`, `check`, `circle-check`, `circle-x`, `clock`, `cloud`, `code`, `cpu`, `database`, `eye`, `eye-off`, `file`, `file-text`, `files`, `flag`, `folder`, `folder-git-2`, `folder-open`, `gauge`, `git-branch`, `git-commit-horizontal`, `git-merge`, `git-pull-request`, `globe`, `hard-drive`, `history`, `inbox`, `info`, `key-round`, `layers`, `link`, `list-checks`, `lock`, `lock-open`, `message-square`, `minus`, `monitor`, `mouse-pointer-2`, `network`, `package`, `pause`, `pencil`, `play`, `plus`, `puzzle`, `redo-2`, `refresh-cw`, `rotate-ccw`, `search`, `server`, `settings-2`, `shield-alert`, `shield-check`, `sparkles`, `terminal`, `timer`, `trash-2`, `triangle-alert`, `undo-2`, `user`, `users`, `weight`, `workflow`, `x`, `zap`
<!-- /icon-list -->
