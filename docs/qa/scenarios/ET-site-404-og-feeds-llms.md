---
id: ET-site-404-og-feeds-llms
area: ET
title: 404, share images, feeds and llms output survive the redesign
persona: Dora
journey: J-evaluate-compozy-beta
expected: An unknown URL renders the 404 in the landing type ramp on the dark surface with links to home and docs. The OG images for home, a docs page and a blog post render at 1200×630 in the new palette, type and logo, on unchanged routes; the home image's footer rail reads "OPERATING SYSTEM FOR AI AGENTS · compozy.com · KEEP EVERY AGENT RUNNING". /blog/feed.xml and /changelog/feed.xml are valid RSS with every item. /llms.txt lists every docs section including /docs/sdk/**, /llms-full.txt is complete, and /llms.mdx/docs/<page>/ returns that page's Markdown. An address that an earlier release, README or search result published opens its current page.
entry_points: compozy.com /does-not-exist; /runtime/migration/; /docs/cli-reference/; /marketplace/bundled/does-not-exist/; /.well-known/security.txt; /opengraph-image/; /og/docs/getting-started/installation/image.png; /og/blog/introducing-compozyos/image.png; /blog/feed.xml; /changelog/feed.xml; /llms.txt; /llms-full.txt; /llms.mdx/docs/getting-started/installation/
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/walk.jsonl; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/404-1440-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/404-390-site.jpg; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/og-home.png; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/og-docs.png; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/og-blog.png; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/llms.txt; .compozy/tasks/site-redesign/qa/R4/ET-site-404-og-feeds-llms/installation.md; .compozy/tasks/site-redesign/qa/R4/regression-sweep.json
last_report: docs/qa/reports/2026-11-10-site-redesign-r4.md
overlaps: ET-site-landing; ET-site-docs-sdk-reference
---

E2E-009 of the site redesign spec, story US-002. Also the overall regression walk: every marketing and docs surface at 1440 and 390 with no horizontal overflow and no console error.

Walk at 1440×900 and 390×844 on `next start` in the dark theme, comparing each state with its approved draft in `web/src/drafts/` (gallery render URL `/__proto/render/<slug>?chrome=0&state=<state>&theme=dark`). Record console errors (none expected besides the `/_vercel/*` 404s outside Vercel), horizontal overflow (must be 0) and every deviation from the draft.

QA result 2026-11-10 (R4 walk, `next start`, 1440 and 390, dark): pass. `/does-not-exist/` answers 404 with the landing type ramp on the dark surface and links to home and docs. `/opengraph-image`, `/og/docs/getting-started/installation/image.png` and `/og/blog/introducing-compozyos/image.png` are 1200×630 PNGs in the new palette, type and logo; the home rail reads OPERATING SYSTEM FOR AI AGENTS · compozy.com · KEEP EVERY AGENT RUNNING (blog posts share their cover as `og:image`, as on `main`). Both feeds are valid RSS 2.0 with every item (49 releases, 8 posts). `llms.txt` lists every docs section including 36 SDK links, `llms-full.txt` holds all 813 pages, and `/llms.mdx/docs/getting-started/installation` returns that page's Markdown. Regression sweep: 31 routes at both widths answered as expected with no overflow, no page error and no console error beyond the documented noise.

QA impact 2026-12-24: every answer of the site carries a content security policy, `X-Frame-Options`, `X-Content-Type-Options`, `Referrer-Policy` and `Permissions-Policy`. The previous rules lived in `public/_headers`, which Vercel does not read. On https://compozy.com/ check the headers of `/`, one docs page and `/install.sh`, and check that no page writes a policy violation to the console. The workflow `site-smoke.yml` requests every sitemap page after each production deployment and once a day.

QA impact 2026-12-24 (GitHub failure): `/sitemap.xml`, `/llms.txt`, `/llms-full.txt` and `/changelog/feed.xml` keep their last good content when GitHub does not answer. Before, the next render removed the releases from them, and the feed answered 503. `/llms.txt` names the newest stable release as the current one, also when a newer beta exists.

QA impact 2026-12-25 (published addresses): run `node packages/site/scripts/check-live-site.mjs https://compozy.com` after the deployment, then follow these addresses in English and with `/pt-BR` in front of the path.

- Old addresses: `/docs/cli-reference/`, `/runtime/migration/`, `/protocol/`, `/docs/sdk/tasks/` and `/docs/memory/` open a current page. The list of moves is `publishedMoves` in `packages/site/next.config.mjs`.
- Unknown names: `/marketplace/bundled/does-not-exist/` answers 404. Before, it answered 500.
- Share image: `og:image` of a page without its own image is `/opengraph-image/`, which answers 200 with no redirect.
- `/llms.txt`: a **Product** section comes first, each docs link opens the Markdown of the page, and no link redirects.
- A docs page names its Markdown in `<link rel="alternate" type="text/markdown">`. The Markdown answer has a `Link` header with `rel="canonical"` that names the page.
- `/blog/` names `/blog/feed.xml` in `<link rel="alternate" type="application/rss+xml">`.
- `/.well-known/security.txt` answers 200, and its **Expires** date is in the future.
- Titles and descriptions: a guide, its API page and its SDK page have three different titles, for example `/docs/sessions/`, `/docs/api/sessions/` and `/docs/sdk/sessions/`. A description has 50 to 165 characters.
