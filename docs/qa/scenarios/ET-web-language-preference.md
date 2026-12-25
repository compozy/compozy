---
id: ET-web-language-preference
area: ET
title: Change the display language during active work
persona: Bruno
journey: J-operate-desktop-shell
expected: Both selectors share one device preference. Language changes preserve the session, draft, permission request, theme, and project.
entry_points: Rail above Profile, compact tab bar, Settings > Appearance
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-theme-toggle-persists; ET-web-session-composer-text-entry; ET-session-panels; ET-web-session-permission-dock; ET-native-tool-approval-grants
---

1. Open the desktop in two tabs on the same origin. Select a project.
2. Inspect the rail at 2560 × 1440. Check Language, Profile, Theme, and Settings in that order.
3. Compare the three vertical gaps. Check the same order horizontally at 320 × 800.
4. Focus Language (showing the active country flag — US for English, Brazil for Português (Brasil)). Open the custom combobox with Enter. Inspect the search input, English (US flag), Português (Brasil) (Brazil flag), and System (device icon with resolved flag preview).
5. Filter or select Português (Brasil). Verify the rail flag flips to Brazil, the check mark, tooltip, navigation, command search, and Settings > Appearance combobox.
6. Confirm that both tabs show the same language. Reload one tab and check the selection.
7. Select Sistema in Appearance. Verify that both tabs follow the supported device language.
8. Repeat with light and dark themes. Check text contrast, menu placement, and keyboard focus after Escape.
9. Start a turn. Type an unsent draft with accented text and repeated spaces. Change the language.
10. Verify the original turn ID, draft, transcript, active project, and side panel. Check localized dates, counts, and relative times.
11. Change the language during an approval request. Check that the original request, path, and provider text remain.
12. Resolve the request once. Verify that the language change created no approval grant or extra prompt.
13. In Settings > Appearance, use a screen reader on Language and on the font pickers. Each one reads its
    name and then its value, for example "Language English".

The Playwright suite in `web/e2e/__tests__/language.spec.ts` captures the menu and Appearance in both languages, themes, and widths.
It also captures an active draft and a pending approval. Inspect the CI images before recording a verdict.

QA impact 2026-12-24: step 13 is new and is not walked.
