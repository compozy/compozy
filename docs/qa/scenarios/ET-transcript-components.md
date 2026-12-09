---
id: ET-transcript-components
area: ET
title: Author and use an extension transcript component
persona: Ada
journey: J-extension-agent-authoring
expected: A bound extension tool can produce a validated component block that remains visible after reopening the session.
entry_points: `compozy extension init`; `compozy extension build`; `compozy extension validate`; `compozy extension components`; `compozy extension component render`
qa_status: pending
---

## Author a static renderer

1. Scaffold one extension with `transcript-component-ts` and one with `transcript-component-go`.
2. Install the TypeScript scaffold's dependencies and build and validate both extensions.
3. Confirm each generated manifest declares `transcript.component_provider`, a floor of 0.9.0
   or higher, the `issue_card` component with `args = ["id"]`, and its binding to `get_issue`.
4. Install and enable the TypeScript extension as `fixture`. Run
   `compozy extension components fixture --json`. Confirm `ext.fixture.issue_card` has
   `Ext_Fixture_IssueCard`, the full bound tool ID, and status `ok`.
5. Run `compozy extension component render ext.fixture.issue_card --props '{"id":"ENG-142"}' --json`.
   Confirm the result is a v1 card titled `ENG-142` with an `Open` badge and that the command
   creates no transcript entry. Repeat using the same props in `@issue.json` and compare the block.
6. Repeat with `{"id":142}`. Confirm exit code 1 and `component_props_invalid` with pointer
   `/id`. Disable `fixture` in the active profile and confirm the original request reports
   `component_extension_inactive`.
7. Re-enable the extension. Inspect it through `compozy__extensions_info` and confirm the compact
   entry contains the OpenUI name and status. Request the full view and verify the bound tool and
   argument order match the CLI.

The integrated QA walk owns verification of this scenario. IT-019 covers the Go scaffold
through the real extension runtime.

## Run a tool and reopen its transcript

1. Enable the TypeScript fixture for the session's profile. Start a session with hosted tools, then ask
   the agent to call the fixture's `get_issue` tool for `ENG-142`.
2. Confirm the tool completes with its usual output and the issue card shows `From Fixture`
   directly under the tool row while the turn runs. The tool row keeps its generic body behind
   its expand control. For a provider that omits the tool call ID, confirm the card appears as a
   standalone row in that turn.
3. After the turn settles, confirm the card stays visible below the "Worked for" fold line, with
   `from fixture.get_issue` in its header. Open the fold and confirm the tool row shows no second card.
4. Ask for three issues in one turn. Confirm three cards stay visible below the summary line in
   call order.
5. Reload the page, then reopen the session. Confirm the same cards are visible and the fixture
   records no new render. Repeat after disabling the extension.
6. Re-enable the fixture and repeat with a render delay above three seconds. Confirm the tool completes
   and the transcript shows the notice "Couldn't show Fixture issue: the extension didn't respond in time."
7. Repeat with an unbound tool and with a bound tool that returns an error. Confirm both keep their
   ordinary transcript output and show no card or notice.

E2E-001 and E2E-005 (`web/e2e/__tests__/transcript-components.spec.ts`) cover steps 2, 5, and 6
against the acpmock lab.
