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
13. Keep Português (Brasil). Compare a count of 1 with a count of 2 on these surfaces. The noun, the adjective and the
    verb agree with the number:
    - Sessions list: `1 selecionada` and `2 selecionadas`, and the toast after Mark as seen.
    - Settings: the providers (`Disponível · 1 modelo`), the hooks and the skills in the page head.
    - A session with subagents that wait: `1 precisa de você` and `2 precisam de você`.
14. Open Marketplace → Installed in Português (Brasil). The state label (`Ativada` or `Desativada`) does not touch the
    switch or the actions of its row, in both themes.

The Playwright suite in `web/e2e/__tests__/language.spec.ts` captures the menu and Appearance in both languages, themes, and widths.
It also captures an active draft and a pending approval. Inspect the CI images before recording a verdict.
