# QA Run Report — 2026-12-24 — Browser Quality

- **Scope:** Browser Quality (#2511) with the corrections of #2535. A manual walk of the changed scenarios and a measurement on real displays.
- **Cadence tier:** targeted
- **Build:** `12e07d374` · packaged macOS app of the E2E build · Apple M4 Max
- **Environment:** Isolated home, port, socket and Electron user data. Local fixture pages. No live provider, no real account, no second computer.
- **Displays:** Built-in Retina 2× (3024 × 1964) · DELL U2724DE 1× (2560 × 1440 at 120 Hz) · ARZOPA 2× (1280 × 800 points)
- **Started:** 2026-12-24T09:20:00-03:00 · **Status:** ended early, by decision of the lead

## Boundaries

- The operator uses this computer during the walk. The app window opens without the focus.
- Playwright and CDP send all input. No step uses the system pointer or system keys.
- A step that needs a focused app window is `Blocked (needs human verify)`.
- No step disconnects a display, closes the lid, suspends the computer or changes a system setting.
- The E2E build differs from the release build in its bundle ID, its signature and its test hooks.

## Personas

| Persona | Device / Network / Locale | Charter |
|---|---|---|
| Iris | Desktop / local / en-US | CH-integrated-browser-iris |
| Bruno | Desktop / local / en-US | CH-integrated-browser-bruno |
| Marina | Desktop / local / en-US | CH-integrated-browser-marina |
| Ada | Desktop / local / en-US | CH-integrated-browser-ada |
| Vera | Desktop / local / en-US | CH-integrated-browser-vera |

## Flows in Scope

- [Review a workspace page with an agent](../journeys/J-integrated-browser.md)

## Session Matrix & Results

| # | Block | Scenario | Steps in scope | Persona | Status | Issue |
|---|---|---|---|---|---|---|
| 1 | 1 | BR-browser-reconnect-remote-viewer | 8, 9, 12, 13 | Iris | Blocked (human decision) | [annotate-start](../bugs/BUG-20261224-browser-annotate-start.md); [config-set](../bugs/BUG-20261224-browser-config-set.md) |
| 2 | 1 | BR-browser-move-between-displays | 1–5, 17–19 | Bruno | Blocked (human decision) | [display-scroll](../bugs/BUG-20261224-browser-display-scroll.md); [native-seam](../bugs/BUG-20261224-browser-native-seam.md) |
| 3 | 2 | Measurement: input to picture | 1× and 2× displays | Iris | Blocked (human decision) | The p95 target is not met at the default limit |
| 4 | 3 | BR-browser-use-page-files | Dialogs and HTTP sign-in | Bruno | Blocked (human decision) | [iframe-prompt](../bugs/BUG-20261224-browser-iframe-prompt.md); [reload-post](../bugs/BUG-20261224-browser-reload-post.md); [take-focus](../bugs/BUG-20261224-browser-take-focus.md) |
| 5 | 3 | BR-browser-close-tab | 17 | Bruno | Pass | |
| 6 | 3 | BR-browser-switch-runtime | 17 | Bruno | Blocked (needs human verify) | The native pop-up needs a window with the system focus |
| 7 | 4 | BR-browser-close-tab | 1–12, 19–24, 26–32, 34–42 | Bruno | Pass | |
| 7b | 4 | BR-browser-close-tab | 13, 43 | Bruno | Blocked (needs human verify) | A read-only view needs a paired device |
| 8 | 5 | BR-browser-take-control | All | Marina | Blocked (human decision) | Fails at steps 1, 3 and 13 and at slow page step 1. Five bugs. |
| 9 | 6 | BR-browser-restore-window | Restore a page position, Restore a native session | Bruno | Blocked (human decision) | [back-first-page](../bugs/BUG-20261224-browser-back-first-page.md); [wake-stop-blank](../bugs/BUG-20261224-browser-wake-stop-blank.md); [cookie-window](../bugs/BUG-20261224-browser-cookie-window.md) |
| 10 | 7 | BR-browser-open-worktree-server | 18–21 | Bruno | Blocked (human decision) | [cert-navigate-ok](../bugs/BUG-20261224-browser-cert-navigate-ok.md); [agent-stop](../bugs/BUG-20261224-browser-agent-stop.md); [cert-empty-card](../bugs/BUG-20261224-browser-cert-empty-card.md) |
| 11 | 8 | BR-browser-keyboard-shortcuts | 1–15 | Bruno | Blocked (needs human verify) | No defect. Real keyboard, clipboard and second client are open. |
| 12 | 9 | BR-browser-wake-on-error | All | Ada | Pass | |
| 13 | 9 | BR-browser-guard-navigation | 1–8, native request count | Vera | Blocked (human decision) | [native-card-reload](../bugs/BUG-20261224-browser-native-card-reload.md) |

A row with a defect that this run did not correct is `Blocked (human decision)`. The walker does not correct defects, so the lead must decide.

## Step Results

### Block 1 — sharpness and displays

| Scenario | Step | Result | Observed |
|---|---|---|---|
| reconnect-remote-viewer | 8 | Pass | On the Retina display, the picture is 2358 px wide for 1179 CSS px in each frame of the scroll. |
| reconnect-remote-viewer | 9 | Fail | The stream part passes. **Annotate** fails at random. See the text after the table. |
| reconnect-remote-viewer | 12 | Pass | On one page, the 1× viewer gets 589 × 555 px and the 2× viewer gets 1178 × 1110 px. |
| reconnect-remote-viewer | 13 | Pass | No stream runs while both panes are hidden. The first frame after the reveal is 1080 px wide for 540 CSS px. |
| move-between-displays | 1–5 | Fail | A page on **This computer** loses its scroll position from 1× to 2×. The text, the tab IDs, the load time, the runtime, the density and the click positions are correct on the three displays. |
| move-between-displays | 17 | Pass | Tabs keep 150% and 100% after a link and after **Zoom In** in the app menu. |
| move-between-displays | 18 | Pass | Density 2 at 100%. The screenshot is 1178 × 1110 px and the agent snapshot is 589 × 555 px. A split of 660 CSS px gives 1319 or 1320 px at 90%, 100%, 110% and 125%. |
| move-between-displays | 19 | Pass | A new `render_density` does not change the open page. After a restart, the density is 1 and the four corners receive clicks. |

Notes for `reconnect-remote-viewer` step 9:

- Slow link with 120 ms round trip and 20 Mbit/s: 25.0 and 25.5 fps at a load of 6. The decode queue p95 is 0.3 ms. One sharp picture comes after the stop.
- A run at a load of 38 gave 16.2 fps. That number is not reliable.
- With a second viewer on a fast link, the slow viewer drops to half the width. The fast viewer keeps the full width in all 126 frames.
- The pointer, the cursor, the select menu and the full-size screenshot are correct on the slow link.

Other observations:

- With the tooltip of **More** open, the first Escape sometimes does not close the menu. It was not isolated, so it has no bug.
- Clicks in the last pixels of the right edge can reach the overlay scroll bar of macOS. That is not a defect.

### Block 3 — dialogs and sign-in

| Scenario | Step | Result | Observed |
|---|---|---|---|
| close-tab | 17 | Pass | The opener got its new title in 10 of 10 sign-ins, 154 to 251 ms after the click. Browser selected the opener with no notice, and the tab order did not change. ×, Command+W on the strip and Command+W in the page also returned to the opener. When the opener closes first, the pop-up closes with it, by design, and Browser selects the neighbor. |
| switch-runtime | 17 | Partial | The product opens a native pop-up only from a page with the system focus. The lab window does not have it. With that one check replaced in the lab, the opener got its new title in 10 of 10 sign-ins. The pop-up could not read the daemon address, a `file:` address or a `compozyos:` address, and it has no Node.js functions. |
| use-page-files | 7, 8 | Pass | The agent click returns `ok: false` and `dialog_pending: true`. After the answer, the next agent action succeeds. |
| use-page-files | 9, 11 | Pass | On a streamed page there is one release after the answer, for the mouse and for Enter. On **This computer**, the mouse gives one release. A key released while the dialog is open gives none to the page. The synthetic key does not prove the same result for a real key. |
| use-page-files | 12 | Pass | A double-click opens one dialog. The second click does not run. |
| use-page-files | 13 | Partial | Enter and Shift were released during the dialog. The page got both releases after the answer. The mouse button was not in the same sequence. |
| use-page-files | 23 | Pass | After a transfer and its return, the page got one answer. |
| use-page-files | 24 | Not walked | Browser refuses a navigation while a dialog is open, so the document cannot change that way. |
| use-page-files | 26, 27 | Pass | No **OK** shows before the transfer. **OK**, **Cancel** and Escape each give one answer on both runtimes. No session ID shows. |
| use-page-files | 28 | Pass | An alert has only **OK**. **Stay** and **Leave** work on both runtimes. |
| use-page-files | 29 | Partial | The title names the host that asked, `127.0.0.1` or `localhost`. The lab has no `staging.example.org`. |
| use-page-files | 30 | Fail | See the list after the table. |
| use-page-files | 38 | Fail | `prompt()` returns the text, an empty text and `null` in the main page. In a frame on **This computer** it stops with an error. |
| use-page-files | 31–37, 39 | Not walked | Steps 31 and 34 to 37 need changed daemon answers. The file chooser is not in the scope of this block. |

`use-page-files` step 30 on **This computer**:

- The form closes after 300.0 s, 1 of 1. **Reload** opens a new form, and the correct password loads the page. A streamed form has no limit and was open after 333 s.
- Pass: the form opens above the page, its four controls accept a click, and it stays on its window in a split and after a resize.
- Pass: the form hides with its window and returns with an empty form. The hidden page goes to sleep, so it makes a new request.
- Pass, the new focus step of #2535: after **Reload** with the keyboard and a wrong password, an empty form opens and holds the focus. Tab and the typed text go into the form. The streamed page gives the same result.
- Pass: **Cancel** shows the 401 content. The correct password loads the page in the same tab. A search of the lab home for both passwords and their encoded form found nothing.
- Pass: **Leave** continues a typed address, **Back** and **Reload** one time. A form needs the action again, and the server then gets one `POST`. **Reload** of the result sends one `GET`.
- Pass: a navigation away removes the form, and a return opens a new one. Command+W and the row in Start close the tab with the form open.
- Note: the form covers the tab strip of its window, so × does not accept a click while the form is open.
- Fail: after **Take control**, the focus stays in the page behind the form. The transfer itself takes about 0.2 seconds.
- Observation, 1 of 23 tries: after **Take control**, the strip showed **Transferring control…** and no form. It did not occur again.

**Reload** of a streamed form result sends the `POST` again without a question, 4 of 4. The run notes of Browser Quality already record it as known.

### Block 4 — close and reopen pages

`BR-browser-close-tab`, streamed pages except where the row says **This computer**.

| Step | Result | Observed |
|---|---|---|
| 1–5 | Pass | Command+W closes in 42 ms with no dialog and no toast. The next page keeps its form text. Two clicks on × close one page and show no error. |
| 6 | Pass | Each page closes at once: controlled by an agent, watched by a monitor, with a sign-in request, asleep, loading, in a runtime change, and with a **Leave** handler. On **This computer**, the question appears. With DevTools open, × closes DevTools and shows the question. **Stay** keeps the text. The session cookie stays after the last page of the profile closes with DevTools open. |
| 7, 8 | Pass | The next agent call gives `closed_by_user`. The monitor ends with `browser_closed` and the sign-in request ends with `tab_closed`. |
| 9–12 | Pass | **Close idle tabs** closes the sleeping page only. **Close all** asks nothing. The last page closes its window, 3 of 3. The window close button keeps the pages. |
| 13, 43 | Blocked | A read-only view needs a paired device. |
| 19–21 | Pass | After a simulated error 500, the page returns to its place with its text. **Try again** closes it. A dismissed message does not return. |
| 22, 23 | Pass | Start lists the two failed pages with "2 tabs could not close." For the last page, the window closes and a toast offers **Retry**. |
| 24 | Pass | A page that is already closed gives no error. |
| 26–28 | Pass | The newest page returns first, with the same ID, address, group and order. The form text does not return. The zoom part was not walked with a changed zoom. |
| 29–32 | Pass | The window and its page return. A private page does not return. After 11 seconds, a reopened page is still open. With nothing to return, the shortcut changes nothing. The two-project part of step 29 was not walked. |
| 34–37 | Pass | The next page shows in 96 ms. A pinned page ignores the middle button and closes from its menu. |
| 38–42 | Pass | A collapsed group shows its name and number, also after a reload. Its last page returns to the same color. A failed page returns to its group with a message. Start opens with the focus in the address field. |

Observations without a bug:

- When a page returns to a collapsed group, the page shows but the strip marks no tab.
- When the only page closes during a runtime change, the change request ends after 10 seconds with `browser_desktop_unavailable`. The profile stays usable.

### Block 5 — take and return control

`BR-browser-take-control`. The agents are mock sessions that call the real Browser tools.

**Inspect the page and interrupt input**, streamed page

| Step | Result | Observed |
|---|---|---|
| 1 | Fail | The toolbar shows the name and **Take control**. The agent pointer never appears ([agent-pointer](../bugs/BUG-20261224-browser-agent-pointer.md)). The name changes to **New session** between calls ([agent-name-flip](../bugs/BUG-20261224-browser-agent-name-flip.md)). |
| 2 | Pass | **Take control** appears at the click. The page gets no click and no character. The agent keeps control. |
| 3 | Fail | The agent gets `browser_control_lost` and the page keeps its size. When the page is busy for 1.5 s, the page locks ([take-stuck](../bugs/BUG-20261224-browser-take-stuck.md)). |
| 4–6 | Pass | Control becomes unclaimed. Only the new action arrives. A pointer move takes nothing, a press takes control. |
| 7 | Pass | The page gets the typed text after **Take control**. |
| 8 | Blocked | A viewer with read access needs a paired device. The **All profiles** part was not walked, because the pointer does not appear. |
| 9 | Pass | Two panes, dark and light. Command+F opens the search of the pane that has the focus, 3 of 3. See the observation about Escape. |
| 10 | Pass | One refresh failed with error 500. The page did not load again and the address draft stayed. |
| 11, 12 | Pass | **Release control** works. After DevTools closes, the same native page accepts a click. |
| 13 | Fail | The bar shows 1/2 and 2/2, but the page has no highlight ([find-highlight](../bugs/BUG-20261224-browser-find-highlight.md)). |
| 14 | Pass | The page stays unclaimed and the journal does not grow. |
| 15 | Pass, in part | Scroll, Find and zoom work, and the next agent action succeeds. Copy was not walked, because it changes the clipboard of the operator. |

**Read the control state in the toolbar**

| Step | Result | Observed |
|---|---|---|
| 1 | Pass | "qa-c uses this page. You can scroll, find, zoom and copy." |
| 2 | Pass | At 590 px the name becomes an icon. **Take control** keeps its label. |
| 3 | Pass | "You have control. 2 waiting" |
| 4 | Blocked | Needs a paired device. |
| 5 | Pass | The sign-in request and DevTools each show a strip above the page. |
| 6 | Blocked | Needs a person with a screen reader. |

**Load a slow page and search from the address field**

| Step | Result | Observed |
|---|---|---|
| 1 | Fail | In a page that is already open, the slow page is visible and accepts clicks. A new tab does not open ([open-waits-load](../bugs/BUG-20261224-browser-open-waits-load.md)). |
| 2, 3 | Pass | **Still loading** and **Stop** after 10 s, with a 2 px progress line. The page does not move. **Stop** keeps the content. Also on **This computer**. |
| 4 | Pass | A fast page shows no line in samples each 20 ms, on both runtimes. |
| 5 | Pass, in part | For `react`, the first and selected suggestion is the search. The walk did not press Enter, to send nothing to an external site. |
| 6 | Pass | With `127` for a local host, the rest is selected text. After Backspace the search is first. `github.com` was not visited. |
| 7 | Pass | With a simulated composition, Enter opens no page. |

**Wait for control**

| Step | Result | Observed |
|---|---|---|
| 1–5 | Pass | `release_after_seconds: 30`. The wait ends after 29.7 s while the pointer moves and the wheel scrolls. A wait of one second gives `matched: false`. The walk used the `browser_wait` tool and not the CLI. |
| 6, 7 | Pass | Both waits succeed. The second agent gets `browser_control_agent_conflict`. |
| 8 | Not walked | Needs a second viewer. The assignment permits one browser at a time. |
| 9, 10 | Pass, in part | Control stays past 33 s with a dialog, a file chooser, a sign-in, an annotation and DevTools. `held_by` is correct for the first three. An annotation gives `browser_annotating` and DevTools gives `browser_devtools_open`. The tab says **Needs you to answer a dialog**. The mark on the session button and the second viewer were not walked. |
| 11 | Pass | `browser_tab_not_found` with `reason: "closed_by_user"`. |

**Inspect a visible desktop page**

| Step | Result | Observed |
|---|---|---|
| 1, 3, 5, 7–12 | Pass | The viewer gets 0 picture frames. While the agent has control, presses and keys do not arrive and scroll works. After **Take control**, one key arrives one time. A hidden page disconnects its viewer, and the return keeps the owner. |
| 2, 6 | Blocked | The keyboard focus of the system needs a person. The key tests of steps 5 and 7 pass. |
| 4 | Fail | The toolbar shows the control state, but the agent pointer does not appear. |
| 13, 14 | Not walked | Planned for the second walk with a short `idle_tab_timeout`. |
| 15, 16 | Pass | In 5 races there is one owner each time. When the agent wins, the key does not arrive. |
| 17–19 | Pass | With the session list held back, the owner stays correct after **Take control** and after **Return to agent**. |
| 20–22 | Pass | One press and one release each time. The agent keeps control. |

**Check the previous desktop app with the new daemon:** blocked. The lab has no v0.8.14 app.

Observations without a bug:

- When Command+F starts from the page, Escape moves the focus to the **More** button and not to the page. The next typed text is lost, 3 of 3. A component test expects this focus.
- With `held_by`, the error still says "Control ends after 30s without input". That is not correct while a dialog or a sign-in holds control.

### Block 6 — restore pages

`BR-browser-restore-window`, only the two sections in scope. "Native" is a page on **This computer**.

**Restore a page position**

| Step | Streamed | Native | Observed |
|---|---|---|---|
| 1 | Fail | Pass | On a streamed page, **Back** is available on the first page and opens an empty page ([back-first-page](../bugs/BUG-20261224-browser-back-first-page.md)). |
| 2, 3 | Pass | Pass | The scroll returns to 800 px, with one GET and no POST. The idle limit was 10 to 25 seconds. |
| 4 | Pass | Pass | The order is 2, 1, 2, 3 with one GET each. No form repeats. |
| 5 | Pass | Pass | After a restart of the app and the daemon, **Back** and **Forward** work and the same page, runtime and profile return. |
| 6, 7 | Pass | Pass | **Forward** is not available after a new address. The page shows the new content. |
| 8 | Pass | Not walked | The Incognito tab closes at the idle limit. The restart part was not walked. |

**Restore a native session**

| Step | Result | Observed |
|---|---|---|
| 1, 2 | Fail | The first request has the session cookie when the app closes 12 s or more after the sign-in, 2 of 2. When it closes sooner, the request has an older cookie, 3 of 3 ([cookie-window](../bugs/BUG-20261224-browser-cookie-window.md)). |
| 3, 4 | Pass | After the restart, the page asks again. **Cancel** shows the 401 content of the site. |
| 5 | Fail | Loading ends, but the tab loses its address ([wake-stop-blank](../bugs/BUG-20261224-browser-wake-stop-blank.md)). |
| 6 | Pass | The new address opens and stays. |
| 7 | Pass | The tab closes in 1.4 s with no message. |
| 8 | Pass | With DevTools open for one page, a second saved page wakes. |

Observations without a bug:

- A sleeping streamed page with a server that never replies shows no sign of loading and no **Stop** for 30 seconds. It then shows **Tab unavailable** with **Retry**. This is the same wait as [open-waits-load](../bugs/BUG-20261224-browser-open-waits-load.md). The second walk repeats it.
- When the lab reloads the CompozyOS window soon after a native open, the page can load a second time. Pages from Start load one time, 3 of 3. Block 9 counts the requests.

### Block 7 — local servers, errors and certificates

`BR-browser-open-worktree-server`, steps 18 to 21. "Native" is a page on **This computer**.

| Step | Streamed | Native | Observed |
|---|---|---|---|
| 18, operator | Pass | Partial | Native: only the card, **Stop** and **Retry** were walked. The card has the address and **Stop**. The page opens one time, 1.0 s after the server starts, also after a change of control. After **Stop**, it does not open alone, and **Retry** opens it. |
| 18, data | Pass | Not walked | `waiting_for_server` has the address and the start time. The CLI shows `Waiting … since 11:42:12` and `Aguardando … desde 11:42:12` for the same time. |
| 18, hook | Pass | Not walked | The automatic retry and its redirect have the actor `system`. |
| 18, agent | Fail | Not walked | After the agent releases control, the page opens and the tab stays free. The agent cannot send **Stop** ([agent-stop](../bugs/BUG-20261224-browser-agent-stop.md)). |
| 18, second viewer | Blocked | Blocked | It needs a second viewer that only reads. |
| 19 | Pass | Pass | "We could not find this site" has **Retry**. "A rule blocked this page" has only **Go back**. The icons are different. |
| 19, no network | Blocked | Blocked | It needs a disconnected network, and the emulation of Electron had no effect. |
| 20, card | Pass | Pass | The first request shows the error, with 0 requests at the server. The fingerprint is the same as in the file. **Trust and open** loads the page, and a second open does not ask. |
| 20, replacement | Pass | Pass | A new certificate asks again. A replacement with the card open trusts nothing, sends 0 requests and shows the new fingerprint. |
| 20, CLI | Pass | Pass | An old ID, an ID after a port change and an ID after a replacement get HTTP 409. The log has no `browser.certificate.trusted` for them. |
| 20, hook | Pass | Not walked | The retry has the actor `human` and no agent session ID. After the agent releases control, it does not get control again. |
| 20, clear and Incognito | Pass | Pass | Browser asks again after a clear of the profile. A new Incognito tab asks again after the last one closes. |
| 20, agent | Fail | Not walked | The CLI refuses an agent with `browser_operator_only`. The reply of `navigate` reports success ([cert-navigate-ok](../bugs/BUG-20261224-browser-cert-navigate-ok.md)). |
| 20, App and linked computer | Blocked | Blocked | The lab has no App with Browser access and no second computer. |
| 21 | Fail | Pass | Streamed: there is no **Trust and open**, but the card has empty fields ([cert-empty-card](../bugs/BUG-20261224-browser-cert-empty-card.md)). Native: the page loads with its style and image. The page is hidden while a card shows. |
| 21, stopped server, clear | Not applicable | Pass | **Retry** shows the page again. After a clear, a replacement shows the new certificate, and the first one asks again. |

Replies for [cert-navigate-ok](../bugs/BUG-20261224-browser-cert-navigate-ok.md):

- `browser_navigate` to `https://localhost:<port>/`: `http_status: 200`, `load_error: ""`, `url: "http://127.0.0.1:<port>/react"`, `title: "React docs"`.
- `browser_get` after it: `load_error.code: "net::ERR_CERT_AUTHORITY_INVALID"`.
- `browser_navigate` to an unknown name: `load_error: "Chromium could not load the page."`

Observations without a bug:

- On a native page, the certificate card after the first page of a tab has no **Go back**. The streamed card has it.
- After the operator trusts a certificate in a free tab, the request for the icon has the actor `agent` and the session ID of the agent that opened the tab. The page request is correct.
- The lab guard hook has a limit of two seconds. With a load average above 35 it expired two times, and Browser blocked the request as documented.

### Block 8 — keyboard shortcuts

`BR-browser-keyboard-shortcuts`, steps 1 to 15. "Native" is a page on **This computer**.

**Method and its limit.** The lab must not take the focus of the operator or use the system keyboard. The streamed page got its keys through CDP. The native page got keys through CDP with the key codes of macOS, so that the app reads them before the page. The app sends a shortcut to CompozyOS only when the page has the focus of the system. The lab window does not have it, so the lab replaced only the answer of `isFocused()` for its own native pages. Without that change, a shortcut did nothing, as the code requires. The native column therefore does not prove the behavior with a real keyboard and the system focus.

| Step | Streamed | Native | Observed |
|---|---|---|---|
| 1, 2 | Pass | Pass | Start opens in the same Browser. The text goes to the address field and not to the page, also from an iframe of another site. |
| 3 | Pass | Pass | The address field keeps its focus and its text. |
| 4 | Pass | Pass | The page closes and returns. An Incognito page does not return, by design. |
| 5 | Pass | Pass | Next and previous page, also from Start. In **All projects**, the first tab opens in its project and the last one in **User**, with no question. |
| 6 | Pass | Pass | Both keys select desktop tabs. |
| 7, 8 | Pass | Pass | The palette opens one time for a page that does not use Command+K. Only the page reacts when it uses it. |
| 9 | Pass | Pass | The same result in an iframe of another site. The first click puts the cursor in the field, also after a change of tab. |
| 10 | Pass | Pass | No command runs on the new page, 1 of 1 for each. |
| 11, first click from a web client | Blocked | Blocked | They need a second client. The assignment permits one browser at a time. |
| 12 | Pass, in part | Pass, in part | Select all, undo, redo, Option+Left, Option+Delete and Command+Left change only the field. Streamed: a held arrow stops at the release, and the numeric keypad and the right Shift key type the correct text. Copy, cut and paste were not walked, because they change the clipboard of the operator. On the native page, select all, undo and redo ran as the commands of the Edit menu. |
| 13 | Pass | Pass | The text becomes bold and the sidebar does not change. |
| 14 | Pass | Pass | The page loads one time. CompozyOS does not reload. |
| 15 | Pass, in part | Pass, in part | CompozyOS does not reload on Start and on an error view. It uses the key, so the **Reload** item of the app menu does not get it. The page that is asleep stays for the second walk. |

Open for a person with a real keyboard: steps 2, 4, 7 and 12 on **This computer**, and copy, cut and paste.

### Block 9 — wake on error and guard

`BR-browser-wake-on-error`, all steps, on the headless runtime with an agent:

| Step | Result | Observed |
|---|---|---|
| 1, 2 | Pass | The same request returns the same monitor ID. The threshold 503 has a different ID. |
| 3, 4 | Pass | The idle limit was 25 seconds. Two tabs without a watch went to sleep. The watched tab did not, and its status 500 fired only the watch for 500, 51 s after the last action. The wake has only the event and the tab ID. |
| 5 | Pass | The remaining watch gets `browser_closed`. |
| 6 | Pass | `console_error`, `url_match` and `text_match` each fire one time. |
| 7–10 | Pass | 100 warnings do not fire the watch. The filtered page has 100 warnings, and `after_seq` returns only the new one. One console error gives one wake. |
| 11, 12 | Pass | One wake and one stack without the secret values. A rejected promise has `source: "rejection"`. The missing image has one network entry. |
| 13 | Pass | After `compozy daemon restart`, the owner gets `browser_unavailable` one time. `compozy daemon stop` stops the sessions on purpose, so it cancels the watch. |

The walk used a secret query value and passwords in exceptions, not a value from Vault.

`BR-browser-guard-navigation`, steps 1 to 8. "Native" is a page on **This computer**.

| Step | Streamed | Native | Observed |
|---|---|---|---|
| 1–3, link, form, redirect | Pass | Pass | One guard call for each request, and 0 requests at the denied destination. |
| 1–3, popup | Pass | Pass | One guard call and 0 requests. The native popup opens a tab with the card. The streamed popup opens no tab and shows no message. |
| 2, DevTools open | Not applicable | Pass | Link, form, redirect and popup: one guard call for each request and 0 requests. The page stays and shows no card. |
| 4 | Pass | Not walked | A required timeout gives `browser_navigation_blocked` in 2.1 s with 0 requests. An optional timeout lets the page open in 3.2 s. |
| 5, 8 | Pass | Not walked | The four events have the correct workspace, tab, owner session and time. They have only the origin of the address. They have no query value and no console text. |
| 6, card | Pass | Pass | The card shows without **Retry** for a denied link and a denied address. The streamed card shows about 0.2 s after the click. |
| 6, window reload | Pass | Fail | The native card is gone and the page loads again, 4 of 4 ([native-card-reload](../bugs/BUG-20261224-browser-native-card-reload.md)). |
| 6, **Back** | Pass | Pass | One **Back** shows the second page and removes the error. |
| 7 | Pass | Pass | A permitted page gives HTTP 200 after each denial. |

Native request count: an open from Start sends one `GET`, 3 of 3. An open through the API sends one `GET`. A reload of the CompozyOS window sends one more `GET`, because the app creates the page again.

Observation: for a redirect on a native page, the guard gets `is_redirect: false`. For the streamed page, it gets `true`.

## Measurement

Time from an input to its picture, with the method of E2E-014. The page is 1179 × 555 CSS px. The target is a p95 below 100 ms. A sample is reliable when the load average is 16 or less. The computer has 16 cores.

| Display | Page density | `stream_max_fps` | p50 of each sample (ms) | p95 of each sample (ms) | Load average | Reliable | Target |
|---|---|---|---|---|---|---|---|
| Retina 2× | 2 | 30 (default) | 111.7, 102.8, 99.7, 99.9, 104.3 | 132.9, 132.3, 129.5, 133.5, 130.3 | 8.0–9.5 | Yes | Not met |
| ARZOPA 2× | 2 | 30 (default) | 109.9, 105.5, 108.3, 116.5 | 139.9, 128.6, 139.2, 142.2 | 6.6–7.7 | Yes | Not met |
| DELL 1× | 1 | 30 (default) | 94.8, 94.4, 102.3, 82.9 | 121.3, 131.3, 130.0, 110.9 | 7.3–8.3 | Yes | Not met |
| Retina 2×, two viewers | 2 | 30 (default) | 101.2 | 135.8 | 5.9–6.4 | Yes | Not met |
| Retina 2×, slow link | 2 | 30 (default) | 237.3, 267.9 | 490.3, 451.1 | 5.9–6.3 | Yes | No target |
| Retina 2×, `render_density = 1` | 1 | 30 (default) | 81.2, 90.7, 78.4 | 107.8, 112.1, 101.4 | 12.1–13.7 | Yes | Not met |
| DELL 1×, `render_density = 1` | 1 | 30 (default) | 86.0, 92.1, 99.1 | 115.2, 114.6, 140.1 | 11.3–11.5 | Yes | Not met |
| Retina 2× | 2 | 60 | 88.8 | 101.7 | 8.7 | Yes | Not met, by 1.7 ms |
| Retina 2× | 2 | 60 | 77.9, 78.8, 69.7, 93.3, 84.6 | 90.8, 84.7, 84.7, 106.6, 100.4 | 22–55 | No | Not repeated |
| DELL 1× | 1 | 60 | 68.9, 55.0, 60.1, 72.2, 62.9, 70.8 | 84.5, 71.3, 71.4, 87.8, 78.7, 86.2 | 19–45 | No | Not repeated |

The painted rate is 29.2 to 29.7 fps on a fast link. The limit of 60 does not change the painted rate, but `capture_p95_ms` falls from 27–32 to 0. The first samples of `render_density = 1` had a load of 24 to 59 (p95 125 to 144 ms). The second samples replace them.

The default limit of 30 thus adds about one frame of wait. This is an inference from the counters and not a confirmed cause.

## Disclosures

- Each start of the lab app makes it the default handler of `compozyos://` for this macOS user. A helper restores `com.compozy.os` after each start. The first change lasted about one minute.
- The first daemon starts of the lab launched the `agy` and `copilot` adapters to find models. They sent no prompt. The lab configuration then disabled model discovery.
- For the native pop-up, the lab process replaced `BrowserWindow.show` with `showInactive`, so the window did not take the focus from the operator. It also made one page report the focus.
- The lab adds an empty dialog listener to Playwright. Without it, Playwright answers the dialogs of a native page.
- DevTools opened in its own window without the focus. The lab process replaced the options of `openDevTools` for this.
- The lab closed 12 old windows of its own desktop, to show two panes.
- Mistake of the walker: a click at a fixed position selected **Update** in the lab app. The lab app downloaded v0.8.16 from the public release, and the installation failed because the bundle ID is different. The lab build, the lab binary and `/Applications/CompozyOS.app` did not change. The files of the attempt are in the cache of the lab bundle ID.
- For block 8, the lab replaced the answer of `isFocused()` for its own native pages. See the method in block 8.
- The lab data stays in its temporary home and in the QA lab directory. The caches of the lab bundle ID stay in the user's cache directory.
- For blocks 7 and 9, the lab configuration had one guard hook and four observer hooks. They call a local script that writes to a temporary directory.
- The lab opened `example.com` one time, and resolved `localtest.me`, a public name for `127.0.0.1`.
- The lab configuration disables update checks and uses mock agents. The lab removed the custom daemon socket, because of [custom-socket](../bugs/BUG-20261224-browser-custom-socket.md).

## Defects

"Fixed, not retested" means that a merged pull request has a commit for the defect. The walker matched the defect and the commit by its title. No walk ran on a build with these commits.

| State | Defects |
|---|---|
| Fixed in #2539, not retested | display-scroll, native-seam, config-set, iframe-prompt, take-focus, take-stuck, open-waits-load, agent-name-flip, annotate-start (also #2548) |
| Fixed in #2548, not retested | wake-stop-blank, cert-navigate-ok, cert-empty-card, agent-stop (text of the skill) |
| Open, with an issue | custom-socket #2537, reload-post #2540, agent-pointer #2543, find-highlight #2544, cookie-window #2546, back-first-page #2547 |
| Open, without an issue | native-card-reload |

## Steps Not Walked

**The second walk.** It did not run, because the lead closed the session before a second build. No correction of #2539 or #2548 has a manual walk. These steps are open on a build of `main`:

- `move-between-displays` 1 to 5, and `reconnect-remote-viewer` 9 and 46.
- `take-control`: **Take control** after 1.5 s, 250 ms and no delay, with the owner and the epoch before and after. Also "Open a new tab before the first byte", the window that stays on **Connecting…**, **Reload** in the tab menu, the agent name, and native steps 13 and 14 with a short `idle_tab_timeout`.
- `use-page-files`: a prompt from a frame, and the focus after **Take control**.
- `restore-window` on both runtimes: **Stop**, **Reload** and a manual scroll during a slow load, and a sleeping page with a silent server.
- `open-worktree-server`: the reply of `navigate` after a certificate error on both runtimes, a download and a 204 with `navigate`, and the card of another host. Also check that the skill does not tell an agent to use Stop.
- `keyboard-shortcuts` 15 with a page that is asleep.
- The split line beside a native page, toward and away from the page.

**The latency measurement.** These numbers are for `12e07d374` only:

- The measurement on a build with the corrections did not run. #2539 and #2548 change the pacing of the pictures, so the numbers can be different.
- `stream_max_fps = 60` has one reliable sample on Retina and none on the 1× display.

**Parts of the assigned blocks:**

- Block 3: `use-page-files` 24, 31 to 37 and 39. Steps 13 and 29 in part.
- Block 4: `close-tab` 13 and 43, the changed zoom of 26 to 28, and the two-project part of 29.
- Block 5: the **All profiles** part of `take-control` 8, copy, a second viewer, the v0.8.14 app, and a screen reader.
- Block 6: the restart of an Incognito page on **This computer**.
- Block 7: a page without a network, a second viewer, an App and a linked computer. On **This computer**, the automatic open, the hook actor and the agent parts of 18 and 20.
- Block 8: 11, the first click from a web client, and copy, cut and paste.
- Block 9: on **This computer**, the hook timeouts and the four observation events. No walk used a value from Vault.

**Steps that need a person:**

- The native sign-in pop-up with the focus of the system (`switch-runtime` 17).
- A real keyboard on **This computer**: `keyboard-shortcuts` 2, 4, 7 and 12, and the limit of a prompt that opens just after **Take control**.
- A real mouse on the split line toward a native page. The tool sent the mouse through CDP, which cannot prove that direction.
- Copy, cut and paste, because they change the clipboard.
- A screen reader, a paired device with read access, a second linked computer, and a disconnected network or display.

## Session Debriefs

### CH-integrated-browser-iris — Iris

The picture is sharp on each display, and a move does not make it blurred. The time from an input to its picture stays above 100 ms at p95 with the default limit.

### CH-integrated-browser-bruno — Bruno

Pages, dialogs, sign-in and certificates work for normal use. Most defects occur when something interrupts the page: a silent server, a restart, a **Stop**, or a certificate error during an agent navigation.

### CH-integrated-browser-marina — Marina

The change of control was the weakest area. **Transferring control…** could stay, and a slow page blocked its own window. All shortcut results agree on both runtimes, with the limit of the method in block 8.

### CH-integrated-browser-ada — Ada

Each watch woke its owner one time, for the correct event and without page data.

### CH-integrated-browser-vera — Vera

A denied address got no request in any case. The error card of a desktop page does not survive a reload of the CompozyOS window.

## Final Status

**Verdict: not accepted for the corrected code.** The nine blocks ran on `12e07d374`, with the gaps above. The run found 20 defects. Pull requests #2539 and #2548 correct 13 of them, and no manual walk confirms these corrections. Six defects have an issue, and one is new and open.

- **Latency** — The p95 target of 100 ms is not met at the default limit on any display, with reliable numbers.
- **Scenario status** — Only `BR-browser-wake-on-error` has all of its steps walked, and it passes. The other scenarios keep their earlier status.
- **Teardown** — `clean: true` at 2026-12-24T15:05:37Z. A separate check found no process, port, socket or launch job of the lab. `compozyos://` opens the installed app.
- **Strict audit** — FAIL, with three items: the journey log has only the `web` surface, there is no separate verification report, and there is no local gate. The assignment did not permit a local gate. The rows of the journey log were written at the end, from this report.
- **Automated checks** — None ran in this session. CI is the verifier of the code.
