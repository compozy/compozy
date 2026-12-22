# Browser UX observations outside the S13 web walk

S13 is the final Browser verification. This list records scope and environment limits. It gives no test results.

Use the [scenario files](../../../docs/qa/scenarios/) at `d89caeb90`. For page files, use `75d47b083`, which adds steps 40–47.
Each name below omits `BR-browser-`. Step numbers restart in each section. Profiles refers to the final profile checks in file order.

The runner uses Linux, Chromium, the current daemon, the web app and a mock agent.
The restore-window job also uses the published v0.8.14 command and web app to save a layout for the upgrade.
**Q6** is the decision about a desktop host. The web runner has no Electron guest, desktop relay or native DevTools.
Only the specified part of a mixed step requires that environment. A second virtual desktop does not require two displays.

| Scenario                | Steps outside this walk                                        | Reason and remaining evidence                                                                                                                                     |
| ----------------------- | -------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| bind-import-consent     | 1–11, Profiles 1–2                                             | Unchanged. Steps 5–9 need the import adapter and a fixture profile. Record an absent adapter as skipped.                                                          |
| cancel-one-loop         | 1–8, 10, 12–18                                                 | Unchanged. Steps 9 and 11 need separate evidence for passive metadata reads and a restart without a window. Guard 50 covers neither condition.                    |
| close-tab               | 6 during a runtime switch, 33 in the desktop app               | Q6. Check the actual switch and repeat the close, failure and reopen on the desktop.                                                                              |
| close-tab               | 25, remote part of 33                                          | Use a linked Remote Computer for disconnect, reconnect and Retry. Steps 13 and 43 require a read-only client. An operator cannot prove those restrictions.        |
| export-offline-evidence | 1–15                                                           | Unchanged export and offline behavior.                                                                                                                            |
| follow-session          | 6                                                              | The button fallback requires a Remote Computer on the previous release.                                                                                           |
| guard-navigation        | 1–49                                                           | Unchanged. The native parts of 1–8, 20, 33 and the six runtime checks in 39 need Q6. Step 50 uses a stream.                                                       |
| inspect-checkout        | 1–4, 6–11                                                      | Unchanged. For 5, compare the receipt with the tab that **Show tab** opens. See follow-session 7–8 for the shared action.                                         |
| isolate-accounts        | 1–15, Profiles 1–4                                             | Unchanged. The desktop purge in 10–12 and Profiles 1–2 requires Q6. Use synthetic cookies for account isolation.                                                  |
| keyboard-shortcuts      | 5                                                              | Use macOS for Option+Command+Right and Option+Command+Left from a page and Start. Linux cannot verify Mac shortcut routing.                                       |
| limit-extension-access  | 1–6                                                            | Unchanged extension permissions.                                                                                                                                  |
| move-between-displays   | 1–16                                                           | Unchanged. Use Q6 and two physical displays at 1× and 2×. Check movement, disconnect, lid closure, resume and restart.                                            |
| open-worktree-server    | 1–12, 14, 17                                                   | Unchanged. Check 13, 15 and 16 separately on Start. A strip close cannot prove address suggestions, row actions or the idle filter.                               |
| prepare-engine          | 1–9                                                            | Unchanged engine setup.                                                                                                                                           |
| reconnect-remote-viewer | 1–22, 24–37, Profiles 1–3                                      | Unchanged. The full journey needs linked computers, separate grants and an older host.                                                                            |
| reconnect-remote-viewer | 23                                                             | Use a linked viewer with `browsers:operate`. Check passive scroll and blocked presses and typing after reconnect. A local reader cannot prove remote permissions. |
| resolve-login           | Single request 1–4, 6–8, 10–15                                 | Unchanged. The local fixture can test sign-in and the dock counts for Profiles 1–2.                                                                               |
| resolve-login           | Request of a subagent 10                                       | Repeat with a Remote Computer on the previous release. Check that only the session's own requests appear.                                                         |
| restore-window          | Display 13–18                                                  | Q6. Step 18 also needs a remote client.                                                                                                                           |
| restrict-vault-fill     | 1–9, Profiles 1–3                                              | Unchanged Vault rules. Keep all fixture values synthetic.                                                                                                         |
| review-style-preview    | 1–58                                                           | Unchanged. The native parts of 5 and 21–23 need Q6. The display move in 44–45 requires two displays.                                                              |
| send-annotation         | 1–15, Profiles 1–3                                             | Unchanged. The Electron repeat needs Q6. A mock can record delivery to a session. Only a live provider can confirm receipt by that provider.                      |
| switch-runtime          | 1–26, Profiles 1–3                                             | Q6. The changes cover relay reconnection in 12–14, downloads in 16 and concurrent closes in 25–26. Other steps are unchanged.                                     |
| take-control            | Inspect 8–10, 12–14                                            | The reader and profile checks in 8 need separate access. Step 12 requires native DevTools. The remaining checks are unchanged.                                    |
| take-control            | Wait 9–10 for DevTools, Visible desktop 1–19, Previous app 1–3 | Q6. Check native focus, event counts and paused viewers. Use a real AltGr keyboard and compare the previous desktop app with the current app.                     |
| use-page-files          | 1–9, 11–13, 18–21, 23–39                                       | Unchanged. Step 6 needs a linked computer. The native parts of 19, 25–28, 30 and 38–39 need Q6.                                                                   |
| use-page-files          | 22, legacy and native parts                                    | Use the older daemon for **Allow** and **Block**. Use Q6 for the native popup. A current streamed page covers only the current protocol.                          |
| use-page-files          | 40, Windows part of 41, 43                                     | Use macOS for Command-click and Control-click. Use Windows for its Control-click. Linux supports its own Control-click and the middle button in 42.               |
| wake-on-error           | 1–2, HTTP response in 3, 4, 6–11                               | Unchanged thresholds, filters and recovery. The walk checks only the idle pin in 3 and the close reason for the remaining monitor in 5.                           |

The streamed agent cursor fails in the current version and v0.8.14. Track it separately from the other observations in each step.
This affects take-control Inspect 1 and 8, review-style-preview 11, 52, 54 and 58, and move-between-displays 5.

The session-groups and subagent-background scenarios have no hardware exclusion. A delegated mock subagent must still run in its own session.
No changed local sign-in step needs a personal provider account. A fixture cannot prove a real provider's sign-in or second factor.

Use the S13 coverage map for assertions that existing tests cover. Credit each assertion only after its test passes on the integrated revision.
A skipped test, a missing screenshot or a step after a stopped walk gives no evidence.
