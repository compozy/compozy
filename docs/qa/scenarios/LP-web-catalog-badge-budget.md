---
id: LP-web-catalog-badge-budget
area: LP
title: Loops catalog enforces the badge budget and states one facts line
persona: Dora
journey: J-05
expected: Catalog rows and cards carry no source, cap, category, or best pills — the only chip is the state `LoopStatusMark` (glyph + word), which survives every viewport width. Category leads a single shared facts line (identical in rows and cards) that may add "Asks you before finishing" and ends with a sans "Last run <relative Time>" (the run id is a hover title only); inputs, the round cap, and `best` stay off the catalog. Cards carry no success-rate stat; rows show "N% success" above "N runs this month", and "—" above "No runs this month" for an idle loop. Group headers read server facet counts (falling back to the loaded length), card descriptions clamp to two lines, the lede is `LoopPageLede` with the closing hairline, a zero-loop project keeps the page heading with the single roster empty state, and the row Run button promotes to accent on hover.
entry_points: web /loops
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits: 65a689f8
evidence:
last_report:
overlaps: LP-delete-custom-loop
---

Added by the loops visual-contract parity pass (2026-08-14, commits 7f204c11..9a694ff2). Walk needs a workspace with built-in + custom loops and at least one loop with a finished run (recency + best segments); deferred to the next seeded QA cycle — component suites (`loop-catalog.test.tsx`, `loop-catalog.test.ts`) and the catalog stories are green at 9a694ff2.

### Catalog in a split window

On a wide desktop, resize just the Loops window. Cards use one, two or three columns as available space changes. In Rows, check the success rate and monthly run count at 800 px and again at 320 px. At narrow widths the status and Run button stay together below the name and facts, with activity wrapping onto its own line. Check both loading layouts, then tab from the link to Run in both views. Focus stays visible and the Run button's accessible description identifies the Loop. Activating it must leave the detail link untouched.

QA impact 2026-12-24: the row rate now says what it measures, and the status, the rate and Run line up
down the list. Not walked. Compare rows with different statuses and run counts at 800px and 1440px, in
English and Portuguese.
