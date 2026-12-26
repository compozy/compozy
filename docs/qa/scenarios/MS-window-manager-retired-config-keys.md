---
id: MS-window-manager-retired-config-keys
area: MS
title: Retired window-manager config keys still load with a warning
persona: Bruno
journey: J-administer-window-manager
expected: Saved configuration loads with one warning per retired key. The loader maps the floating policy to tab. Effective settings and exported layouts omit retired keys. Settings requests and CLI mutations reject retired keys. Other values remain unchanged.
entry_points: user config.toml [window_manager]; compozy config show|get|list|validate|reload; GET /api/settings/window-manager; Settings › Layouts; compozy layout validate|apply (document overrides); daemon log
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: MS-configure-window-manager; MS-layout-profile-cli-roundtrip
---

story: As an operator upgrading from a build with floating windows and snapping, my config keeps loading and tells me exactly which keys to remove before they stop being accepted.

scope: Preserve saved window configuration and layout overrides. Enforce the current settings contract for new writes.

qa-impact: 2026-12-25. Exercise saved state and live settings separately. Walk: preconditions — an isolated lab
home with the daemon running and one project open. 1) Add to the user config.toml:

```toml
[window_manager]
raise_on_focus = true
drag_away_policy = "not-a-policy"
group_move_modifier = "alt"
new_window_policy = "floating"

[window_manager.snap]
edge_band = -4
corner_reach = 24
exit_slack = 12
repeat_ratios = [0.5, 0.5]

[window_manager.bindings]
top_center = "maximize"
bottom_center = "nothing"
```

2) Run `compozy config show 2>warn.txt`. Expect one warning per retired key and one for the floating policy.
3) Confirm stdout omits the retired keys and shows `new_window_policy = "tab"`.
4) Repeat with `compozy config get window_manager`, `config list`, `config validate`, and `config reload`. Verify the warnings stay on stderr.
5) Read `GET /api/settings/window-manager`. Confirm the response omits the retired fields.
6) Submit `raise_on_focus` through PATCH and `compozy config set`. Expect rejection and no settings change.
7) Open Settings → Layouts. Confirm New windows shows New tab. Change Taking focus and save.
8) Confirm unrelated settings remain unchanged. Open a session and verify it opens in a new tab.
9) Export a layout with `compozy layout export -o json`. Add `"overrides": {"raise_on_focus": true, "snap": {"edge_band": 9}, "new_window_policy": "floating"}`.
10) Use `compozy layout validate --file <file>` and `compozy layout apply --file <file> --revision <current>`.
11) Export again. Check that overrides omit the retired keys and use `new_window_policy: "tab"`.
12) Repeat with HTTP validate and PUT layout requests. Expect the same normalized export.
13) Remove the retired keys and select the tab policy in the file. Run `compozy config show` and expect no warning.
