---
id: ET-web-marketplace-installed-management
area: ET
title: Manage installed Marketplace extensions
persona: Bruno
journey: J-marketplace-acquisition
expected: The installed shelf opens a flat local extension inventory independent of catalog pagination or availability. Rows show contents, enablement and overflow actions; the updates line and Update all preserve per-item results, including partial failure.
entry_points: /marketplace/installed; Marketplace installed-count shelf
qa_status: untested
bug_ids: [BUG-20260913-marketplace-installed-plugin-panic, BUG-20260913-marketplace-instance-mutation-scope, BUG-20260913-marketplace-workspace-dev-state]
fix_status:
retest_status: pending
fix_commits:
evidence: docs/qa/evidence/2026-11-22-gh-1845-pr-a/screenshots
last_report: docs/qa/reports/2026-11-22-gh-1845-pr-a-extension-inputs.md
overlaps: ET-web-extensions-manage; ET-web-extension-detail; ET-web-mcp-status-matrix
---

QA 2026-09-13: the current hard-cut contract passed the scoped live/API/browser walks and applicable unchanged owning integration checks. See the dated report for exact evidence and boundaries; historical notes below do not redefine the current catalog.


Marketplace catalog task 01 (2026-09-12): Use catalog, GitHub and local-folder installations. Filter the inventory, toggle an extension, inspect details, and update two entries with one download failing. The successful entry remains updated and the failed entry retains its prior version.

Marketplace catalog task 04: Install one package globally and in a workspace with different input
values. Disable it, update it, and restart the daemon: both installations, values, enablement and
reserved MCP names survive. Remove the workspace installation: its MCP allocation is released,
the global installation and package remain unchanged. Remove the last installation: the package
and its remaining MCP allocations retire. Also exercise an active development link to confirm that
workspace removal unlinks the overlay through its existing lifecycle. HTTP/UDS and SQLite failure
compensation have focused integration coverage; this final UI walk remains untested.

Execution is deferred to tasks 09/10 by the loop delivery contract. Earlier evidence and notes below describe the previous surface and do not verify this contract.


Skipped in the 2026-07-30 MCP 2026/catalog-v2 closeout: retained capture covers MCP installed UI only, not every Marketplace kind and its management actions.

Use one installed item of each surviving kind and confirm detail refresh preserves the same runtime
truth.

QA impact 2026-07-18: MCP Installed now owns the generic stdio/http/sse editor. Retest global and
workspace creation, editing a global item while a workspace is active, and exact-scope detail links.

QA impact 2026-07-18: installed detail links now carry exact local identity, MCP edits preserve
config versus sidecar ownership, hidden same-scope conflicts block saves, and success feedback names
the write target plus restart lifecycle. Include a local MCP name that collides with a curated ID.

QA impact 2026-07-18: Installed hydrates every catalog page before reporting update state, blocks
partial truth when continuation fails, loads global skills without an active workspace, and retains
installed skill tag search. MCP install toasts open the exact entry, scope, server, and workspace.

QA impact 2026-07-18: MCP labels, detail links, edits, removals, and authorization dialogs now use
`source_metadata.effective_source`, including inherited global definitions returned by a workspace
collection and exact config-versus-sidecar ownership.

QA impact 2026-07-18: an exact `installed_name` wins over another MCP definition sharing the same
catalog entry, while an inherited global row no longer blocks creation of a workspace override with
the same name. Confirm the installed detail and editor target the intended definition.

QA impact 2026-07-18: successful acquisition feedback now runs on the shared motion tokens and
releases its flash state from the animation lifecycle. Confirm the card flashes once without the
former long fallback timing and remains operable afterward.

QA impact 2026-07-18: installed mutations publish pending state by the exact MCP owner, skill, or
extension identity, so sibling cards remain independently operable and explicit global detail links
keep every action out of the active workspace scope.

QA impact 2026-07-18: consolidated installed details preserve daemon-backed operational context.
Skills show capabilities, recent calls, provenance, and resolver shadows; extensions show state,
health, daemon/PID/uptime, capabilities, actions, environment, diagnostics, provenance, and kit inventory.

QA impact 2026-07-18: switching the active workspace closes any open MCP definition editor before
its captured scope can be saved. Installed Update actions also inherit the exact catalog-entry
pending state, so the initiating card stays disabled until its mutation settles.

QA impact 2026-08-02: the installed Marketplace has exactly three kinds and extension detail owns
kit inventory. Reset for the next QA cycle.

QA impact 2026-08-07: marketplace detail pages were rebuilt to the OpenDesign marketplace contract —
kind-specific content is now the body (skill readme + calls/content/resolution; MCP
authorization/connection/tools; extension kit/access/environment/diagnostics/logs) and the rail
holds short collapsible property cards. Update and Authorize are OS-head primary actions only; the
rail Manage card keeps the enable switch, overflow (Provenance/Remove), and trust badges. Reset to
untested.

QA impact 2026-09-28 (ui-normie-pass): Installed rows show an "On"/"Off" word beside the switch and
no longer print the allocated MCP runtime name (it lives under the detail Server card's "Technical
details"). The updates line uses a neutral dot. The detail Manage card shows one status word and one
trust word; trust badges moved to the closed Advanced card. A dev overlay's menu item reads
"Unlink local copy…". Empty search reads `No results for "<q>"`. Reset to untested.

QA impact 2026-08-10: an installed Skill now labels its switch from daemon truth (`Enabled` or
`Disabled`) after mutation, and extension Update opens an update-specific trust confirmation instead
of install copy. This scenario remains untested for a fresh Skill toggle, Extension update-confirm,
refresh, and exact-scope management walk.

QA completion: blocked-verify 2026-08-10 — Bruno toggled the bundled `compozy` skill, confirmed the `Disabled` label
survived reload, and restored `Enabled`; disabled and restored `spec-cycle` while runtime health and
official trust stayed truthful; then installed Playwright in workspace scope and inspected its
installed stdio detail. The isolated catalog exposed no extension update candidate, so the remaining
update branch could not be walked without fabricated state; its detail contract is tracked by
ET-web-extension-detail.

QA impact 2026-08-25 (skill sources): reset because the installed skill detail gained a new daemon-backed control surface. The Exposures card now sits beside skill content, shadows, enable, and update, and origin attribution renders on the installed rows. Bundled skills must show no Exposures card at all — absent, not disabled — so the "only daemon-backed controls" claim in this scenario's promise has to be re-settled against the new card. Rides along in `CH-skill-expose-web-repair`.

QA repair 2026-09-13 (final review): verify the required-authorization success notice, local manifest descriptions and real profile/workspace qualifiers. During a mixed-scope batch, observe 0-of-n and intermediate completion; completed groups regain controls while other groups remain pending. Open a global/profile row and a workspace row from Installed: the link and detail request must retain that row's profile/workspace independently of the active window selection. Targeted browser/request evidence and canonical owner receipts are in the dated Marketplace report and review-01 visual bundle.

QA impact 2026-11-04 (issue #1305 gap 3): Browse gained a Plugins | MCPs toggle and Add ▾ ›
**Add MCP server…**. Installed is unchanged: its strip is search only and its Add ▾ keeps the two
install doors and Add plugin marketplace…, and its count never includes MCP servers. Confirm that
the installed shelf link from either Browse kind still opens this inventory.

QA impact 2026-11-22 (GH-1845 extension setup): an installed extension that declares inputs gains
Actions → **Setup…** (above Provenance; hidden without declared inputs and on a dev overlay) and,
when `missing_inputs` is non-empty, a rail notice "Needs setup: {n} required inputs" whose **Set up**
opens the same dialog. The dialog reads `GET /api/extensions/{name}/inputs` for the rail's instance
and labels each input from `state`: Set (empty control; empty keeps the value), Missing, Invalid, or a
`daemon_env` input marked Missing with "Uses the daemon environment; the extension process does not
receive it." Save sends `PUT .../inputs` with only typed fields. Walk: fill one missing subprocess
input on an enabled extension (toast "Setup saved" plus "Restarted {name}"); save while another
required input stays empty (dialog stays open listing it); enter a bad value (field error from
`input_id`); save a `daemon_env` input empty (toast says it is still using the daemon environment and
the status keeps `daemon_env`); an OAuth server lists under the sign-in hint with its Authorize
action. Confirm no secret value is ever prefilled or returned. Reset to untested.

QA 2026-11-22 (GH-1845 extension setup): the Setup walk passed against an isolated daemon and the
checkout's Web: notice and Set up, Actions → Setup… (absent without inputs), Missing/Set/daemon_env
labels, still-needs-setup on an empty save, inline and 422 `input_id` field errors, "Setup saved"
plus "Restarted acme-tool", the daemon-environment toast, the OAuth server under the sign-in hint
(action label "Sign in") and no secret prefill. The dev-overlay hide was not walked. Earlier
contracts above were not re-walked.

## Environment warnings

1. Install an extension whose subprocess and MCP server share a required input named `region` bound to `REGION`.
2. Supply `REGION` only in the daemon environment. Open the installed extension in Marketplace.
3. Confirm Setup opens and indicates that the process does not receive `REGION`. Check English and Brazilian Portuguese.
4. Save a value for `region`. Confirm the warning disappears and the stored value stays private.

## Responsive inventory checks

At 720px, check that a Running row and its loading placeholder fit the controls beside the name.
Use a server that needs both authorization and an update. When the controls no longer fit beside
the identity, they move below it. Narrow the window to 400px and confirm that the contents, scope
and source wrap without covering the extension name. The On or Off word, switch and overflow menu
stay together. Reach Authorize, Update, the switch and More by keyboard and by touch where available.
None of those actions opens the detail link. Compare the narrow loading state and widen to 960px
to check that the controls return alongside the identity.

Repeat the narrow case in right-to-left mode. The controls sit at the inline end of the row and
the On or Off label stays next to its switch.

With updates available, narrow the window and check that every update summary is readable and
Update all remains accessible. Inspect dormant profiles and the expanded placement matrix.

At 390px, the target version stays beside Update, and the server status stays beside Authorize. In
Portuguese, the complete On or Off word shows beside the switch, and the row does not move when the
switch changes. Remove uses the name of the row in its title and asks for the technical name.

QA impact 2026-12-25: the paragraph above is new and is not walked.

Install GitHub with a custom Docker socket. Confirm the server starts and can list tools.
Remove the optional endpoint. Confirm the Docker launcher uses its default socket.
With an active Loop, verify that the upgrader reports a busy daemon and Herdr shows the current node.

### Extension update with a distinct catalog name

1. Open an installed extension whose catalog title differs from the installation ID.
2. Start an update that requires an input. Check the title in the confirmation and input dialogs.
3. Submit the input. Check that the success message uses the same title.
4. Confirm that the original installation received the update.
