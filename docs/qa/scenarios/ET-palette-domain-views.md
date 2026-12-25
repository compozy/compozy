---
id: ET-palette-domain-views
area: ET
title: Browse any list-bearing domain inside the palette
persona: Sol
journey: J-command-os-from-palette
expected: Every list-bearing domain opens as a palette view with domain-appropriate chips carrying truthful counts, single-select semantics, and one-keystroke clear on zero matches; state badges come from the shared status-tone dictionary and are never color-only. A selected row's detail pane previews metadata and sanitized text without stealing list focus and clears when the row disappears. Form views traverse typed fields in declared order, block invalid submits on the first failing field, and discard values on pop. Grid views navigate in two dimensions with placeholder tiles on failed media. Overflowing lists either scroll everything or state the exact "showing N of M"; a cold-cache open shows loading, never a false empty; vault rows render names and metadata only. Under All projects the Agents and Worktrees sources read their aggregates (`/api/agents/aggregate`, `/api/worktrees?all_workspaces=true`) instead of a per-project fan-out, rows keep their project label (User for no project), and agent and terminal rows of a project open in place bound to that project without switching project (user-layer agents open unbound).
entry_points: Command-K Views group; command palette domain commands (Sessions, Tasks, Loops, Automations, Agents, Extensions, Marketplace, Vault and peers); marketplace Grid view; vault view
qa_status: untested
bug_ids:
fix_status: none
retest_status: untested
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-palette-nested-views; ET-palette-sessions-view-switch; ET-palette-registry-driven-root
---

Minted by command-palette task 11 (planning): task 06 registered a curated view for every
list-bearing domain and added the Detail, Form, and Grid kinds, but existing scenarios own only the
stack semantics (`ET-palette-nested-views`) and the Sessions exemplar
(`ET-palette-sessions-view-switch`) — the generalized domain grammar and the three new kind bodies
had no owner. Persona Sol: the palette's ARIA combobox pattern, keyboard-only reachability, and
never-color-alone state are contract, not polish. Task 12 owns the first walk.

2026-08-23 qa-impact (Profiles): every list-bearing domain view now resolves its rows under one
explicit profile lens, so a domain's counts and chips are per-profile facts rather than
machine-wide ones. Already `untested`, so no reset was needed. Profiles joins the view set with a
dedicated controller rather than the generic domain search — its rows are identities with switch
semantics, so `ET-profile-palette-view` owns it and this row keeps the generic grammar. While
walking, confirm one domain's chip counts differ correctly between two profiles and that a profile
switch with a view open re-fences it instead of showing the previous lens's rows.

2026-08-24 qa-impact (ENG-131): concrete rows now land on identity-bearing detail routes (or the
existing Vault/Extension selection surface) instead of catalog filters. The direct-target walk is
tracked in `ET-palette-direct-entity-routes`; keep this scenario untested until that walk confirms
root and pushed views remain consistent.

Walk (task_11 plan):

1. Open the Tasks view — chips show truthful counts with single-select; pick a chip with zero
   matches: the empty state names the filter and one keystroke clears it; state badges pair glyph
   and label (announceable, never color-only).
2. Reset the session cache, then open Agents (never visited this session) — a loading state
   renders, never a blank treated as empty; rows arrive without a flash.
3. Select a row whose detail contains hostile markdown or HTML (`<script>`, a `javascript:`
   link). The preview shows sanitized or inert text; no script runs and no javascript navigation
   is offered. The preview follows selection while keyboard focus stays in the list; long content
   scrolls the pane independently; delete the selected row from another surface: the pane clears
   instead of showing stale content.
4. Open a Form view — ⇥ traverses fields in declared order; submit with a required field empty:
   the first invalid field focuses with its inline message; Esc/⌫-on-empty pops with values
   discarded; a re-push starts clean.
5. Open the Marketplace Grid — ↓ goes from the search field to the tiles and ↑ in the first row goes
   back; ←→↑↓ move across sections; ⏎ opens the selected tile from the field and from the tiles; a new
   text selects the first tile; a broken image renders a placeholder tile with the title visible. With
   a screen reader, the grid has the name of the view and each arrow key says the selected tile.
6. Open the Vault view — names and metadata only; no secret value appears in rows, previews, or
   match highlights.
7. Push one domain view past its mount cap — the view scrolls virtually or states the exact
   overflow.

Expected evidence: screenshots per kind (tasks chips + empty-with-filter, sanitized hostile
detail, detail pane populated and cleared, form blocked on first invalid field, grid with
placeholder tile, vault names-only), a screen-reader or keyboard-only pass note for the
combobox/2D-navigation contract, and the overflow note at scale.

QA impact 2026-09-17 (issue #653): the palette detail view renders `<Markdown compact>`. Compact keeps
its previous heading sizes, cell padding, and indents, and gains accent-strong underlined links, semibold
emphasis, and a framed table with a tinted, non-wrapping header. Verified in the web Storybook story
`systems-session-components-messagemarkdown--compact` only, which renders the same compact recipe. Not walked: a palette detail containing a table or links
in a live runtime; confirm the framed table scrolls inside the detail pane rather than widening it.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-08 (Automations spec task 07): the Jobs and Triggers web apps merged into one Automations window. Web entry points moved to `/automations` (old `/jobs*` and `/triggers*` links redirect until v0.5.0); walk through the new route. Daemon, CLI and API behavior in this scenario is unchanged.

All-projects AW4 (2026-10-21): reset to untested for the All projects Agents/Worktrees sources and in-place opening of agent and terminal rows.

QA impact 2026-11-13 (issue #1659): Agents and Extensions rows now refresh live. The existing
`cmd_palette.catalog.changed` event (and the stream's reconnect reconcile) also invalidates the agent
lists (project and All projects aggregate) and the extension lists the rows read, so
`compozy extension disable <name>` removes that extension's agent rows and marks its Extensions row
`disabled` within one stream event, palette open or closed, with no reload; `enable` brings both
back. A disabled extension's row detail reads its state (`disabled`), never a health word. Not
walked; covered by the stream and domain-search unit suites. Walk it with the next pass.

QA impact 2026-12-25: not walked. Step 5 is changed. The palette is also changed in these states:

- The text of each row starts at the same distance from the left, on the root, in each view and in the
  action panel. The icon is quiet, and it is brighter on the current row.
- The filter chips have the size of the chips in the Sessions view, and the count is quieter than the name.
- Each command and view shows its own icon. The ⌘ glyph stands only for an icon name that the app does
  not know.
- The footer shows move and open only with a result, or while results load. It shows filters only for a
  view that has chips.
- A group that does not load reads "Couldn’t load {group}." below its name. It is not a row: the arrow
  keys pass it, and the empty state still shows.
- A worktree has a folder with a branch mark. Its branch shows only when it is different from the name.
