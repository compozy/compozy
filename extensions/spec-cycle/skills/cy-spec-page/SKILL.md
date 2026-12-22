---
name: cy-spec-page
description: Write the `_overview.md` of a spec and render it to `_overview.html`, one visual page that a person reads before approving the spec. Use after you write or change a spec, or when asked to make the page of an existing spec.
---

# Spec Page

A spec has many long files. A person cannot read all of them before approval. The page explains in about 2,000 words what that person approves. You write `_overview.md`. The tool `ext__spec_cycle__render_overview` checks it, adds facts from the spec files, and writes `_overview.html`. You never write HTML. The spec files stay the authority. The page is only for people.

Read `references/overview-format.md` before you write. It gives the page shape, every component, its fields and when to use it.

## Procedure

1. Read the spec files in the spec directory. They are `_spec.md`, `_user_stories.md`, `_dx.md`, `_uiux.md`, `_tests.md`, `_slices.md` and `adrs/`. For an existing page, also read `_overview.md`.
2. Find what the person must understand to approve. That is the problem, the change for the user, the rules that limit it, and the decisions with their costs. It also includes what stays out and the delivery order.
3. Write `_overview.md` in the spec directory. Follow [Selection](#selection) and [Language](#language).
4. Call `ext__spec_cycle__render_overview` with `spec_dir` set to the absolute spec directory.
5. The tool reports all problems in one result, each with a line number. Fix every problem, then call the tool again. Repeat until the tool writes the page.
6. Give the person the path of `_overview.html` and the summary.

When the tool reports a stale summary, it names the spec files that changed after the text was last written or reviewed. Read those changes. If they change something on the page, update `_overview.md` and render again. If they change nothing on the page, render again with `summary_reviewed: true`.

When `_overview.html` exists but its stamp is not valid, the tool writes nothing and reports an error. Compare the summary with the spec files. Update `_overview.md` if necessary. Then render again with `summary_reviewed: true`.

When a later spec change edits the spec files, update the page and render again.

When the tool is not available, say so in one sentence and continue with the spec. Do not write HTML yourself.

## Selection

- Write for a person who knows the product but did not read the spec. Explain what changes for that person and why, in plain words.
- Target about 2,000 authored words for a normal spec. A small spec needs fewer. Do not go above 3,000. The facts that the tool adds do not count.
- Use a component only when it shows the idea better than a paragraph. Use one component for one idea. A section with prose only is good.
- Show the change with a real example from the spec: a real flow, real file names, real limits.
- Keep a technical detail only when it changes the decision, the risk, or what the person sees. Omit table names, migration numbers, lock order, function names, internal packages, test IDs and error codes that do not change the decision.
- Explain only the ADRs that change what the person approves. The tool lists the other ADRs.
- Do not write counts, dependencies, test totals or file lists. The tool reads them from the spec.
- Put your own reading of risks in `confirm`: points that a person can miss, defaults with a cost, and limits that can surprise users. Each point names its section. Do not present your reading as text of the spec.

## Language

- Write `lang` and all page text in the language of the conversation with the person.
- Keep product interface text in the product language: button labels, dialog titles, messages, commands and code. For example, a page in Portuguese for an English product keeps **Rewind to here**.
- Keep common technical terms in their usual form, such as "agent", "worktree" or "commit". Do not translate a product name.
- Use short sentences in the active voice. Use one term for one concept on the whole page.

## Accuracy

- Check each statement against the spec files before you write it. Do not copy an error from an earlier page or from a draft.
- Cite the spec section that supports each page section in `source`.
- When the spec contradicts itself, do not choose. Put the contradiction in `confirm`.
- Do not add a promise, a number or a limit that the spec does not state.
- Copy code samples from the developer experience file with every field that the spec requires. A shortened sample must still work.
- In `spec:phases`, group steps by the failure result that the spec states for them. Check where the state stops being reversible.
- In a flow, show each event on the channel that the spec names. For example, a question to the operator can use a separate path from the shared feed.
- When the spec is a draft, or its review fixes were not reviewed again, say so in `confirm`.

## Delivery

Give each slice in `spec:delivery` a short plain label. Set `milestone` only where a person can use a new result, such as the end of the minimum product.
