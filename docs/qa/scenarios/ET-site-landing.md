---
id: ET-site-landing
area: ET
title: The compozy.com landing matches the approved draft on live numbers
persona: Dora
journey: J-evaluate-compozy-beta
expected: / renders the approved landing draft section for section and in order at 1440 and 390 inside the shared floating header (logo, Docs, Marketplace, Blog, Changelog, Download, star button; compacts on scroll with the progress hairline; links in a menu below md) and the one-line footer. The hero equals the COPY.md Hero Lock. Star count, release count and provider count come from live site data, never the draft constants; an unavailable GitHub count hides its number instead of inventing one. The install tabs offer the desktop download and every terminal method with copy.
entry_points: compozy.com /; draft web/src/drafts/landing (state default)
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: .compozy/tasks/site-redesign/qa/R4/ET-site-landing/walk.jsonl; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/outline-1440.json; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/outline-390.json; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/default-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/default-1440-draft.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/default-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/default-390-draft.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/nojs-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/nojs-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/reduced-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/reduced-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-landing/menu-open-390-site.jpg
last_report: docs/qa/reports/2026-11-10-site-redesign-r4.md
overlaps: REL-os-landing-proof; ET-site-download
---

E2E-001 of the site redesign spec (`.compozy/tasks/site-redesign/_tests.md`), stories US-001 and US-003.

Walk at 1440×900 and 390×844 on `next start` in the dark theme, comparing each state with its approved draft in `web/src/drafts/` (gallery render URL `/__proto/render/<slug>?chrome=0&state=<state>&theme=dark`). Record console errors (none expected besides the `/_vercel/*` 404s outside Vercel), horizontal overflow (must be 0) and every deviation from the draft. Reduced motion must keep every section readable.

Also check that the current section is marked with `aria-current="page"` on every marketing route and that each header and footer link navigates to its real route.

QA impact 2026-11-10 (review fixes R1–R4): the hero above the fold is visible in the served HTML (no JavaScript, reduced motion) and animates in once; images below the fold load lazily (4 image requests before the first scroll at 1440 and 390). The releases stat counts every published release (betas included) and the provider count is in the HTML; a count-up starts from zero only for a stat that is still below the fold at hydration. The install section lists three steps: pick a provider (`compozy install`), start the daemon, open a session. Copy buttons show Copied or Copy failed and return to idle.

QA result 2026-11-10 (R4 walk, `next start` on the production build, 1440×900 and 390×844, dark): partial. Held: section order and headings equal the draft outline at both widths; header links, `aria-current="page"` on every marketing route, compaction with the progress hairline, the menu below md (Escape closes it) and the one-line footer; the hero equals the COPY.md Hero Lock; provider count 15 and release count 78 come from live data (the release count is baked into the build HTML), the star count shows a dash when the anonymous GitHub call is refused; every install tab copies exactly the command shown; no overflow and no console error besides the documented noise. Two draft deviations are deliberate: the Supervise panels keep their height below `lg` (the draft collapses them to empty rows through `basis-0` in a column), and the install section has the three steps above. Not verified: the comparison table still shows "to verify" cells and a literal `<date>` that wait on the owner's decision; the landing cannot be marked passed until that content lands. Defects fixed during the walk: release count baked as a dash by local Turbo builds (token not passed through), face chips 5px taller than the draft. See the dated report.

QA result 2026-11-10 (comparison table filled, dev server at 1440 and 390, dark): pass. Every competitor cell carries a verdict taken from that product's public documentation, checked on November 10, 2026: Synara (trysynara.com/docs), T3 Code (github.com/pingdotgg/t3code docs), Hermes Agent (hermes-agent.nousresearch.com/docs) and OpenClaw (docs.openclaw.ai); each verdict's reason is recorded beside `COMPARE_VERDICTS` in `packages/site/components/landing/content.ts`, and the source page of every cell is in `.compozy/tasks/site-redesign/qa/R6/comparison/sources.md`. "Partial" is defined under the table; the footnote names the date and links each product's docs. The DIY stack column is a stated judgment, not a documented product. No "to verify" cell or `<date>` remains; the six CompozyOS checks settle; no overflow and no console error at either width (the table scrolls sideways at 390, as in the draft). Evidence: `.compozy/tasks/site-redesign/qa/R6/comparison/compare-{1440,390}.jpg`.

### Session labels

1. Open `/` at 1440 × 900 and 390 × 844. Find **Session labels** between **Supervise** and **Orchestrate**.
2. Check that **Kanban** starts with two sessions in **Urgent** and two in **High**.
3. At mobile width, press Tab from the **Kanban** tab. Check that the board has visible focus.
   Press the right arrow key to reach **High**. The page must keep its horizontal position.
4. Select **List**. Check the priority and area labels on all four sessions.
5. On desktop, check that the picker shows **Urgent** and **Web** beside the list.
6. Press the right arrow key. **Filter** must show only the sign-in and payment sessions.
7. Press the right arrow key again. Check that **Kanban** returns with one visible panel.
8. Reload with reduced motion. Check that the heading and tabs remain visible without hydration errors.

QA impact 2026-12-24: the star count of the header comes from `/api/github-stars/` on the site, not from `api.github.com` in the browser. Check that the number shows on the landing and on a docs page, and that the header has no number when that route answers with an error.

QA impact 2026-12-24 (landing facts): the comparison table was checked again on December 24, 2026. Each competitor cell in `packages/site/components/landing/content.ts` holds its value and the page that documents it, and the footnote shows that date. The feature tabs end with **Projects**, **Profiles** and **Remote access**. **Remote access** has no capture: the window shows an icon and one sentence. **And the details** starts with **Browser**. At 1440 and 390, in English and Portuguese:

1. Open five cells of the table and compare them with their source page.
2. Select **Remote access**. Check that the window keeps its size, that the sentence fits above the tab list, and that the change from and to a capture fades.
3. Wait on the tabs without a click. Check that they advance through **Remote access** to **Sessions**.

QA impact 2026-12-24 (download button): the hero and the **Desktop** install tab say **Download CompozyOS** (**Baixar o CompozyOS**) on every platform, and the line under the hero button names the desktop app and the CLI for macOS, Linux and Windows. Open the landing on Windows or Linux, select the button and check that `/download` offers the file for that platform.

QA impact 2026-12-25 (accessibility): the hero window has a pause button beside its progress bars. At 1440 and 390, in English and Portuguese:

1. Select the button with the keyboard. The screens stop, and the button changes to play. Select it again: the screens continue.
2. Reload with reduced motion. One screen shows, and there is no button.
3. Read the comparison table with a screen reader. Each cell names its product and its row. At 390 the table takes the keyboard focus and the arrow keys scroll it.
4. In Portuguese, check that the text of the **Kanban** capture in **Session labels** is in Portuguese.
