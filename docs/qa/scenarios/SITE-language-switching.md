---
id: SITE-language-switching
area: SITE
title: Read the public site in English or Brazilian Portuguese
persona: Dora
journey: J-evaluate-compozy-beta
expected: The URL selects the language of the page, metadata, controls, and search results while links retain their destinations and examples retain their syntax.
entry_points: https://compozy.com/; https://compozy.com/pt-BR/; https://compozy.com/docs/migration/#loop-substrate-0-9-0
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-site-landing; ET-site-docs-search-context; ET-site-docs-reference-pages; ET-site-404-og-feeds-llms; ET-site-marketplace-catalog; ET-site-blog; ET-site-download; ET-site-changelog; RT-site-pricing
---

Use the production build. Open a fresh browser context for each language. Select the opposite browser language.
Use the site's dark theme at 320 × 800 and 2560 × 1440.

1. Open the English home page. Check the HTML language, page title, description, and links before and after hydration.
2. Select Brazilian Portuguese with the keyboard. Check focus, menu selection, and labels at both widths.
3. Open pricing, download, legal, and abuse pages. Check prices, lists, plural forms, and copy feedback.
4. Open a launch post and its migration link. Change languages. Check that the same section remains visible.
5. Open a URL with a query and fragment. Confirm that the selector retains both values.
6. Search the docs for `session` in English and `sessão` in Portuguese. Select a result and inspect its breadcrumb.
7. Search for `GET /api/sessions`. Confirm that the operation link opens the same endpoint in both languages.
8. Try an unmatched query. Interrupt the search request. Check the empty state, error message, and retry action.
9. Visit CLI, API, and SDK references. Compare example commands, flags, type names, and copied text across languages.
10. Open a bundled extension, an official extension, and a third-party plugin. Preserve publisher text and installation commands.
11. Open the changelog and its feed. Check localized dates and links. Compare release text with the published source.
12. Open an unknown route. Check the error heading and both recovery links.
13. On the landing page, pause each product frame. Check the active image description in both languages.
14. Compare the Marketplace and landing captures with their descriptions. Confirm that inactive images stay hidden from screen readers.
15. Repeat with the other language. Check canonical URLs, alternate links, social images, the sitemap, and Markdown exports.

Check for clipped text, horizontal page overflow, hydration errors, and search results from the other language.
Record failures with the full URL, viewport, browser language, and screenshot.
