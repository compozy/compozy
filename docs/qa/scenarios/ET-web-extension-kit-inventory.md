---
id: ET-web-extension-kit-inventory
area: ET
title: Inspect an extension kit in Marketplace
persona: Bruno
journey: J-extension-kit-lifecycle
expected: Extension detail shows shipped and live resource counts by kind, live badges, bound environment key names from daemon responses without inventing controls or leaking secrets.
entry_points: /marketplace/extension/$entryId?installed_name=$name; /marketplace/extensions; browser extension detail and confirmation dialog
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-critical-runtime-ui-fixes-20260807-225222-371495-lab/qa-artifacts/qa/spec-cycle-trusted-detail.png
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-ext-inventory; ET-web-extension-detail; ET-web-extensions-manage
---

Extension detail shows shipped and live resource counts by kind, live badges, bound environment key names from daemon responses without inventing controls or leaking secrets.

Walk each listed public entry point, then reload and read the stored result independently. Exercise rejection and recovery with the same workspace and profile to confirm that unrelated state remains intact.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Responsive inventory checks

Open What's inside on an installed extension while its inventory loads. Check that the placeholder
uses the same group header and count position as the loaded list. Compare each group count with
the number of rows. The id of a resource is the title of its name: compare an id that contains
uppercase letters with the daemon response. At a narrow width, a long name must leave the Live or
Shipped state visible. Confirm Retry remains reachable when a long error message wraps.

## Kind names

1. Open What's inside on an extension with agents, a scheduled automation, a layout and an MCP
   server. Each group has a plain name in the language of the app ("Agents", "Scheduled
   automations", "Layouts", "MCP servers") and each kind has its own icon. No raw kind such as
   `automation.job` is visible.
2. Each row is one line: the icon, the name, and Live or Shipped. Hover a name to read the id.
3. Open an extension that only declares an MCP server. The section lists that server and is not empty.

QA impact 2026-12-25: this section is new and is not walked.
