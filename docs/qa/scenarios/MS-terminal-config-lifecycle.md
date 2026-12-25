---
id: MS-terminal-config-lifecycle
area: MS
title: Configure terminal runtime policy safely
persona: Dora
journey: J-administer-runtime-settings
expected: Every `[terminal]` value defaults, validates, layers, and applies to the next terminal operation as documented, while a profile cannot raise the daemon-wide terminal cap.
entry_points: global, workspace, and profile config.toml [terminal]; structured configuration surfaces after public activation
qa_status: untested
bug_ids: BUG-20260826-terminal-config-set-unsupported
fix_status: fixed
retest_status: pass
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-20260826-074528-452132-lab/qa-artifacts/qa/test-e2e-runtime-after-fix.log; docs/qa/reports/2026-08-26-integrated-terminal.md
last_report: docs/qa/reports/2026-08-26-integrated-terminal.md
overlaps:
---

## Apply emulator preferences independently of PTY policy (PR #2394)

1. Open two shells before changing settings. Check the initial block cursor, blink, 5,000 lines, and automatic contrast.
2. Switch to bar and underline, disable blink, and save. Check both visible shells and a restored tab without a daemon restart.
3. Save 1,000 and 50,000 lines. Try 999 and 50,001. Invalid values must block Save and leave stored values intact.
4. Compare automatic light contrast at 4.5 with dark original colors. Try an explicit ratio and restore automatic selection.
5. Change `terminal.appearance.cursor_style` through the CLI. Compare the UI, persisted preferences, and General settings response.
6. Update a separate shell setting from an older client without `appearance`. Verify the four preferences survive.
7. Connect to an older daemon. The UI must omit unsupported controls and preserve the older request shape.
8. Change font size in only one terminal. Neither the saved preferences nor the daemon's byte retention policy may change.
9. Enter 50,001 lines and select **Discard**. Check the saved value, then save another valid change.
10. Focus the contrast selector with a screen reader. Check its label and help text.

Flagged by integrated-terminal tasks 01 and 06. Task 10 owns the real-user walk, evidence, and
verdict.

Walk:

1. Read global, workspace, and profile `[terminal]` projections and record the ten process and retention defaults plus the four appearance defaults and their provenance.
2. Set each key to a valid value at every allowed scope, apply it sequentially, and open a new terminal after each change to verify next-operation and hot-apply behavior.
3. Submit one invalid value for every validation path and attempt a profile override that raises `max_per_daemon`; verify the typed refusal and unchanged effective value.
4. Read structured config and settings projections after every apply; verify precedence, restart truth, and that profile overlays cannot raise the daemon-wide cap.

2026-12-23 qa-impact (terminal UX): `[terminal].agent_idle_ttl` defaults to `10m`, and `0s` turns it off. Set, read and
unset it through the CLI and Settings. A client that does not send the key must keep the saved value.
