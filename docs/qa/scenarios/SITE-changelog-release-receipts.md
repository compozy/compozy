---
id: SITE-changelog-release-receipts
area: SITE
title: Site changelog mirrors complete published GitHub releases
persona: Bruno
journey: J-evaluate-compozy-beta
expected: '`/changelog` lists only published GitHub releases from `v0.3.0-beta.1` onward with the exact version as each title; every version page preserves the complete release notes and real categories, compares from the closest lower semantic version, links referenced pull requests, attributes unique human contributors, exposes release assets, and refreshes within five minutes.'
entry_points: compozy.com `/changelog`, `/changelog/<version>`, `/changelog/feed.xml`, GitHub Releases
qa_status: fail
bug_ids: BUG-20260901-site-search-catalog-files-missing; BUG-20260901-changelog-deploy-prerender-unavailable
fix_status: fixed
retest_status: pending
fix_commits: 1e825f6438; aca1235e32
evidence: docs/qa/evidence/2026-09-01-site-changelog-beta22/index-desktop.png; docs/qa/evidence/2026-09-01-site-changelog-beta22/detail-evidence-full.png; docs/qa/evidence/2026-09-01-site-changelog-beta22/search-error.png
last_report: docs/qa/reports/2026-09-01-site-changelog-beta22.md
overlaps:
---

The public changelog reads GitHub Releases directly. GitHub owns the canonical text and publication
state; the site no longer creates or commits a second MDX release receipt.

## Evidence for the next publication

- Record the GitHub publication time and the first successful public response for each route in UTC.
- Use normal requests without a cache bypass. Check both locales and include betas when comparing all tags.
- Compare the latest stable link in `/llms.txt` with the matching section URL and complete notes in `/llms-full.txt`.
- Search for a migration phrase, a pull request number and text from an additional section. Follow each result.
- Compare the release file count with the GitHub assets plus both source archives. Open each destination.
- Record each version's image URL on the timeline and detail page before and after the landing page refresh.

## Steps

1. Open `/changelog` and confirm every published tag from `v0.3.0-beta.1` onward appears once, newest first, with its exact version as the linked title and the categories from its GitHub release body.
2. Open the latest version page and compare it with the matching GitHub Release. Confirm the complete notes, headings, pull-request links, publish date, channel, and asset count match, then confirm the Compare action starts at the closest lower semantic version rather than a publication-date neighbor.
3. Confirm the pull-request evidence links to merged PRs, contributor identities are unique, and bot identities are omitted.
4. Open the release asset list and confirm its links resolve to the matching GitHub release downloads and source archives.
5. Confirm `/changelog/feed.xml`, the search field of `/changelog`, `sitemap.xml`, `/llms.txt`, and `/llms-full.txt` expose the current release and its dedicated page URL.
6. Confirm a pre-cutoff tag is absent and a newly published release appears within five minutes without a site-content commit.
7. Compare the release images on the timeline and detail pages for v0.3.0-beta.38, v0.4.0, v0.5.0, v0.5.1 and v0.5.5.
8. Confirm both views use the same archived image from `/images/changelog/` after a landing page refresh.

QA 2026-08-03: Bruno walked the live-GitHub local production build from the index through
`v0.3.0-beta.3`, refreshed its deep link, opened PR and contributor destinations, expanded all 23
release assets, found the release through site search, opened RSS, and confirmed `v0.2.15` returns
the public not-found page. Desktop and 320 px captures passed after the release Markdown renderer
was corrected to preserve sequential HTML heading levels.
