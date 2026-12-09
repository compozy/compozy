---
id: ET-transcript-components
area: ET
title: Author and use an extension transcript component
persona: Ada
journey: J-extension-agent-authoring
expected: A bound extension tool can produce a validated component block that remains visible after reopening the session.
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

## Run a tool and reopen its transcript

1. Enable the TypeScript fixture for the session's profile. Start a session with hosted tools, then ask
   the agent to call the fixture's `get_issue` tool for `ENG-142`.
2. Confirm the tool completes with its usual output and the issue card shows `From Fixture`.
   For a provider that omits the tool call ID, confirm the card appears as a standalone row in that turn.
3. Reopen the session and confirm the same card is visible. Repeat after disabling the extension.
4. Re-enable the fixture and repeat with a render delay above three seconds. Confirm the tool completes
   and the transcript shows the timeout notice.
5. Repeat with an unbound tool and with a bound tool that returns an error. Confirm both keep their
   ordinary transcript output.
