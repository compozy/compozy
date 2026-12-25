---
id: ET-spec-overview-page
area: ET
title: Read a spec page before approving a spec
persona: Bruno
journey: J-deliver-through-agents
expected: An agent writes _overview.md with cy-spec-page and ext__spec_cycle__render_overview writes one self-contained _overview.html. The tool reports every problem with its line number and writes nothing on a problem. Facts come from the spec files, unknown facts show as unknown, a stale summary shows an amber notice, and the page opens without script or network in the Files app and in a browser.
entry_points: skill cy-spec-page; skill cy-create-spec; ext__spec_cycle__render_overview; .compozy/tasks/<slug>/_overview.md; .compozy/tasks/<slug>/_overview.html; Files app HTML preview
qa_status: untested
bug_ids:
fix_status:
retest_status:
overlaps: ET-spec-authoring-slices-review; ET-spec-cycle-skill-bundle
---

## Fixture

Use an isolated lab with the bundled `spec-cycle` extension enabled. Register a Git workspace. Copy
one complete spec directory with `_spec.md`, `_user_stories.md`, `_tests.md`, `_slices.md` and
`adrs/` under `.compozy/tasks/`. Start a `general` session in that workspace. Talk to it in
Brazilian Portuguese.

## Walk

1. **Existing spec.** Ask `Use cy-spec-page to make the page for <spec directory>`. Verify the agent
   writes `_overview.md` with `lang: pt-BR`, keeps button labels and commands of the product in
   their original language, and calls `ext__spec_cycle__render_overview` with the absolute
   directory. Verify the reply names the absolute path of `_overview.html` and the summary.
2. **Page.** Open `_overview.html` in the Files app and in a browser with the network off. Verify
   the table of contents, the sections, the links to the spec files and the list of original files.
   Verify the counts of stories and tests, the slice road and the ADR list match the spec files.
   Verify tabs switch with the keyboard and show a focus ring. Read the page at 1440 and 390 px and
   verify nothing overflows.
3. **Problems.** Save a copy of `_overview.md`. Add an unknown component, a section without
   `source`, an unknown icon and a citation of `US-999`. Call the tool. Verify one result lists all
   four problems with line numbers, and that `_overview.html` did not change. Restore the copy.
4. **Unknown facts.** Rename `_tests.md` and render again. Verify the page says the test counts are
   not available and never shows zero. Restore the file.
5. **Stale summary.** Change one line of `_spec.md` and render without a text change. Verify the
   result names `_spec.md`, and the page shows an amber notice with that file. Render with
   `summary_reviewed: true` and verify the notice clears.
6. **Hostile text.** Put `<script>alert(1)</script>` and a `javascript:` link in a prose paragraph
   and a component field. Render. Verify the page shows the text as text and the link is not active.
7. **No tool.** Disable `spec-cycle` and ask for the page again. Verify the agent says that the page
   tool is not available and writes no HTML itself.
