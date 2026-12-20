---
id: BR-browser-review-style-preview
area: BR
title: Preview a visual correction and preserve the original page
persona: Marina
journey: J-integrated-browser
expected: The agent receives the intended marks and note while the page returns to its original styles.
entry_points: Browser → Annotate
qa_status: pass
bug_ids: BUG-20261219-browser-preview-escape;BUG-20261219-browser-resize-annotation
fix_status: fixed
retest_status: pass
fix_commits: 059d8cd6f;77d563e7a
evidence: evidence/2026-12-19-integrated-browser/preview-mark.png;evidence/2026-12-19-integrated-browser/preview-reset.png;evidence/2026-12-19-integrated-browser/race-after.txt
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S7 · US-013 · E2E-013

1. Select a region with more than 20 elements. Confirm the marquee selects at most 20.
2. Draw two marks and erase one. Edit Text color. Press Enter to apply the preview, then press Escape.
3. Check that the page returns to its original styles. Repeat the preview and dictate a short note.
4. Submit the annotation. Compare the remaining marks and text with the image and note in the target session.
5. Repeat on a scaled stream and an Electron page. Check alignment and style rollback on both.
6. Resize the window as Annotate opens. Check that the viewport updates after Escape without a conflict.
7. Repeat at 1× and 2×. In a phone preview, check touch emulation, the size labels and the scale indicator.
8. Select Nest Hub. Confirm that touch emulation stops. Move the window from a 1× display to a 2× display.
9. Check that the page density changes to 2×. The viewport must stay at 1024 × 600 CSS pixels.
10. Select Fill. Set page zoom to 125%, then 200%.
11. Click each corner. Compare the selected element, annotation crop and agent pointer in both orientations.
12. Move between displays during the preview. Check that the last image stays visible until the next image replaces it.
13. Select System appearance. Change the app theme and confirm that the page follows it.
14. Select Freeform at 1000 × 600 on a 2× display. Set page zoom to 125%.
15. Check that the page shows 800 × 480 CSS pixels. The size fields must still show 1000 × 600.
16. Select Nest Hub. Set page zoom to 200%. Check that text stays sharp and the preview stays at 1024 × 600.
17. Repeat step 11. Reopen the tab. Check that the preset and zoom stay the same.
18. On a streamed page, hold Shift and drag a slider. Resize the window during the drag.
19. Release the mouse button and Shift. Move the pointer and type a lowercase letter.
20. Check that the slider stays still and the letter remains lowercase.
21. On a 2× display, open a native page at 100% zoom. Set Freeform to 800 × 600.
22. Request an agent snapshot with an image. Save a screenshot of the same page.
23. Check that the snapshot measures 800 × 600 pixels and the saved screenshot measures 1600 × 1200 pixels.
24. On a 2× display, open two streamed tabs in the same profile. Use Fill at 100% zoom.
25. Before you interact with either page, compare each page's `innerWidth` and `innerHeight` with its reported viewport.
26. Check that both pages report `devicePixelRatio === 2`. Check that the first frame in each tab shows sharp text.
27. Resize a free tab in Fill mode. Check that the viewport follows the panel and the tab stays free.
28. Give an agent control. Record the CSS viewport size. Resize the panel twice.
29. Check that the page keeps its CSS size and 2× density. Check that the frame stays sharp and centered.
30. Request an agent snapshot. Check that its dimensions match the recorded CSS size.
31. End the agent turn. Check that Fill applies the last panel size once and the tab stays free.
32. Repeat steps 28 to 31 with an explicit release, then with a session stop.
33. Take control during another agent turn. Resize the panel. Release control. Check that Fill follows the panel at 2×.
34. Save an operator screenshot. Check that its dimensions are twice the viewport width and height.
35. Open a separate agent tab without a viewer. Check that its page density is 1×.
36. Attach only a read-only viewer on a 2× display. Check that the page density and CSS size stay unchanged.
37. Set page zoom to 125%. Open the device toolbar. Select iPhone SE, then Fill.
38. Check that the page fills the available pane while the toolbar stays open. Close the toolbar.
39. Compare `innerWidth` and `innerHeight` with the reported Fill viewport. A 1379 × 728 pane gives 1103 × 582 CSS pixels.
40. Repeat steps 37 to 39 from an 800 × 600 Freeform viewport. Check that no narrow column remains.
41. At 100% zoom, attach two operators to a streamed tab. Give an agent control.
42. Resize the first panel to 900 × 600. Resize the second panel to 700 × 400. Disconnect the second operator.
43. End the agent turn. Check that Fill uses the first panel's 900 × 600 size.
44. Move the first panel from a 1× display to a 2× display during an agent snapshot.
45. Check that the snapshot matches the CSS size. Check that the page uses 2× density after the move.
46. Reconnect the second operator on a 3× display. Give this operator control and resize the panel to 700 × 400.
47. Disconnect the second operator. Check that Fill restores 900 × 600 at 2× without input from the first operator.
48. Repeat steps 46 and 47 with the tab unclaimed. Check that the first panel regains its size and density.
49. Keep the tab unclaimed at 100% zoom. Reduce the window width from 1440 to 1200, then 1100 pixels.
50. At each size, compare the pane width with `display.css_width` and `innerWidth`. Check that the right edge stays visible.
51. Give an agent control at 1139 × 663 CSS pixels. Enlarge the pane to 1239 × 689.
52. Check that the canvas stays at 1139 × 663 with equal margins on opposite sides. Check the agent cursor position.
53. End the turn without input. Check that the control strip clears the agent name and Fill matches the pane.
54. Repeat steps 51 to 53 with a session stop, then with an idle timeout. Check the read-only viewer too.
55. Start an annotation on an 800 × 600 page at 100% zoom. Select the element at (100, 75).
56. Enlarge the pane to 1200 × 900. Select (300, 225). Check that the same element and outline remain selected.
57. Click the margin. Check that the selection stays unchanged. End the annotation.
58. Set zoom to 200%. Check that the first frame, the agent cursor and the page menu agree on the target.

2026-12-19 · Local scope. Escape restored the heading color. Resize resumed after cancellation in both themes. No live dictation or agent delivery.
