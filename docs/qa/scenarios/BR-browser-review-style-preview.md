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
8. Choose a size-only desktop preview. Confirm it clears touch emulation. Select Fill and set page zoom to 125%, then 200%.
9. Click each corner. Compare the selected element, annotation crop and agent pointer in both orientations.
10. Move between displays during the preview. Check that the last image stays visible until the next image replaces it.
11. Select System appearance. Change the app theme and confirm that the page follows it.

2026-12-19 · Local scope. Escape restored the heading color. Resize resumed after cancellation in both themes. No live dictation or agent delivery.
