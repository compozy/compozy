---
title: Added a one-page overview to every new spec
type: feature
---

A spec from the bundled Spec Cycle extension has many long files. A new spec now also gets
`_overview.html`, one page of about 2,000 words that explains what you approve: the problem, what
changes, the rules, the decisions, what stays out and the delivery order. Read it before you approve
the spec. It opens in the Files app or in a browser with no network.

The agent writes a short `_overview.md` with the new `cy-spec-page` skill, in the language of your
chat. The new `ext__spec_cycle__render_overview` tool checks it, adds counts, slices, tests and
decisions from the spec files, and writes the page. It reports every problem at once with its line
number and changes nothing until the text is correct. The page is a static file. When a spec file
changes after the page text, the next render adds a notice with the changed files.

`cy-create-spec` makes the page before it asks for approval. For an existing spec, ask any session
to use `cy-spec-page`. The spec files stay the authority. No action is required.
