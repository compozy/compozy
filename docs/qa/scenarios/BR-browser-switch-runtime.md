---
id: BR-browser-switch-runtime
area: BR
title: Move a shared browser profile to headless Chromium
persona: Bruno
journey: J-integrated-browser
expected: Both tabs retain their IDs and the operator sees the storage warning before continuing.
entry_points: Electron Browser window; compozy browser runtime
qa_status: untested
bug_ids: BUG-20261219-browser-desktop-attach;BUG-20261219-browser-inspector; BUG-20261224-browser-custom-socket
fix_status: fixed
retest_status: pending
fix_commits: f47e46421;04030535a
evidence: evidence/2026-12-19-integrated-browser/electron-start.png;evidence/2026-12-19-integrated-browser/switch-7.log;evidence/2026-12-19-integrated-browser/devtools-paused.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Browser UX · S3 · S4 · US-001 · US-002 · US-009 · UT-011 · UT-018 · UT-021 · UT-034 · IT-011

1. Open two visible tabs with the same browser profile. Check the command palette appears above the page.
2. Open desktop DevTools. Confirm automation pauses and the navigation guard still blocks the denied fixture.
3. Close DevTools and confirm automation resumes.
4. Request a conflicting runtime for one tab. Expect `browser_profile_runtime_conflict`.
5. Switch to headless with `--scope profile`. Check both tab IDs and the local storage and IndexedDB warning.
6. Reconnect to the stream and confirm the test account remains available through cookies.
7. Open a fresh project tab in All projects with the desktop bridge connected.
8. Read the title and snapshot. Confirm that the Electron guest stays visible after the window manager saves its layout.
9. On a desktop tab, open DevTools, navigate, then close DevTools. Trigger a console message and a file chooser.
10. Confirm that automation receives both events. Verify that a reference from the previous document fails.
    - Repeat the DevTools cycle. Change the title and favicon. Confirm that both update without a page reload.
    - Set a phone size and the dark color scheme. Repeat the DevTools cycle. Confirm that the page keeps both settings.
    - Load a frame that its server forbids. Confirm that `compozy browser logs` shows the browser error.
    - Open a desktop page with a payment form or a consent dialog in a frame of another site.
      Have an agent read a snapshot and click a button of that frame. Repeat after a DevTools cycle.
      Expect the content of the frame in the tree, and no `frame:` entry for it in `omitted`.
    - Search the page with **Find**. Confirm that the match has a highlight.
11. End one guest process. Confirm that only that page reconnects. Check both tab IDs and the desktop runtime.
12. Open two desktop pages as the operator. Record both IDs, groups and positions. Select the second page.
13. Focus the composer. Disconnect the desktop relay and reconnect it. Check the active page, focus and window count.
    Verify that only the visible page reconnects. No window opens, moves or gains focus.
14. Use `compozy browser list --state asleep --json` to find the first page without waking it.
    Select it in the original window. Verify its ID, desktop runtime, group and position.
15. Close one tab. Confirm that it does not reopen after the next relay reconnect.
16. In a fresh persistent desktop tab, click the same attachment twice. Check both transfers in **Downloads**.
    - Select **Show in folder** beside a finished file. Confirm that Downloads contains the original and a numbered copy.
    - Interrupt a resumable transfer. Restore the connection. Check that the transfer completes with the same filename.
    - Interrupt a transfer that cannot resume. Check that the list shows the failure and that all saved files remain intact.
    - Disconnect the network during a transfer and do not restore it. Verify that the list shows a failure after about two minutes.
    - Start a large transfer. Select **Cancel** beside it. Verify that the row goes away and that Downloads has no partial file.
    - On a Mac, run `xattr -p com.apple.quarantine` on a saved file. Verify that the value names CompozyOS.
      Repeat for a file that waited for **Save**. Download an app that is not signed and verify that macOS refuses to open it.
    - Start a download without a click. Repeat with a download that starts six seconds after your click.
    - Have an agent download a file on the desktop page. Then click another download link in that document.
    - Verify that all four files wait for **Save**. Check that the agent received no file artifact.
    - Save one file. Verify one copy in Downloads. Close the desktop app window. Verify the other files expire.
    - In an Incognito desktop tab, click a download link. Close the tab before you select **Save**.
    - Verify that the unsaved file expires and the saved copy remains.
17. Open the sign-in popup. Confirm that it can send its result to the opener and cannot access protected origins.
18. Click a page control that requests full screen. Confirm that no prompt appears and the app window retains its bounds.
    Repeat with a **Copy** button and with pointer lock. Have an agent click each control and confirm that the request fails.
19. On a fresh site, request clipboard read, the microphone, the camera, and then both devices.
20. Check each prompt for the site origin and a plain action. Request the location. Expect a refusal without a prompt.
    - In a signed build on a Mac, allow the camera on the site. Verify that macOS asks one time and that the site shows a picture.
    - Turn off the camera for CompozyOS in System Settings. Request the camera again.
      Verify that the site gets a refusal and that the app names the setting.
    - Install two client certificates. Open a site that asks for one. Verify that no certificate goes to the site before you select it.
      Select **Deny** in a new app session. Verify that the site opens without a certificate or shows its own error.
21. Open the same unused local port in separate desktop and headless profiles.
22. Run `compozy browser get "$TAB_ID" -o json` for each tab. Confirm both report `net::ERR_CONNECTION_REFUSED` in `load_error.code`.
23. Start a popup during a headless-to-desktop switch. Confirm that the switch completes and only the migrated tabs remain.
24. Interrupt a tab's event stream during a switch. Confirm that only working drivers report `ready` after rollback or commit.
25. Start another profile switch with three awake tabs and one sleeping tab. Keep the first tab open.
    As the operator, send a DELETE request for one awake sibling and the sleeping sibling during the switch.
26. Verify both requests succeed. Confirm that only the surviving tabs appear in `migrated_tabs`.
    Check the survivors' IDs and runtime. Reconnect and verify that neither closed tab returns.
    Repeat with a failed switch. Verify that the survivors keep the original runtime and both closes still hold.

## Open pages with the desktop app connected

1. Open a page from a Browser window as the operator. Verify that the same window selects the page.
2. Close the window and focus the composer. As the operator, open a desktop page from the CLI. Repeat through HTTP.
   Check that the correct Browser opens and selects the page. Verify that the composer retains focus.
   - Repeat when no window can show the page. Check that both calls return a tab with `state: "dormant"`.
   - Open a desktop link in the background. Verify its tab shows the address and sends no page request until selection.
   - Repeat through HTTP with `background: true`. Verify a desktop page waits for selection and a headless page loads immediately.
3. Record the open tab and active page counts. Have an agent name that desktop browser profile in `browser_profile`.
   Expect `browser_desktop_unavailable` with `cause: "background_unsupported"`. Verify no new tab, active page or window.
4. Repeat with `runtime: "desktop"` alone, then with `reveal: true` as well. Verify the same refusal and counts.
5. Omit both `runtime` and `browser_profile`. Verify `headless` and `compozy_agents` with and without `reveal: true`.
   Take control and release it. Verify the same tab ID, `home_session_id`, group, position and `origin.creator_kind=agent`.
   As the operator, select **Agents** and open a page with **Auto**. Verify a stream without a desktop fallback notice.
   Repeat with **Streamed**. Request a switch to the desktop runtime and verify that the page stays headless.
6. Have an agent open a tab in a new named headless profile. Let it sleep. Start that profile in the app.
   Have the agent request the dormant tab. Expect `background_unsupported`. List the tabs and confirm the tab stays asleep.
   Select it as the operator in a window. Verify the same ID wakes in the desktop runtime.

## Profile and All Projects coverage

- Open a project tab and a User tab with Auto. Expect one runtime. Reject an agent switch across owners.
- Switch as the operator. Interrupt the daemon after the global commit. Restart and restore a dormant sibling.
- Confirm every sibling uses the committed runtime. Remove a project and confirm the other tab remains usable.

## Previous evidence

2026-12-19 · Local scope. DevTools paused automation. A new snapshot succeeded after the inspector closed. Two desktop guests kept their IDs and login after an explicit profile switch. The response warned about localStorage and IndexedDB.

## Use a custom daemon socket

1. Set `[daemon] socket` to an accessible custom path in the test home. Start the daemon and desktop app.
2. Verify that `daemon.json` contains the absolute path and `compozy browser status -o json` reports `desktop_bridge: true`.
3. Open a page on **This computer**. Repeat with the default socket.
4. In the isolated lab, make the socket inaccessible before the app connects. Open Browser.
5. Verify that Browser reports the socket connection problem. Restore access and verify that the notice disappears.
