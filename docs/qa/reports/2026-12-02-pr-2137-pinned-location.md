# QA Run Report — 2026-12-02 — PR #2137 Pinned location line and Pinned shelf

Branch run for issue #2136 at `dacb516f4`. Targeted isolated lab (Web, CLI, API), no live provider.

## Personas

- Bruno, an operator who runs several sessions across projects and pins the ones he returns to.

## Flows in Scope

- J-14, session list Pinned section and the new Pinned shelf: scenario `ET-web-session-list-pinned`,
  section "Location line and Pinned shelf (#2136)".

## Session Matrix & Results

| Charter | Persona | Journey | Surface | Result |
| --- | --- | --- | --- | --- |
| Location line: segments, single project, tooltip | Bruno | J-14 | Web | Pass |
| Truncation order at a narrow rail | Bruno | J-14 | Web | Pass |
| Pinned shelf: toggle, count, empty state, reorder | Bruno | J-14 | Web, CLI read-back | Pass |
| Archive and Later of a pin, live | Bruno | J-14 | Web | Pass |

## Session Debriefs

### Location line, shelf and lifecycle — Bruno

Lab: own home, HTTP port and socket; every inherited `COMPOZY_*` variable unset. The daemon and the
auth-free `acpmock` driver were built from the branch, and the branch's Vite dev server was proxied
to the lab daemon. Seeding went through the lab CLI only: three projects (one inside the project
folder "Client engagements and partner programs"), one session folder, five sessions and three
pins. The CLI read-back matched before the walk.

All ten steps of the scenario section passed in Chromium; the step-by-step evidence is in the
scenario file. The truncation order was measured on the real rail at each keyboard-resize step:
no width cut the project while a folder still had room. Archive, Unarchive, Move to Later and Back
from Later each updated the Pinned shelf and its count without a reload, and the pin was kept.

## What Was Fixed

Nothing; no step failed.

## Paper Cuts

- At the default rail width a long project folder name is already fully elided, so the first
  segment is often invisible until the rail is widened. This is the intended priority, but the
  full path then lives only in the tooltip.

## Runtime Errors Observed

None in the browser console (0 errors) or in the walk.

## Human Verifications Needed

None.

## Decisions for a Human

None.

## Learnings

- The rail's keyboard resize handle collapses the rail at 0%; a scripted walk must stop before that,
  or the handle stops being actionable.
- An empty commit does not start this repository's CI on a fork PR; closing and reopening the PR does.

## Final Status

PASS. 10 of 10 steps passed; no findings by impact tier. Evidence: lab-local captures and a 13-row
journey log; no R2 screenshots, because `wrangler` is not available in the session. The strict QA
audit passed, with the CI checks on the walked head as gate evidence. Lab teardown was clean.
