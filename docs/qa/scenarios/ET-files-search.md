---
id: ET-files-search
area: ET
title: Go to file, search file contents, and find in the open file
persona: Dora
journey: J-14
expected: In the Files app explorer, Cmd/Ctrl+P opens Go to file with daemon-ranked fuzzy matches and `name:line`; Cmd/Ctrl+Shift+F opens the Search pane with grouped results, options, globs, a sensitive-files note and an inline invalid-regex error; a match opens the viewer at its line with Find in file seeded; Cmd/Ctrl+F finds over the whole loaded file only while focus is in the viewer; ↑/↓ in the results keeps stepping matches without moving focus into the find bar; the tree's Filter files also finds files in folders that were never opened; Search in folder opens Search with that folder in files to include.
entry_points: files explorer Go to file button and Cmd/Ctrl+P; Files ↔ Search pane switch and Cmd/Ctrl+Shift+F; viewer Cmd/Ctrl+F find bar; tree Filter files; folder row menu Search in folder
qa_status: pending
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: lab compozy-file-explorer-integration-20261107-073905-206925 (qa-artifacts/qa/journey-log.jsonl, screenshots/S01–S08, notes/api-edges.txt)
last_report: docs/qa/reports/2026-11-07-file-explorer-integration.md
overlaps: ET-files-app; ET-transcript-paths-files-app
---

Introduced by the file-explorer spec (US-013–US-015; `_uiux.md` S11–S13). Walk it in a Files window
(E2E-009–E2E-011 reach the same explorer through a transcript path's Files tab) on a git project with a long file holding one unique word deep
inside, a file with repeated matches, a `.env` and a public `.env.example`.

Walk:

1. Focus the explorer and press Cmd/Ctrl+P. Type a fuzzy query (`lngtxt`): the first row is
   `src/long.txt` with highlighted characters. Enter opens it in the viewer and the tree reveals it.
2. Open Go to file again and type `main.go:12`: the footer reads "Opens at line 12". Enter opens the
   file at line 12. Escape closes the box and returns focus, so explorer shortcuts keep working.
3. Press Cmd/Ctrl+Shift+F: the Search pane opens with focus in the query. A query with matches shows
   "N results in M files", grouped by file.
4. Click a match: the viewer opens at that line, with Find in file seeded with the query and its
   position ("7 of 39").
5. Search a word that appears only in `.env` and `.env.example`: only `.env.example` is listed, and
   the status reads "1 sensitive file not searched".
   Put the word also in `deploy/prod.env` and `home/.aws/credentials`: neither is listed and the
   status reads "3 sensitive files not searched".
6. Open the include/exclude fields and set include `src/**`: only files under `src/` are listed.
7. Turn on **Use regular expression** and type `foo(`: the field is marked invalid and the error
   shows the daemon message inline.
8. Open the long file, focus the viewer, press Cmd/Ctrl+F and type the unique word: "1 of 1",
   scrolled to its line (4800) even though that line was never rendered before.
9. With focus in the tree, Cmd/Ctrl+F does not open the viewer's find bar.
10. Review remediation (2026-11-07): in the Search results, focus a match and press ↓ repeatedly.
    Each step opens the next match in the viewer while focus stays in the results list; the last
    match stays selected at the end, and ↑ steps back.
11. Narrow Search to 180 px and look for text in a file with a long name. Check that the query,
    options and file counts fit. Hover the shortened file name to read the full path. Expand the
    file filters, enter an include pattern, then collapse them. The filter icon keeps the active
    colour until the pattern is cleared. Reopen the fields and confirm Include and Exclude stay labeled.
12. With the viewer at 240 px, step to a match on one of the first lines. The selected row and its
    line number stand out, and the find controls sit above the code without covering the match.
13. In the RTL Files explorer, open the second match in `docs/guide.md`. The controls mirror. The path, `**/*.md` filter, `# File explorer` snippet and source, and `2 of 2` counter read left to right. Enter a Hebrew or Arabic word in Search and Find and check that the caret follows the text direction.
    Focus Find, try Shift+Enter, Enter and Escape, then check an unmatched query and a long query.
    Inspect the active option in the accessibility tree while stepping and after collapsing its file.
14. Repeat in right-to-left mode. At 180px the search options and filter indicator align to the
    left of the strip. At 240px the wrapped viewer actions and Find controls follow reading order.
    Widen the viewer and check that the floating Find bar moves to the top left.
15. In the tree, type part of a file name in **Filter files**. The file is in a folder that was never
    opened. Loaded matches show at once, "Searching other folders…" follows, then the file shows under
    its folders. A text with no match reads "No files match". With **Show changed only** on, the filter
    keeps loaded rows only and reads "No loaded files match". Each of these messages takes the place of
    the tree: no row shows behind it, and Tab does not stop on the tree.
16. Right-click a folder and choose **Search in folder**. Search opens with focus in the query and the
    folder in **files to include**. Results come from that folder only.
17. In a repository, put `Ação concluída` in a file. Start the daemon with launchd or from the desktop
    app, so it has no locale, and search `AÇÃO` without **Match case**. The file is listed.
18. In a folder outside a repository, start the daemon with `LC_ALL=pt_BR.UTF-8` and a Git that has
    translations. A content search lists the files on disk with the "Not a git repository" note. The
    daemon log has no `workspacefiles.git_fallback` warning for that folder.
19. In a repository with 25,000 files or more, run the same search twice. The second search ends in the
    time that `git grep` needs, and "Search stopped after 10 s" does not show.
20. Open a minified file with a line longer than 1,000 characters. The line shows its first 1,000
    characters and a **Show full line** button. Focus the viewer, press Cmd/Ctrl+F and type a word that
    is only past the cut. The line opens in full, and the match is highlighted and scrolled into view.
    With focus in the code, Cmd/Ctrl+F opens the CompozyOS find bar, not a second search panel.

Owning automated coverage: web `use-files-search.test.tsx` (UT-091, UT-092), `search-text.test.ts`
(UT-093), `file-viewer-pane.test.tsx` (UT-094, UT-095), `@compozy/ui` files suites, and
`web/e2e/__tests__/files-explorer.spec.ts` E2E-009–E2E-011; server `TestFileSearch*` and the
`TestDaemonSearchSessionFilesWorktreeBoundIT005` search case.

QA impact 2026-12-28 (`@pierre/diffs` 1.7.3): step 20 is new and is not walked.

QA impact 2026-12-24 (search in every language, cost of a search): steps 17 to 19 are new and are not
walked.

QA impact 2026-12-23 (Files app UX): steps 15 and 16 are new and are not walked. The second step 13 is
now step 14, with no other change.

QA impact 2026-12-24: the last sentence of step 15 is new and is not walked.

## Walk 2026-11-07

Same lab and build as `ET-transcript-paths-files-app` (integration `410a3566e`, fix `c5d1d54a6`), walked in
the `lab-project` Files window.

| Step | Result | Evidence |
| --- | --- | --- |
| 1 Fuzzy Go to file | pass | `lngtxt` → `src/long.txt` (`S01-go-to-file.png`) |
| 2 `name:line` | pass | `main.go:12` opened at line 12 |
| 3 Search pane | pass | "39 results in 1 file" for `TODO marker` (`S03-search.png`) |
| 4 Match → viewer with find | pass | Line 7, find "TODO marker", "7 of 39" (`S04-search-open-match.png`) |
| 5 Sensitive note | pass | Only `.env.example`; "1 sensitive file not searched" (`S05-sensitive-note.png`) |
| 6 Include glob | pass | `src/**` → "117 results in 2 files", all under `src/` (`S06-globs.png`) |
| 7 Invalid regex | pass | Inline: "projectfiles: invalid query: error parsing regexp: missing closing ): `foo(`" (`S07-invalid-regex.png`) |
| 8 Find in file deep line | pass | "1 of 1", active line 4800 (`S08-find-in-file.png`) |
| 9 Cmd/Ctrl+F scope | pass | No find bar with focus in the tree |

The invalid-regex message is the daemon's raw text (S9 residual); the API returns the same message
(`notes/api-edges.txt`).

## Step the matches from the code

QA impact 2026-12-25 (find shortcuts): not walked.

1. Open a file with several matches. Press Cmd+F, type the text, then click a line of the code.
2. Press Cmd+G and Cmd+Shift+G. The counter and the active match move forward and back, and wrap at both ends.
3. Press Ctrl+G on each system. Go to line replaces the find bar.
4. Close the find bar and press Cmd+G in the code. CompozyOS does nothing.
5. Type a word with an input method in **Find**. The Enter that accepts the word does not move the match, and the
   Escape that cancels it does not close the bar.
