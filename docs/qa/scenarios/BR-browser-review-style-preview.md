---
id: BR-browser-review-style-preview
area: BR
title: Preview a visual correction and preserve the original page
persona: Marina
journey: J-integrated-browser
expected: The agent receives the intended marks and note while the page returns to its original styles.
entry_points: Browser → Annotate
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S7 · US-013 · E2E-013

1. Select a region with more than 20 elements. Confirm the marquee selects at most 20.
2. Draw two marks and erase one. Preview a style change and press Escape.
3. Check that the page returns to its original styles. Repeat the preview and dictate a short note.
4. Submit the annotation. Compare the remaining marks and text with the image and note in the target session.
5. Repeat on a scaled stream and an Electron page. Check alignment and style rollback on both.
