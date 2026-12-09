---
id: ET-transcript-components
area: ET
title: Author and use an extension transcript component
persona: Ada
journey: J-extension-agent-authoring
expected: A code-first extension can declare and bind a component and return a validated TranscriptBlock v1.
entry_points: `compozy extension init`; `compozy extension build`; `compozy extension validate`
qa_status: pending
---

## Author a static renderer

1. Scaffold one extension with `transcript-component-ts` and one with `transcript-component-go`.
2. Install the TypeScript scaffold's dependencies and build and validate both extensions.
3. Confirm each generated manifest declares `transcript.component_provider`, a floor of 0.9.0
   or higher, the `issue_card` component with `args = ["id"]`, and its binding to `get_issue`.
4. Request the issue card with `{"id":"ENG-142"}` once the preview surface is available.
   Confirm the result is a v1 card titled `ENG-142` with an `Open` badge.
5. Repeat with `{"id":142}`. Confirm the render request reports `component_props_invalid`.

The integrated QA walk owns verification of this scenario. IT-019 covers the Go scaffold
through the real extension runtime.
