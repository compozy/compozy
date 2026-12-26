---
id: BR-browser-guard-navigation
area: BR
title: Prevent a denied destination from receiving a request
persona: Vera
journey: J-integrated-browser
expected: A required navigation guard blocks the destination before transmission and observers receive sanitized events.
entry_points: Browser window; browser.pre_navigate hook
qa_status: untested
bug_ids: BUG-20261219-browser-popup;BUG-20261219-browser-hooks;BUG-20261224-browser-reload-post;BUG-20261224-browser-native-card-reload
fix_status: fixed
retest_status: pending
fix_commits: 33ce93bfa
evidence: evidence/2026-12-19-integrated-browser/browser-observers-before.json;evidence/2026-12-19-integrated-browser/browser-observers-after.json;evidence/2026-12-19-integrated-browser/guard-timeouts.json
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S10 · US-017 · IT-017

1. Configure a required guard that denies a fixture destination. Record its invocations and the fixture request count.
2. Try a link, form, redirect and popup on both runtimes. Repeat with desktop DevTools open.
3. Confirm one guard invocation per request and zero requests at the denied destination.
4. Force a required timeout. Expect `browser_navigation_blocked`. Repeat with an optional timeout and confirm navigation continues.
5. Trigger navigation, a console error, control takeover and a login request on the permitted fixture.
6. Inspect the four observation events for correct ownership and absence of Vault values.
   - After a denied link and a denied address, confirm that the tab shows "A rule blocked this page" without **Retry**.
   - Reload the CompozyOS window. Confirm that the same card and address return on both runtimes.
   - Open two permitted pages in sequence. Select a denied link on the second page.
   - Select **Back** once. Confirm that the second page returns and the error disappears.
7. After each denial, navigate the original tab to a permitted page. Check for HTTP 200.
8. Confirm each observer receives the correct workspace, tab and timestamp. Exclude query values and console text.

9. Open a permitted login popup. Confirm one child tab and one request. Send a message to the opener.
10. Close the opener. Confirm its child closes. Repeat at the tab limit and verify no hidden child remains.
11. Follow a link with a delayed title. Check the URL, title and history before the periodic refresh.
12. Restart without resizing. Check the main URL and title. Verify Back and Forward at each history boundary.
13. Stop a slow load. Start another load. Repeat the old Stop request and confirm the new load continues.
   - Start a slow navigation while the previous page loads. Let the previous page finish. Confirm **Stop** remains available.
   - Delay the first byte past the command deadline. Confirm **Stop** still cancels the request without a page error.
   - Let the new document commit. Confirm that the next click reaches it immediately.
   - Delay the metadata read after the document loads. Verify HTTP 504 and `effect_may_have_committed: true`.
   - Keep one resource pending past the readiness deadline. Verify HTTP 504 and `effect_may_have_committed: true` over HTTP and UDS.
14. Open an unreachable address with a query and fragment. Retry locally. Confirm both survive and success removes the error.
15. Select text. Find a phrase across bold and plain text. Confirm the original selection stays intact.
16. Find repeated text in both directions. Close Find. Confirm control and the journal did not change.
17. Open a popup with an agent click. Confirm `popup_tab_id` identifies the child and `human_action_required` is true.
18. Let the popup close itself. Read the child. Expect HTTP 404 with `closed_by_page` and no operator notification.
19. Stop a completed load. Expect HTTP 200. Repeat after a new navigation. Expect HTTP 409 with `browser_stale_ref`.
20. Compare failures on both runtimes. Confirm that the same refused connection gives `net::ERR_CONNECTION_REFUSED` on each runtime.
21. Open a page without an icon link. Confirm the browser requests `/favicon.ico` without cookies.
22. Use an icon on a public CDN. Deny its URL with the guard. Confirm the CDN receives no request.
23. Open a 249-option country list in headless mode. Select the last country and confirm the value.
24. Copy selected text from an input, a text area and an editable paragraph. Check the clipboard each time.
25. Repeat with a password, a Vault-filled tab and a sign-in request. Confirm the clipboard stays unchanged.
26. Allow the CDN. Serve an ICO with distinct PNG colors. Confirm the tab shows the largest PNG.
27. Serve a bitmap-only ICO. Reload and check transparency. Repeat with SVG and confirm no icon appears.

28. Change history in an iframe. Confirm that the main page retains its URL, title and history.
29. Check Stop during a short load. Confirm it disappears after completion without a resize or refresh.
30. Inspect the remote and agent snapshots after a failed load. Confirm neither includes the local retry address.
31. Open an unreachable `/report?id=42#details` locally. Confirm the address bar retains the query and fragment.
32. Make the page available. Restore the window. Confirm the browser opens the full address.
33. Repeat the failure before each runtime switch or desktop reconnection. Make the page available and verify the full address.
34. Open an unreachable `/report?id=42`. Open it again with `reuse_existing`. Confirm both calls return the same tab ID.
35. Open `/report` with `reuse_existing`. Confirm the browser returns a different tab ID.
36. As an agent, open an unreachable `/report?id=42#details` in a persistent background tab. Restart the daemon without a window.
37. List tabs as another agent and as a remote operator. Confirm both see only `/report` for the dormant tab.
38. List tabs as the local operator. Confirm the full address appears. Make the page available and restore it.
39. Confirm the request includes `id=42` and the address bar retains `#details`. Restart again and verify the full URL.
   - Save a desktop tab without a window in a separate profile. Restart the daemon. Connect the desktop.
   - Confirm the tab stays dormant. Disconnect the desktop. Open a remote headless tab in that profile.
   - In another profile, open a headless window and an automatic window. Restart with the desktop connected.
   - Restore the automatic window first. Verify both windows use headless. Repeat in reverse order.
   - Use a legacy tab without a saved runtime. Set the default to headless and restart with the desktop connected.
   - Confirm the dormant list shows `auto`. Open the tab and verify it uses headless.
40. Open two tabs with `compozy browser open <url> --runtime headless --workspace <workspace>`. Record both IDs.
41. Leave one tab without a window. View the other tab once. Keep its window in the saved layout.
42. Restart the daemon before the idle timeout. List the tabs before you connect a viewer.
43. Confirm both IDs have state `dormant` and `origin.background` is false. Neither journal should contain a close entry.
44. Check another workspace and another profile. Neither list should include these IDs.
45. Close the windowless tab from the list. Check for one `close` entry and the `closed_by_user` reason.
46. Reopen the saved window. Verify its original tab ID, URL and title.
47. Check the list and the restored tab. Both must show `headless` without `runtime_reason` or a desktop fallback banner.
48. Restart again with the window visible. Request an attach ticket while the page loads. Check for HTTP 200.
49. List tabs during the restore. Confirm the saved tab appears once. Leave its viewer connected beyond the idle timeout.
50. Verify that the page still responds. Hide the window. Disconnect all viewers.
    After `idle_tab_timeout`, list the tabs. Verify that the same ID has state `dormant`.
    Check that the journal has no `close` entry for this tab.

51. Submit a POST form in a streamed tab. Select **Reload** on the result page.
    Check the server log for one POST followed by one GET without a body.
    Verify that the address stays the same and the page displays the GET response.
    Repeat from a fresh submission with the keyboard shortcut, `compozy browser navigate <tab_id> --reload` and `compozy__browser_navigate` with `reload: true`.
    Repeat after **Back** restores the form result from the browser cache.
52. Submit a form that redirects to a GET page. Scroll the page and select **Reload**.
    Check that the scroll position and both history directions stay unchanged.

On both runtimes, compare the document User-Agent and client hints with `navigator.userAgent` and `navigator.userAgentData`.
Verify the Chromium version and platform. Exclude Electron, the app name and HeadlessChrome.

On a native page, count guard requests for one document with 500 resources on an unprotected port.

1. Remove the workspace hook. Expect one document check. Add a hook in another workspace. Expect the same count.
2. Add an optional hook in this workspace. Expect 501 checks. Repeat with a required hook.
3. Block eight hooks. Request a protected origin and its blob URL. Verify denial before any hook returns.
4. Change the policy. Release the hooks. Confirm that all old decisions fail.

On a streamed page, use the same document with 500 resources and an optional hook that waits 50 ms.

1. Load the page. Expect 501 checks. Expect up to eight resource checks at the same time.
2. Let the hook hold every image. Load the page again and select a link while the images wait.
   Verify that the next document opens before the hook releases an image.
3. Deny one image. Verify that only this image is missing and that the tab shows no error card.

2026-12-19 · Local scope. Headless Chromium blocked the direct URL, link, form, redirect and popup. A required timeout blocked navigation. An optional timeout allowed it. No desktop hook or live login replay.

## Address and Find at both display densities

Repeat at device scale factors 1 and 2.

1. Open Journal. Clear a search and return through the Browser item in the window path.
2. Verify that the address field accepts text.
3. Open a tab. Change the address and press Escape to restore the current address.
4. Press Ctrl+F. Verify that Find has focus in the active tab.
5. Press Escape. Verify that Find closes and the tab stays open.

## Load a page with workers on both runtimes

1. Open a page that registers a service worker and starts a shared worker. Verify that both start and get their data.
2. Open another site in the tab. Then open the page again. Verify that it loads through the service worker.
3. Deny one address with the guard. Fetch it from each worker. Verify that the server gets no request.
4. On **This computer**, fetch a CompozyOS address from each worker. Verify that CompozyOS gets no request.
5. Close the page while a worker sends a request each second. Verify that the requests stop.

## Check the desktop error after a window reload

1. On **This computer**, repeat step 6 with two permitted pages and a denied link.
2. Reload CompozyOS. Check the same card and failed address. Verify zero requests to the denied destination.
3. Verify that `compozy__browser_get` returns `load_error` without private query values.
4. Use **Go back** to return to the second page.
5. Enter an unknown host. Reload CompozyOS and verify the same error card, address and tool result.
6. Select **Retry**. Verify that the browser requests the failed address with its original query.

## Redirects on This computer

- Apply a guard that denies only redirected requests. Open a URL that redirects to a different site.
- Verify that the guard receives `is_redirect: true` for the second hop and blocks it.
- Open the destination directly. Verify that the guard permits this request with `is_redirect: false`.
