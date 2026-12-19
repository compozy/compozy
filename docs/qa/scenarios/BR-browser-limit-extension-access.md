---
id: BR-browser-limit-extension-access
area: BR
title: Restrict an extension to its declared browser method
persona: Ana
journey: J-integrated-browser
expected: A snapshot-only extension reads the page while prohibited operations fail across extension and app callers.
entry_points: Extension Host API; @compozy/client; compozy browser get
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S13 · US-022 · E2E-012 · UT-042

1. Use a fixture extension that declares only `browser/snapshot`. Confirm the consent area is `browser.read`.
2. Read the fixture page. Compare its tab ID and title with CLI, HTTP, UDS and native tool results.
3. Request `browser/save_screenshot` and `browser/act` from the extension. Expect `capability_denied` with code `-32001`.
4. Connect with an app token through `@compozy/client`. Read the same page without an Origin header.
5. Attempt a privileged control change. Check that the app token cannot acquire control or send input through a read ticket.
6. Verify the fixture received no unintended action and no screenshot artifact appeared.

2026-12-19 · Local scope. TestBrowserHostAPI and TestAppTokenBrowserAdmission ran. No installed extension used a live snapshot capability.
