# BUG-20261224-site-changelog-404: The English changelog of compozy.com returns 404

- **Status:** fixed, retested
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-evaluate-compozy-beta, read what changed in a release
- **Scenarios:** ET-site-changelog; SITE-language-switching
- **Found:** 2026-12-24 · **Report:** none, found by a request for every sitemap URL

## Summary

A visitor opens the changelog from the site navigation and gets the 404 page. A link to one release gets the same page. The Portuguese changelog works.

## Reproduction

- **Environment:** compozy.com, en-US, from 2026-12-20 (#2359) to this fix

1. Open `https://compozy.com/changelog/`.
2. Open `https://compozy.com/changelog/v0.8.17`.

**Expected:** The timeline and the release notes.
**Actual:** 404 for both. `/pt-BR/changelog/` returns 200. The sitemap also lists every release with a trailing slash, which redirects.

## Evidence

- `/changelog/` answered with `x-nextjs-rewritten-path: /en/changelog//` and `x-matched-path: /[locale]/[...missing]`.

## Fix

- **Root cause:** One rewrite served all English pages with `:path*`. Vercel writes an empty `:path*` as nothing, so `/changelog/` became `/en/changelog//`. Prerendered pages accept that path, but the changelog is a dynamic route. The same rule needed a trailing slash, and Next.js removes that slash from a path with a dot, such as `v0.8.17`. `next start` writes the correct path, so a local walk cannot show the first cause.
- **Regression test:** `packages/site/lib/__tests__/site-config.test.ts`, `packages/site/lib/__tests__/public-route-metadata.test.ts`

## Verification

- **Retested:** 2026-12-24 on https://compozy.com/, after the deployment of `65d4f3cde` (#2558).
- **Result:** pass. All 2,874 sitemap pages answer 200 without a redirect. `/changelog/`, `/changelog/v0.8.17`, `/changelog/v0.3.0-beta.20` and the Portuguese pages open, and the canonical link of a release matches its address.
