# `_overview.md` format

`_overview.md` is the authored source of the spec page. The `ext__spec_cycle__render_overview` tool joins it with the spec files and writes `_overview.html` next to it.

````markdown
---
title: Go back in a session
summary: You pick an old message and return to the point before it.
lang: en
---

```spec:facts
- { icon: undo-2, tone: good, title: The conversation returns, text: Later turns leave. }
```

# Understand

## The problem {#problem source="_spec.md#overview"}

Prose in Markdown.

```spec:compare
rows:
  - { before: You must send a replacement., after: You discard without a new message. }
```
````

- Frontmatter keys: `title`, `summary`, `lang`. All are required.
- Blocks before the first H1 are the lead of the page.
- Each H1 is a group of the table of contents. Each H2 is a section. H3 and deeper are prose.
- Each H2 has an `{#id source="..."}` attribute. `source` is a space-separated list of paths in the spec directory, each with an optional heading anchor. The tool rejects a missing file or heading.
- Required section IDs: `problem`, `change`, `scope`, `delivery`, `confirm`. Other sections are free.
- A component is a fenced block with a `spec:<kind>` info string and a YAML body. Unknown kinds and keys are errors.
- Text values accept inline Markdown. Raw HTML is shown as text.
- `tone` is `good`, `bad`, `warn` or absent.
- Every cited `US-`, `UT-`, `IT-`, `E2E-` and `ADR-` ID must exist in the spec files.
- Do not write counts, dependencies, test totals or the ADR list. The tool reads them from the spec.
