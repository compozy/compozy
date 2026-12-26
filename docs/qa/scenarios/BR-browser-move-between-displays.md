---
id: BR-browser-move-between-displays
area: BR
title: Move native and streamed pages between displays
persona: Bruno
journey: J-integrated-browser
expected: Both pages retain their state and input alignment. The app window fits a connected display.
entry_points: Desktop app, Browser window
qa_status: pending
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: BR-browser-restore-window;BR-browser-switch-runtime;BR-browser-reconnect-remote-viewer
---

Use a computer with a 2× display and a 1× display. Use a different browser profile for each runtime.

1. Open one native page and one streamed page in a split. Select Fill and 100% zoom.
   Drag the line between the panes from its center and from each side, at the height of the native page.
   Cover the full 12-pixel target. Repeat the center drag at the height of the address bar.
   Verify that the line follows the pointer each time, and that no gap shows beside a page.
   - Put the focus on the line with the keyboard. Have an agent close the native page. Press an arrow key.
     Verify that the line keeps its focus and moves.
2. Enter unsaved text, scroll each page and record its tab ID, runtime, scroll position and `performance.timeOrigin`.
3. On the 2× display, compare the guest and shell `devicePixelRatio`. Compare guest `innerWidth` with the webview width.
4. Move the app to the 1× display, then back. Repeat the comparisons after each move.
   - Record each `resize` event of the native page. A move must not cause one, and `scrollY` must stay the same.
   - Drag the window slowly, drag it fast, then move it with a menu or a window manager. Check the same values.
   - Two seconds after a move, change the split width. The native page must follow its pane.
5. Verify sharp text, stable layout and correct clicks near all four corners. Check the cursor and annotation positions.
6. Let the window span both displays. Move its center across the boundary. Check for stretched frames or blank pages.
7. Place the window on the external display. Disconnect it. Confirm that all window controls fit the remaining work area.
8. Reconnect the external display without moving the window. Confirm that the previous placement returns.
9. Close the laptop lid with the external display active. Reopen the lid and check both pages.
10. Suspend and resume the computer. Check the recorded values and unsaved text. Confirm that both pages accept input.
11. Quit on the external display. Disconnect it. Restart the app and check the window size and position.
12. Repeat with the external display left of the primary display. Check maximized and full-screen windows.
13. On each display, select iPad Pro in the desktop device toolbar. Use a pane shorter than 1,366 CSS pixels.
14. Check that the entire 1,024 × 1,366 page fits. Click each corner. Repeat with a large custom size.
15. Select iPhone 12 Pro, then Fill. Keep the device toolbar open. Confirm that the page leaves mobile emulation.
16. Close the toolbar. Check the guest width, scroll position and unsaved text again.
17. Open two native tabs of the same site. Set one to 150% zoom. Verify that the other tab stays at 100%.
    Follow a link in each tab, then change the zoom of the app window. Verify that each tab keeps its own zoom.
18. On the 2× display, scroll the streamed page. Verify that its text stays sharp during the movement.
    Run `compozy browser get "$TAB_ID" -o json`. Check for `stream.density` 2 at 100% zoom.
    - Save a screenshot. Check that its dimensions match the page at 2×. Verify that an agent snapshot uses CSS pixels.
    - Set a fractional split width in Fill. Check sharp text while scrolling at 90%, 100%, 110% and 125% zoom.
    - At 150% zoom, scroll continuously. Check that `stream.screenshots` increases once after the last motion picture.
19. Set `browser.render_density` to 1. Verify that the open page does not change. Restart the test daemon and open the page again.
    Check for `stream.density` 1 and correct clicks near all four corners. Restore the original value.

Record the display layout, scale factors, window bounds, guest measurements and a screen capture for each move.
