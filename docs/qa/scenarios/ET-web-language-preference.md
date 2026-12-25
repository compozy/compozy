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
14. Keep Português (Brasil). Compare a count of 1 with a count of 2 on these surfaces. The noun, the adjective and the
    verb agree with the number:
    - Sessions list: `1 selecionada` and `2 selecionadas`, and the toast after Mark as seen.
    - Settings: the providers (`Disponível · 1 modelo`), the hooks and the skills in the page head.
    - A session with subagents that wait: `1 precisa de você` and `2 precisam de você`.
15. Open Marketplace → Installed in Português (Brasil). The state label (`Ativada` or `Desativada`) does not touch the
    switch or the actions of its row, in both themes.
16. Keep Português (Brasil). Let the interface write for you: a starter of an empty always-on chat, `Pedir outra
    tentativa` on an expired approval, and `Corrigir verificações com falha` on a pull request. Each message is in
    Portuguese in the composer or in the transcript. In New agent, select a starter, change to English and select
    another. The new starter replaces the first one. On the Instructions page of an agent with the saved limit
    `Delete files`, the chip `Excluir arquivos` does not appear, and the saved limit does not change.
16. Keep Português (Brasil). Cause these failures. Each message is a complete Portuguese sentence, without a code such
    as `profile_name_taken` and without an English part before `Detalhes:`:
    - Create a profile with the name of another profile: `Outro perfil já usa este nome.`
    - Open the page of an installed extension in two tabs. Uninstall it in one tab, then turn it off in the other tab:
      `Extensão não encontrada.`
    - Delete the folder of a project on the computer, then open a terminal in that project. The message starts with
      `Um terminal não pode usar esta pasta.` The cause from the daemon comes after `Detalhes:`.
    - Send a message to a provider that refuses the request. The text of the provider stays as the provider wrote it.
    Change to English and repeat one failure. The message is an English sentence, not a code.

The Playwright suite in `web/e2e/__tests__/language.spec.ts` captures the menu and Appearance in both languages, themes, and widths.
It also captures an active draft and a pending approval. Inspect the CI images before recording a verdict.

QA impact 2026-12-24: step 13 is new and is not walked.

## Search, compose and change the time zone

QA impact 2026-12-25 (every keyboard and language): not walked.

1. Name a session label, an agent, an automation and a project with accents, such as `Gestão` and `Revisão`. Search each
   one without accents in its list, its picker and the command palette. Then give one a name without accents and search
   it with accents. Each search finds the item. The mention list of the composer also marks the letters that match.
2. Create the labels `Revisão` and `Revisao`. In the label picker, type one name completely and press Enter. The picker
   selects the exact name, not the first row.
3. Open the menu of projects and type `ges`. The highlight moves to `Gestão`.
4. Use a Japanese or Chinese input method in Chrome and in Safari. Accept a word with Enter in the composer, a queued
   message, an agent name, a tools field, a session rename, a questionnaire answer and a kit filter. The Enter only
   accepts the word. The Escape that cancels a word keeps the text and the field.
5. In a session, press Cmd+F, type a word with several matches, then press Cmd+G and Cmd+Shift+G. The transcript moves to
   the next and the previous match, and the browser does not open its own find bar.
6. Keep CompozyOS open with the full date of a session row and of a transcript message on screen. Change the time zone of
   the computer. Within a minute, or when you return to the window, the hover text shows the new local time without a
   reload. New rows, the next run of an automation and the return time of a session in Later agree with it.

Compare message timestamps, question deadlines, scheduled jobs, and browser journal dates.
In English and Brazilian Portuguese, check that 00:05 and 17:05 use the same 24-hour clock.
Keep the device time zone unless the user selected another zone for the job.
