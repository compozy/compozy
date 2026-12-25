---
id: ET-site-docs-search-context
area: ET
title: Distinguish duplicate documentation results by section
persona: Dora
journey: J-evaluate-compozy-beta
expected: Public documentation search results include URL-derived section breadcrumbs, so duplicate titles such as Sessions identify Core concepts, CLI reference, API reference, or protocol implementation guides without opening each result.
entry_points: compozy.com documentation search; Runtime Sessions; CLI session reference; API Sessions; protocol implementation guides
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: .compozy/tasks/site-redesign/qa/R4/ET-site-docs-search-context/walk.jsonl; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-search-context/sessions-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-docs-search-context/sessions-390-site.jpg
last_report: docs/qa/reports/2026-11-10-site-redesign-r4.md
overlaps: ET-compozy-public-brand-navigation
---

QA impact 2026-07-29: documentation search now derives semantic breadcrumbs from route ancestry. The
next QA cycle owns keyboard, visual, and duplicate-title result verification across Runtime,
CLI, API, and Protocol.

QA impact 2026-11-10 (site redesign): search moved to the docs draft's ⌘K palette, which groups results by section and adds a section filter, so duplicate titles stay distinguishable. The old header search input and dialog were deleted. Walk it with ET-site-docs-shell; status reset to untested.

QA result 2026-11-10 (R4 walk, `next start`, 1440 and 390, dark): pass. Searching "sessions" in the ⌘K palette groups results under Core concepts, Automation, Extensibility, Operations and Reference, and each row carries its section path, so the duplicate "Sessions" titles read as "Core concepts", "Reference / API reference" and "Reference / SDK reference". A failed search shows its own error state with Try again (walked with ET-site-docs-shell).

QA correction 2026-11-10 (round-2 review): the R4 walk read each row's `textContent`, which includes text hidden by CSS. At 390 the path column was `display:none`, so the duplicate "Sessions" rows differed only by excerpt and the result above did not hold on phones. Fixed in `d21a9e0e5`: below `sm` each row shows its path on its own line. Re-walked on the dev server at 390 and 1440, reading only rendered text: the Reference rows read "Reference / API reference", "Reference / SDK reference" and "Reference / CLI reference". The same change keeps a section filter from offering the previous answer's rows while the filtered one loads (Enter with a 2.5 s search delay opened `/docs/api/sessions/` under Reference at both widths).

QA impact 2026-12-25 (names first): a page whose name matches the words comes before a page that only mentions them, and one page gives one row. The server prepares the index of a language when the palette opens, and an answer can come from the CDN. Walk in English and Portuguese on https://compozy.com/ after the deployment:

1. Search for `mcp`, `worktree`, `events`, `files`, `terminal`, `hooks` and `vault`. The first row is the main page of that subject.
2. Open the palette with a slow connection and type a word at once. The palette says that it searches, and it shows no "no results" message before the answer.
3. Repeat one search in a second tab. The answer has `x-vercel-cache: HIT`.
4. Search for a word that only the body of a page contains. The palette still lists that page.
