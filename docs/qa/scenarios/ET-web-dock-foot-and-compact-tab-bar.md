---
id: ET-web-dock-foot-and-compact-tab-bar
area: ET
title: Reach Language, Profile, Theme, and Settings from the dock on both layouts
persona: Bruno
journey: J-operate-desktop-shell
expected: The dock shows Language, Profile, Theme, and Settings in that order. All four controls support the keyboard and screen readers. Below 960px, the bottom tab bar keeps all four controls beside the scrollable launchers.
entry_points: web dock foot; web compact (<960px) bottom tab bar; keyboard Tab/Up/Down in the dock
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-web-language-preference; ET-web-theme-toggle-persists; ET-profile-switcher-restore; ET-web-menubar-menu-set
---

Added 2026-09-30 for the shell rail (D2 compact, D6 rail foot). Walk at 1440×900 and at 800×900: open the profile switcher and Settings from the foot, flip the theme, and confirm the compact tab bar carries the same foot controls and every launcher.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

Move focus along the dock rail and compact tab bar with the keyboard. Keep the focus indicator visible at scroll boundaries and verify that disabled controls remain distinct from interactive controls. Repeat in RTL.

Language preference coverage

1. Use 2560 × 1440 in dark mode. Check the Language flag button (US or Brazil flag for the active locale) directly above Profile.
2. Confirm equal spacing through Theme and Settings. Verify that each control has a tooltip and an accessible name.
3. Press Tab from Language through Profile, Theme, and Settings. Verify each focus indicator.
4. Press Enter on Language. Filter or select a language in the flag combobox with the keyboard and Enter.
5. Open the combobox again. Check the selected option and flag. Press Escape and confirm focus returns to Language.
6. At 320 × 800, confirm the same order horizontally. Scroll the launchers to each end.
7. Verify that the four controls stay visible and the menu fits the viewport.
8. Repeat in light mode and with Portuguese labels. Check the tray for duplicate controls.

At 390 px, activate an app outside the visible part of the dock.
Verify that the dock reveals its launcher, keeps keyboard focus in the app and marks each edge with hidden launchers.
