---
id: ET-files-app
area: ET
title: Browse a project in the Files app with project and root pickers
persona: Dora
journey: J-operate-desktop-shell
expected: The dock shows Files right after Agents; the dock, the palette's "Open project files", every project menu's "Open files" (session list group header, Kanban swimlane, overview tile, Settings project row, menubar project row), a transcript path and Changes' "Open in Files" all open or focus one Files window per project (from a session, as a tab of its frame, at the file and line); the head reads Files then the pickers, and the tab names the open file; the root picker switches between the project root and ready worktrees; the project switcher lists live projects; a removed worktree root shows the unavailable state with "Switch to project root"; Markdown, SVG, CSV/TSV, HTML, Mermaid and notebooks open rendered with Source / Preview / Split one click (or Cmd/Ctrl+Shift+V) apart and the mode remembered per kind, while PDF, video, audio and images over 5 MB play or draw from the daemon's raw-bytes route; an HTML file on this computer runs as an isolated live page that loads again when a file it uses changes, and is static with a note on a remote computer; files stay open in tabs with Back, Forward and a start view; the tree has a filter over unopened folders, Show ignored and Show changed only; the tree, Git status and open file refresh on focus and at the end of a turn; Add to chat and a drag from the tree fill a session composer and never send.
entry_points: OS dock Files; command palette Open project files; project menu Open files (sessions rail group header, Kanban swimlane header, overview tile, Settings project row, menubar project row); transcript file path plain click; Review panel Changes Open in Files; /files/<workspace_id>; Files tree row menu and View options; viewer header path and More actions; HTML preview toolbar; Files tab strip; Add to chat (tree row menu, viewer menu, selected lines, drag to a composer)
qa_status: pending
bug_ids: BUG-20261107-files-root-internal-workspace-id
fix_status: fixed
retest_status: pending
fix_commits: c5d1d54a6
evidence: lab compozy-file-explorer-integration-20261107-073905-206925 (qa-artifacts/qa/journey-log.jsonl, screenshots/A01–A07)
last_report: docs/qa/reports/2026-11-07-file-explorer-integration.md
overlaps: ET-transcript-paths-files-app; ET-files-search
---

Introduced by the file-explorer spec (US-002; `_uiux.md` S6, S10). Walk it with two registered
projects, one of them a git repository with a ready worktree.

Walk:

1. The dock order runs … Agents, **Files**, Tasks …. Click Files: a Files window opens on the active
   (or remembered) project. The topbar shows the project switcher and the root picker, with the
   branch.
2. Open the root picker: it lists **Project root** and every ready worktree with its branch. Choose
   the worktree: the tree re-roots and the branch label changes.
3. Click Files in the dock again: the same window gets focus, still on the worktree root (one
   window per project).
4. Open the project switcher: it lists live projects only.
5. Close the window. In the command palette, run **Open project files**: exactly one Files window
   opens.
6. Group the sessions rail by project (View options › Group by › Project). Right-click a project's
   group header and choose **Open files**: that project's Files window opens.
7. With the Files window on a worktree root, remove the worktree (`compozy worktree remove`) and
   reload. The window shows the root-unavailable state; **Switch to project root** returns to the
   checkout.
8. From a session, a transcript path's plain click and Changes' **Open in Files** open the project's
   Files window as a tab of the session's frame on the session root, at the file and line, or
   retarget the existing one (see `ET-transcript-paths-files-app` steps 2 and 3).
9. Deep, long paths (#1480): open a file six levels deep with **Open in Files** and check the tree
   at the default width and in a narrow window. Long names truncate behind one clean "…" with
   their extension, a single-child chain shows as one `proto / review` row that reveals through,
   one click on a folder whose only child is a folder opens both, and hovering a row shows its full
   path.
10. Previews (#1605): open `docs/guide.md` (or any Markdown with a table, a Mermaid block, a
    relative link and a relative image). It opens in **Preview**: headings, the table and the
    diagram render, frontmatter shows as a YAML block, the relative image loads, and the relative
    link opens that file in the same window. **Source** shows the raw text; **Split** shows both
    side by side; Cmd/Ctrl+Shift+V flips Source and Preview, and Cmd/Ctrl+F in Preview switches to
    Source with Find open. Close and reopen a Markdown file: the last mode is kept. A file opened at
    a line (Search, Go to file with `:line`, a transcript path) opens in Source at that line.
11. Repeat Preview for a `.csv`/`.tsv` (table with a sticky header and row numbers), an `.svg`
    (image; Source shows the markup), a `.mmd` diagram and an `.ipynb` notebook (cells, prompts and
    saved outputs). A Markdown file over 1 MB shows only Source with the truncation note. Steps 14–16
    own `.html`.
12. Open a `.pdf` (pages render and scroll), an `.mp4`/`.webm` (plays and seeks), an `.mp3` and an
    image larger than 5 MB: each streams from the daemon. Repeat one from a paired device. A `.env`
    stays gated: its raw route answers 403.
13. Open a Markdown file under a long directory path and narrow the viewer to 240 px. The filename
    takes priority over the directory. Hover the path to read it in full. Tab through the mode
    switch and file actions and check that none are clipped. Widen the viewer and check that the
    controls return to a single row when there is room.
14. HTML live preview: on this computer, open `report/index.html` with a relative script, style and
    image, a `fetch("./data.json")`, a form and a `localStorage` write. The page runs and all of them
    work. Reload the preview: the stored value is gone. A `/app.css` URL and a `fetch` of a file above
    the page's folder do not load. Change the page width (Fit, 390, 768, 1280), then open another HTML
    file: the width is kept. A width above the pane shows a percentage. **Open preview in browser**
    opens the same page in a browser tab. Click a link to another site, with and without
    `target="_blank"`, and with Cmd/Ctrl: it opens once in the browser and the page stays. A page that
    calls `window.open` from a timer opens nothing. Repeat both in the desktop app, and there click two
    different links a little more than one second apart: both open. Within five seconds of a click in the
    app itself, such as the one that opens the file, a link shows one toast with the host, and **Open**
    opens it.
15. HTML reload: with the page open, change its style, script and data file on disk, one at a time,
    from a session of the same root. At the end of the turn the page loads again and the old page
    stays on screen until the new one is ready. Change a file that the page does not use: the page
    keeps its state. Change a file outside a session and return to the window: the page loads again.
    With the window left alone, the check runs within five minutes.
16. HTML limits: with focus inside the page, app shortcuts and the side mouse buttons do nothing.
    Click outside the page and they work again. An HTML file over 1 MB shows Source only, and
    **Open preview in browser** in its menu opens the page. Open an HTML file of a project on a remote
    computer: the note reads "Scripts are off here. This is a static preview.", no script runs, and a
    link to another project file opens it in Files.
17. Tabs: click file A, then file B: B replaces A and no strip shows. Double-click A, then click B:
    the strip shows A kept and B in italics. **Open in new tab** exists in the tree row menu only.
    Scroll A, go to B and return: A keeps its place. Close with the tab menu (**Close tab**, **Close
    other tabs**, **Close all tabs**) and with Cmd/Ctrl+W, which closes the window only when fewer
    than two files are open. Delete an open file on disk: its tab says "File not found". Open a 21st
    kept file: the first tab in the row leaves.
18. History: open three files, then use Back, Forward, Cmd/Ctrl+[ and ], and the side mouse buttons.
    Each root has its own history, and a page reload clears it.
19. Start view: close all files. The window offers **Go to file…**, **Recent files** and **Changed
    files**, with at most six files in each list. In a root with neither, it says "Select a file".
20. Tree: type in **Filter files** the name of a file inside a folder that was never opened: the row
    shows after a short pause. Turn off **Show ignored** and turn on **Show changed only** in **View
    options**: the icon marks that rows are hidden. Reload the page: Show ignored and the expanded
    folders persist, and Show changed only is off. **Collapse all** closes the tree.
    In **Search**, Collapse all is not there and the other two buttons stay in place.
21. Refresh: with Files beside a session of the same root, ask the agent to edit the open file and
    create another. At the end of the turn the tree, the Git letters and the viewer update without
    **Refresh**. Edit a file outside a session and return to the window: it updates. A playing video
    does not restart.
    Scroll a PDF to its last page and end a turn that does not change it: the page stays and the
    Network panel shows no new request for the PDF. Let a turn write the PDF again: the new version
    takes the place of the old one at the same scroll. **Refresh** always loads it again.
    Put another tab over Files, let a turn end and switch to another app and back: the Network panel
    shows no Files request, also after more than 30 seconds. Create a file in a Terminal tab and go
    back to the Files tab: the file is there after one refresh. Open Files windows of three projects
    in one split and return to the app: each of the three refreshes. Make the listing request fail
    (block `files/entries` in the Network panel) and return to the window: the tree keeps its rows
    and scroll, with "Couldn't refresh the files. Showing the last loaded list." under it. Unblock the
    request and return again: the note goes away.
22. Viewer: click a folder in the header path (the tree reveals it) and the file name (it copies the
    relative path). Press Alt+Z (wrap, kept for every file) and Ctrl+G (`120:8`; from Preview it
    changes to Source). Zoom an image with the buttons, Cmd/Ctrl+wheel, `+`, `-` and `0`, and drag it.
23. File menu copy and exits: copy the relative path, absolute path, name, path with line and
    contents, and use **Download**. Repeat the path copies with Cmd/Ctrl+Alt+C and
    Cmd/Ctrl+Alt+Shift+C on a focused row. A `.env` offers no **Copy contents** and no **Download**.
    A binary file offers **Download**.
24. Add to chat target: from a session, open a transcript path and choose **Add to chat** in the file
    menu. The mention goes after the draft of that session, the session shows, a toast names it, and
    nothing is sent. Repeat with Files in its own desktop tab: the last used session window of the
    project gets the file. With no session window, **Add to a session** lists recent sessions and
    **New session**. A side chat and a session that takes no prompt are never the target.
25. Add to chat content: a file inside the session's folder becomes a mention. A file of another
    worktree or project becomes its absolute path. Select lines 12–20 with the mouse and choose **Add
    to chat** beside the selection: the composer gets `path:12-20` and a code block of whole lines.
    More than 8 KB of lines ends with `…`. Drag a row to the composer: the overlay reads "Drop to add
    to chat". A drag to a session on another computer shows "This file is on another computer."
26. Keyboard reading: open a long source file, a long `.csv` and a `.pdf` in turn. Press Tab until the
    ring shows around the content. The arrow keys, Page Up, Page Down, Home and End scroll it. A click
    in the content shows no ring. While a large PDF loads, the pane holds the place of its first page.
    In a notebook with a failed cell, the name of the error reads clearly on its tint in both themes.

Saved state (localStorage), all on this browser only:

- `compozy:files:v1:<workspace_id>`, or `compozy:files:v1:<computer_id>:<workspace_id>` for a remote
  computer: `{worktreeId, path, roots}`. `roots` is keyed by worktree id, with an empty key for the
  project root. Each root holds `tabs` of `{path, line?, column?, scrollTop?, kept}`. A record of an
  earlier release, with only `worktreeId` and `path`, still opens its root and file.
- `compozy:files:tree:v1`: `byRoot`, with `expanded` (at most 50 folders) and `showIgnored`, for 20
  roots.
- `compozy:files:viewer-mode:v1`: the view mode per preview kind, and `htmlWidth`.
- `compozy:files:viewer-wrap:v1`: `wrap`.

Owning automated coverage: web `app-registry.test.ts` (UT-045, UT-046), `files-app-window.test.tsx`
(UT-047, US-002.AC-6), `files-place.test.ts` (tabs, history and saved state),
`files-add-to-chat.test.tsx`, `file-reference.test.ts`, `file-tree-paths.test.ts`,
`file-viewer-pane.test.tsx` (Preview suite, #1605), `os-dock.test.tsx`, `session-list.test.tsx`; Go `provider_test.go` (palette
command) and `TestWindowManagerCrossPartitionRetirement` (IT-012); `web/e2e/__tests__/files-explorer.spec.ts`
E2E-002. Server `file_previews_test.go` owns the preview URL, its isolation and its revision, and
`TestRemoteOperatorRoutes` owns the refusal over a remote computer.

QA impact 2026-12-23 (Files app UX): step 11 lost its `.html` part, steps 14–25 are new, and the saved
state changed shape. The status stays `pending`: nobody walked steps 14–25. Steps 1, 2, 8, 10, 12 and 13 need
a new walk, because the tree head, the viewer header and the window's saved state changed.

QA impact 2026-12-24: step 26 is new and is not walked. In step 20, **Show changed only** in a clean root
shows "No changed files" at the top of the tree, and no file row stays behind it.

## Walk 2026-11-07

Same lab and build as `ET-transcript-paths-files-app` (integration `410a3566e`, fix `c5d1d54a6`), with
projects `lab-project` (worktree `feature-lab`) and `bulk-project`.

| Step | Result | Evidence |
| --- | --- | --- |
| 1 Dock order and open | pass | Dock "Terminal · Agents · Files · Tasks"; root `lab-project · feat/review` (`A01-files-app.png`) |
| 2 Root picker | pass | Options "Project root" and "calm-badger feature-lab"; re-rooted to `feature-lab` (`A02-worktree-root.png`, `A02b-root-picker.png`) |
| 3 One window per project | pass | One window, root kept on `feature-lab` |
| 4 Project switcher | pass | Lists `bulk-project` and `lab-project` (`A04-project-switcher.png`) |
| 5 Palette | pass | "Open project files" opened one window (`A05-palette.png`) |
| 6 Project context menu | pass | **Open files** opened the `bulk-project` window (`A06-context-menu.png`, `A06b-bulk-files.png`) |
| 7 Removed worktree | pass | Root unavailable, then Switch to project root restored `feat/review` (`A07-root-unavailable.png`) |
| 8 Open in Files window | pass after fix | See `ET-transcript-paths-files-app` step 8 and BUG-20261107-files-root-internal-workspace-id |
| 9 Deep paths (2026-11-10, #1480) | pass | Lab `compozy-issue-1480-file-tree-20261111-001512-265025`, fix `d12f6acbb`: before `admuustomer-detail`, `:payment-methods` (`05-files-tree-before-default.png`, `07-files-tree-before-narrow.png`); after `admin-billing…ustomer-detail`, revealed `admin-billing-subscri…tsx` under `proto / review` (`06-files-tree-after-default.png`, `08-files-tree-after-narrow.png`) |

### Narrow previews

In a 320px pane, scroll a wide CSV horizontally and down. Row numbers and the header must stay
visible and match each cell. Open a notebook in the same pane. The prompt sits above the code,
markdown uses the pane width, and long code scrolls inside its cell. Widen the pane and check that
prompts return to the gutter and saved output stays with the matching cell.

Reduce the tree to its minimum width. Read the project and branch on separate lines and reach the
tree actions. In the root picker check a long worktree branch. Use Go to file in a short pane with
two identically named recent files from different folders. Read the parent paths and navigate to
the last result with the keyboard. Check narrow Markdown and Mermaid previews use the available width.

### Literal percent names

1. Create three files named `100%.txt`, `new%20file` and `new file`. Give them different text.
2. Find each file in the tree and search. Open each preview and verify the exact text.
