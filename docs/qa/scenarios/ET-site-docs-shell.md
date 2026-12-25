---
id: ET-site-docs-shell
area: ET
title: Docs shell moves between sections, reads a page beside its outline, and searches every page
persona: Dora
journey: J-evaluate-compozy-beta
expected: The docs header shows the seven groups of content/docs/meta.json as section tabs with page counts and selects the current page's tab. The sidebar lists only the current section, expanded to the current page with the lit marker; on mobile it opens from the header button as a drawer. /docs matches the docs draft home (search, install command, first-run commands, the three paths, the numbered section map, then the prose). A docs page matches the tutorial, concept, hub, workflow, reference, config and short states: breadcrumb, title, description, facts, page actions (Copy as Markdown), prose, "On this page" with the beam, previous/next. Numbered "## N." headings render as steps, one-line shell commands as a prompt line with copy, and the MDX blocks as redrawn in the draft. ⌘K or the search field opens the palette with results grouped by section, a section filter, keyboard navigation and Escape to close; results include page bodies. Hash anchors land below the fixed header.
entry_points: compozy.com /docs; /docs/getting-started/installation; /docs/loops; a page with Mermaid and Workflow blocks; ⌘K palette; draft web/src/drafts/docs (states home, tutorial, concept, hub, workflow, reference, config, short, search; the mobile drawer is walked at 390)
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/walk.jsonl; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/home-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/home-1440-draft.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/tutorial-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/concept-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/hub-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/workflow-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/reference-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/config-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/short-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/search-open-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/search-error-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/mermaid-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-shell/workflow-390-site.jpg
last_report: docs/qa/reports/2026-11-10-site-redesign-r4.md
overlaps: ET-site-docs-single-tree-ia; ET-site-docs-search-context; ET-site-docs-first-session; ET-site-docs-reference-pages; ET-site-docs-sdk-reference
---

E2E-006 of the site redesign spec, stories US-011, US-012, US-013 and US-016. This shell replaced the Fumadocs notebook chrome; the OpenDesign sidebar, masthead and typography contracts it superseded are recorded in their own scenario files as history.

Walk at 1440×900 and 390×844 on `next start` in the dark theme, comparing each state with its approved draft in `web/src/drafts/` (gallery render URL `/__proto/render/<slug>?chrome=0&state=<state>&theme=dark`). Record console errors (none expected besides the `/_vercel/*` 404s outside Vercel), horizontal overflow (must be 0) and every deviation from the draft.

QA impact 2026-11-10 (review fixes R3, R4): the sidebar lives in the docs layout, so opened folders and its scroll position survive navigation within a section; a folder with a landing page is a real link plus a separate toggle; a drawer left open closes when the viewport reaches `lg`; the current section tab is scrolled into view on narrow screens; "On this page" scrolls its own rail and marks the last heading at the end of the page. A failed search shows "Search is unavailable right now." with Try again and is not cached. Enter opens the highlighted result, also right after a section filter changes the results.

QA result 2026-11-10 (R4 walk, `next start`, 1440 and 390, dark): pass. Seven section tabs with counts, the current one selected and visible at 390; the sidebar lists only the current section and marks the current page; a folder opened and the rail scrolled to 216px both persisted after navigating to `/docs/loops/catalog/`; all nine draft states render without overflow (the draft itself overflows on hub and config at 390); masthead breadcrumb, numbered steps, prompt lines with copy, Copy as Markdown (the page's Markdown), previous/next; Mermaid renders; anchors and a hard-loaded `#state-machine` land under the header. The ⌘K palette groups results by section, filters by section, moves with the arrow keys, finds body text, closes on Escape, and shows the error state and recovers on Try again (route answered 500, then served). Defects fixed during the walk: after a section filter no result stayed selected, so Enter did nothing (now 6 of 6 runs open the first result); a Mermaid caption showed literal backticks.

QA impact 2026-12-24: the sidebar no longer loads every page that it lists. It loads a page when the pointer or the keyboard focus reaches its link. Walk a section with many pages: the network panel shows no request per visible link, a click still opens the page at once, and the opened folders and the scroll position stay.

QA impact 2026-12-24 (first-run commands): the panel on `/docs/` lists `compozy daemon start`, `compozy account login` and `compozy session new --agent general --name first-run`. Run the three commands in that order on a new install, in a folder that is not registered, and check that the session starts.

QA impact 2026-12-25 (rows, wide code and headings): a page now sends less navigation data, and the sidebar must look and behave as before. Walk at 1440 and 390, in English and Portuguese:

1. Open a folder that has a landing page and a folder that has none. Go to another page of the section. Both folders stay open, and the breadcrumb names them.
2. Read the page count of each sidebar group and the prompt that **Open in ChatGPT** and **Open in Claude** write. Both are in the language of the page.
3. At 390, press Tab in a page with a long command and a wide table, such as `/docs/configuration/config-toml`. Each box that scrolls sideways takes the focus with a visible ring, and the arrow keys scroll it. A short command takes no focus.
4. Open `/docs/migration`. The page has one title.
5. Open `/docs` and `/docs/examples/morning-briefing-job`. The line beside the steps keeps its place, and a screen reader reads a list of steps.

QA impact 2026-12-25 (search keys): the search fields of the docs show `⌘K` on macOS and `Ctrl K` on Windows and Linux. Open `/docs/` on Windows or Linux, read the two search fields, and press Ctrl+K.

Follow the legal links in English and Brazilian Portuguese. In Privacy, distinguish public site metrics from cloud sign-in cookies.
Read the Vercel and GitHub entries and open both analytics policy links.
In Terms, confirm the offline clause remains visible and the removed status URL is absent.
