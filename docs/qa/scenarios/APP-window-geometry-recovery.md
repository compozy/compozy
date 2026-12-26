---
id: APP-window-geometry-recovery
area: APP
title: Restore usable window geometry across relaunch and display changes
persona: Dora
journey: J-desktop-attach-daily
expected: The main window restores its last usable normal bounds and maximized state after relaunch; saved bounds from a disconnected display recover fully inside a connected display without changing daemon ownership or app state.
entry_points: packaged desktop main-window move, resize, maximize, quit, relaunch, and disconnected-display recovery
qa_status: blocked-verify
bug_ids:
fix_status: 
retest_status: 
fix_commits: 
evidence: docs/qa/reports/2026-08-17-electron-shell.md; /Users/pedronauck/dev/qa-labs/compozy-native-window-chrome-20260817-190228-135313-lab/qa-artifacts/qa; docs/qa/reports/2026-08-17-native-window-chrome.md
last_report: docs/qa/reports/2026-08-17-native-window-chrome.md
overlaps: APP-desktop-page-zoom
---

Added 2026-08-16 for the Electron shell cutover. The macOS and Linux safety sessions own the
packaged-app walk. `desktop/e2e/_electron/__tests__/shell.spec.ts` automates maximized-state
persistence and off-screen recovery; the recorded walk owns exact normal-bounds restoration.

2026-08-17 qa-impact: the product window moved its native title-bar controls into the 44px
Compozy menubar. Reset because native zoom/maximize must still persist usable normal bounds.

2026-08-17 QA: the packaged macOS relaunch and geometry checks passed with the native overlay.
Linux remains blocked until the charter is walked on a Linux desktop environment.

QA impact 2026-12-24 (start of a maximized window, walk pending): quit with the window maximized, then
open the app. The boot window must stay visible with its progress until the product is ready, and no
empty window may cover it. Then the window opens maximized. Repeat with full screen. Quit while the boot
window is still open, then open the app again. The window must still open maximized.

## Automatic recovery

- Minimize the desktop window and cause a renderer crash. Keep typing in another application.
- Verify that the replacement remains minimized and does not take focus. Repeat with a hidden window.
- Restore the window. Check its route, geometry and keyboard input.
- Hide the window in the tray. Interrupt the runtime and wait for recovery without focus changes.
- Select **Open CompozyOS** during recovery. Check that progress or Retry appears and the product returns in front.
- On macOS, repeat with the Dock icon before the recovery page finishes loading.
- Select **Open CompozyOS** before the first launch completes. Check that the product replaces the boot window in front.
- Repeat during renderer recovery after the boot window closes. The replacement must receive focus only after its page loads.
