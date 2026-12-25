---
id: BR-browser-inspect-checkout
area: BR
title: Exercise checkout and keep the receipt
persona: Ada
journey: J-integrated-browser
expected: The agent receives a receipt, a saved PNG and two consecutive log pages without duplicate entries.
entry_points: compozy browser open; compozy__browser_snapshot
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: evidence/2026-12-19-integrated-browser/receipt.png;evidence/2026-12-19-integrated-browser/receiptTree.json
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S3 · US-007–US-010 · E2E-006

1. Open the checkout fixture with `--runtime headless -o json`. Keep the returned `tab_id`.
2. Read the accessibility tree with `snapshot`. Identify the Email and Pay now references from this result.
3. Use `act` to fill a test address and click Pay now. Wait for the receipt.
4. Reuse an old field reference. Expect `browser_stale_ref` and obtain another snapshot.
5. Save a screenshot. Select **Show tab** on the transcript step and verify the receipt.
6. Read logs with `--after-seq 0 --limit 1`. Pass `next_after_seq` unchanged to the next request.
7. Compare both pages with the fixture events. Close the tab.
8. Open Journal and select the receipt. Check the actor, session, result, duration, and full address.
9. At display scales 2 and 3, inspect the 160-pixel preview. Check requests for widths 320 and 480.
10. Open the entry. Verify that the full screenshot loads only in the drawer.
11. Check both themes at the minimum and maximum window widths. Repeat for Browser and Settings.
12. Open the Hacker News front page with `--runtime headless`. Read its snapshot. Expect `omitted` to contain `tree`.
    Expect every story link, in page order, with its comments link before the next story.
13. Open a GitHub issues list with `--runtime headless`. Expect the tab to stay open after the load. Repeat 3 times.
14. Open pages that start workers and embedded frames with `--runtime headless`: a map, an online editor and a video site.
    Expect each tab to stay open for 2 minutes. Expect no Journal entry that says that the tab closed after a failure.
15. End the renderer process of a headless tab from the process list of the computer.
    Expect **This page stopped unexpectedly** in the window and `browser_page_crashed` for a snapshot.
    Select **Retry**. Expect the same address and a working page.
16. Embed a page that never answers in a frame. Read a snapshot. Expect the page content and `frame:` with the origin in `omitted`.
17. Open a page that requests an extension address. Expect a normal result from `navigate` and `evaluate`.
    Expect the denied request in `logs --failed-only` with `net::ERR_BLOCKED_BY_CLIENT`.
18. Open two headless tabs in one browser profile. In the first tab, evaluate `"x".repeat(80 * 1024 * 1024)`.
    Expect `browser_result_too_large`. Evaluate `console.log("x".repeat(80 * 1024 * 1024))`. Expect a normal result.
    Read a snapshot of both tabs. Expect that both stay open.

2026-12-19 · Local scope. CLI checkout returned receipt 817. The old reference returned 409. The PNG and log sequence matched. No live transcript card.
