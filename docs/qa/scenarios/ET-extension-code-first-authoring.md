---
id: ET-extension-code-first-authoring
area: ET
title: Build a code-first extension from the embedded CLI templates
persona: Ada
journey: J-extension-kit-lifecycle
expected: Running `compozy extension init hello -t tool-provider-go`, then build and validate with declared agents, automation, and layouts, produces one immutable generation whose copied resources and generated manifest match the SDK definition and validate with no issues.
entry_points: `compozy extension init`; `compozy extension build`; `compozy extension validate`
qa_status: blocked-verify
bug_ids: BUG-20260802-scaffold-sdk-version;BUG-20260802-manifest-mcp-tool-handler;BUG-20260729-public-extension-sdks-unpublished;BUG-20260807-extension-template-help
fix_status: partial
retest_status: pass
fix_commits: 7866661;881a254
evidence: /Users/pedronauck/dev/qa-labs/compozy-ext-improvs-final-20260729-230047-267985-lab/qa-artifacts/qa/extension-charters.json;/Users/pedronauck/dev/qa-labs/compozy-devtool-oss-launch-20260802-195112-911343-lab/qa-artifacts/qa;/Users/pedronauck/dev/qa-labs/compozy-remote-gateway-20260807-202655-957508-lab/qa-artifacts/qa/test-cases/41-extension-template-discovery.json
last_report: docs/qa/reports/2026-08-07-remote-gateway.md
overlaps: ET-compozy-extension-contract-identity
---

Added by ext-improvs Task 03. Repeat the first-success path for all seven embedded templates, confirm `build` never mutates an existing generation, and inspect structured output for the stamped SDK minimum version, positioned issues, and derived consent areas.

QA impact 2026-08-02: code-first `resources` now declares and copies agents, automation, and layouts
into the generated manifest. Reset to verify the complete kit rather than the earlier tool-only build.

QA impact 2026-08-06: Go and TypeScript connectivity-provider templates joined the embedded
scaffold catalog. Flag only; Tasks 08–09 own the re-walk.

QA walk 2026-08-07: both connectivity templates scaffolded and became discoverable in CLI help.
The clean Go build then proved the published SDK lacks their declared API; TypeScript dependency
resolution was blocked by the machine's minimum-release-age policy. External build remains blocked.

Release CI repair: `TC-EXT-005` in `web/e2e/__tests__/extensions.spec.ts` exercises both
tool-provider templates against the checked-out SDKs and a real daemon. Build immutable
generations, install and invoke them, update to a generation with changed tool output, then
disable and remove each extension. Check the installed cards at every standard viewport and
confirm disabled tools and removed extensions disappear from their registries. TypeScript
packages must start without access to the source directory's dependencies. The fixture registry
serves the actual generated archives; it does not replace the extension subprocess or SDK.

QA impact 2026-12-24: a build that the daemon starts gets no daemon credential. Start the daemon with a
test variable `QA_BUILD_TOKEN`. Build an extension whose `build` script prints that variable and then
fails. Through `compozy__extensions_build`, confirm that the value is absent and that the error holds
only the end of the output. Run `compozy extension build` in a shell that has the variable and confirm
that the script reads it.

Focused re-walk 2026-09-30: `TC-EXT-005` passed against a freshly built daemon and both current
SDKs (one Playwright journey, 17.8 seconds). Each language returned changed tool output after
updating to 0.2.0, disappeared from the callable tool registry on disable, and disappeared from
the installed catalog on removal. This verifies the two tool-provider templates; the older
external-provider blockers above are not reclassified by this local SDK check.

QA impact for #1539. `TestBuildBundleDescribeRoundTrip` builds, installs, starts, and calls real Go
and TypeScript SDK tools whose input schema contains U+2028 and U+2029 in keys and values. Both tools
must remain callable and publish the existing escaped digest, including when the TypeScript peer
supplies the literal UTF-8 digest. CI's Go integration lane owns this run. The describe and runtime
reconciliation suites cover rejection of unrelated digests.


QA impact for the SDK runtime. Build `sdk/examples/prompt-enhancer` from source.
Confirm that only its hook command includes `--hook prompt.post_assemble`.
In a copy, replace the handler registration with a bare `supported_hook_events` entry for that event.
Confirm that the build fails before publication and identifies the event that needs a handler.
Install the generated directory without the source or its dependencies. Submit one prompt.
Check that the workspace prefix occurs once. Verify the first Host API call in `onReady`.
In TypeScript, make the first ready callback wait for cancellation. Register another callback that reads the Host API.
Confirm that both the read and `start()` complete before shutdown.
Keep a cleanup handler pending. Confirm the process replies and exits before the host sends a termination signal.
Set the Node entry to `dist/index.js` in a copy. Confirm that the build reports the missing generation file.
Keep a timer open and disable the extension. Verify that the process stops and the extension stays disabled.

## Extension runtime recovery

1. Run a Go provider with an immediate Host API read in `OnReady`. Confirm the first read succeeds without a retry.
2. Print a plain line to stdout. Inspect the redacted log and invoke another tool in the same process.
3. Trigger a handler panic and a result above 10 MiB. Each call must fail independently.
4. Invoke a tool with invalid input. Confirm the agent sees a corrective reason without credential data.
5. Wrap a Host API refusal. Confirm the failure keeps the tool context and its backend category.
6. Request `sessions/events` without a limit for a session with 202 events. Expect the latest 200 in sequence order.
   Repeat with `forward: true`. Set `offset` to the last sequence. Expect the final two events on the next page.
   Confirm that an oversized reply leaves the runtime active.
7. Start a tool and reload before it finishes. Confirm the reply arrives before shutdown within the drain period.
8. Cancel an in-flight panel patch. Reset the panel and confirm that the next update uses the new revision.
9. Use the Go test host to exercise denied grants, a rate limit and a canceled request.

## Resource snapshot references

1. Grant the Go fixture permission to publish hooks and MCP servers.
2. Submit a snapshot with `vault:hooks/` references in hook bindings and `vault:mcp/` references in MCP servers.
3. Confirm the host accepts the references. Repeat with an extension-owned server and its own extension reference.
4. Try a literal value, a claim token and another extension's reference. Confirm rejection before transport.
