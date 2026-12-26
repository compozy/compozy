---
id: BR-browser-reconnect-remote-viewer
area: BR
title: Reconnect to a remote page with the right permissions
persona: Iris
journey: J-integrated-browser
expected: The viewer can watch without input and an authorized operator can reconnect without affecting local viewers.
entry_points: Remote Computers; hosted Browser window
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S11 · US-020 · E2E-011 · IT-021

1. Open a fixture on the linked computer's localhost. Attach local and remote viewers.
2. Use a read ticket. Confirm frames arrive and input cannot change the page.
3. With `browsers:operate`, open an interactive stream and type into a test field.
4. Reduce the remote stream limits. Check that the local viewer retains its quality.
   - Set the remote frame rate to 1 fps. Change the fixture text once, then leave the page still.
   - Confirm that both viewers show the final text without another input.
   - Resize the page. Check that no frame from the previous viewport replaces the new image.
5. Interrupt the connection while holding a modifier. Reconnect with fresh tickets and verify normal typing.
6. Disconnect the network. Restore it during retry. Confirm that the viewer requests one new ticket immediately.
7. Repeat after sleep and after a focus change. Check that the last image stays visible during reconnection.
8. Check that text stays sharp during scrolling at 100% zoom with available credit.
   - Use the default limit of 30 fps on the reference computer.
   - Repeat the same scroll in the local viewer on 1× and 2× displays.
   - Check that the 95th percentile of the time from input to paint stays below 100 ms.
   - Check that the sustained frame rate stays at or below 30 fps during scrolling and during animation without input.
9. Withhold credit for 150 ms during motion. Check that only this viewer loses quality. Restore credit and stop. Check for a sharp picture after 200 ms.
   - Scroll on one 2× viewer at 120 ms round trip and 20 Mbit/s. Expect at least 20 fps.
   - Check that the decode queue stays below 100 ms. Stop scrolling. Check for one sharp picture and no repeated updates.
   - Repeat with a second 2× viewer on a fast link. Its pictures must stay sharp throughout the scroll.
   - On the slow link, check the pointer, cursor, select menu and annotation positions. Save a full-size screenshot.
   - Move the pointer over a static page. Select **Annotate**. Enter a comment and select a page element.
     Verify that the panel keeps the comment and shows one selected element. Cancel and repeat on the normal link.
10. Revoke the remote session. Confirm immediate disconnection and no further input.
11. Repeat with an older host or restricted device. Verify missing scope returns `remote_scope_denied`.
12. Attach a 1× viewer and a 2× viewer. Check each canvas against its CSS size times its display density.
13. Hide both panes. Confirm capture stops. Reveal one pane and check that the first frame is sharp.
14. Change displays during a retry. Check the new display dimensions and frame cap after reconnect.
15. Disconnect the operator. Confirm the other viewer sees the updated owner and cannot send input until its first current frame.
16. Send a display update with a density of zero. Check that only the sender receives an error.
17. Confirm the previous display stays active. Send a valid update on the same connection.
18. Open a static page. Keep the frame width limit unchanged.
19. Send a display update with a height of zero. Confirm that the viewer receives an error.
20. Check that the viewer receives a fresh frame at the previous settings on the same connection.
21. Click a field. Type a short word. Check that the word appears without a reconnect.
22. Disconnect the operator. Let an agent take control and focus a text field. Reconnect the operator.
23. In the remote viewer with `browsers:operate`, move the pointer. Scroll with the wheel. Click the field. Type a letter.
    - Scroll rapidly in one direction. Reverse direction. Verify that the page responds without replaying a long queue of steps.
    Verify that the page scrolls but receives no pointer movement, click or keystroke.
    Verify that the agent retains control until you select **Take control**.
24. Select **Take control**. Type into the field. Check that only the new text appears.
25. Open an HTTP authentication prompt. Delay the operator's answer until the fixture replaces the prompt.
26. Release the delayed answer. Check that only the operator receives one error. The replacement prompt must remain open.
27. Cancel the new prompt. Confirm the socket stays open and the viewer requests no new ticket.
28. Close the tab on the linked computer. Confirm the viewer shows the close reason and stops requesting tickets.
29. Open a streamed page at `/mobile`. Select Freeform at 800 × 600. Select Fill.
30. Enter `/form?ann=1` in the address bar. Do not move the pointer or scroll.
31. Check that the canvas shows the form within 200 ms of the last page change.
32. Check that the heading matches the tab title. Confirm that the old page never replaces the form.
33. Navigate back and forward without page input. Check that each destination receives a sharp frame.
    - Keep the viewport size. Confirm that the previous page never appears after the destination starts to paint.
34. Keep the viewer connected in Fill mode. Take control, click a field and navigate to another static page.
35. Check that the same connection receives the new page. Click a field there and confirm the tab stays open.
36. Release control. Navigate again without an explicit control request. Check that the page accepts input at the current dimensions.
37. Repeat steps 34 to 36 at 1× and 2×. Confirm that each change in panel size updates Fill once.

38. Set `browser.stream_max_fps` to 60 during an animation. Check the local limit without a reconnect.
39. Keep the remote viewer open without acknowledgments. Check that local pictures continue.
    - Connect a larger viewer and immediately close it. Check that the first viewer continues without a reconnect.
40. Hide both viewers. Show one again and check that the animation resumes.
41. Connect an older viewer. Delay acknowledgments and check that the connection stays open.

42. Resize a page while you hover and scroll. Check that the pointer follows the same relative position.
43. Click before the new picture arrives. Check that the page ignores the click.

44. Remove `browser.remote.max_fps` from the user configuration of the linked computer. Run `compozy config reload`.
    Open an animation in the remote viewer only.
    Run `compozy browser get "$TAB_ID"` on the linked computer. Check that the `Stream` line ends its rate with `of 30 fps`.
45. Compare the size and density in that line with `stream` in `-o json`. Close the viewer. Check that both outputs omit the measurements.
46. On the linked computer, edit the user `config.toml`. Set `max_fps = 12` under `[browser.remote]`.
    Run `compozy config reload`. Reconnect the viewer. Check for `of 12 fps` and a rate of 12 or less.
47. Set the limit to 15. Run `compozy config reload`. Reconnect the viewer. Check for `of 15 fps`.
    Restore the original value and run `compozy config reload`.

## Profile and All Projects coverage

- Open an address directly from remote All Projects. Verify the stream reconnects with the literal `@user` owner.
- Repeat on another computer with the same profile name. Confirm the synthetic account remains separate.
- Connect to an older daemon. Verify unsupported profile operations cannot change a workspace account.

## Previous evidence

2026-12-19 · Local scope. Local stream and reconnect tests ran. No paired Remote Computer was available for device revocation or bandwidth comparison.

### Remote tab requests

1. Refuse a remote tab request with `invalid_request`.
2. Verify that Browser reports the error and sends one request with `readiness: "none"`.
3. Confirm that no second tab opens after recovery.
