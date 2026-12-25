# Documentation Site

Fumadocs/Next.js site at `compozy.com`, with Velite blog content and Bun workspaces. Root `CLAUDE.md` owns compatibility, test placement, and delivery.

## Content and UI

- Read `COPY.md` for public language and its Hero Lock; the landing hero stays verbatim. Canonical vocabulary comes from `docs/_memory/glossary.md`.
- Document supported runtime behavior. Label RFC-only behavior as a future profile. Generated API/CLI references come from `openapi/compozy.json` and Cobra sources; repair those sources instead of hand-editing generated pages.
- Co-ship affected site docs with backend contracts, including SD-013 compatibility/deprecation guidance. Changelog pages preserve full published GitHub Release notes from `v0.3.0-beta.1`, including categories, PR evidence, contributors, and assets.
- Reuse `@compozy/ui`; tokens and generated `DESIGN.md` own visual values. Site-only extensions live in `app/global.css` `@theme inline`. Token changes run `make codegen` and `make codegen-check`.
- Marketing pages compose `components/site/primitives.tsx`: `LandingEyebrow` (the pill label above a heading), `H1`–`H3`, `Lead`, `Muted`, `Small`, `TextLink`, `PrimaryCta`, `SecondaryCta`, and the capture frames it re-exports. Layout constants live in `components/site/layout.ts`, motion in `components/site/motion.tsx`. Error and not-found pages (each `error.tsx` and `not-found.tsx` below `app/[locale]/`) compose the same primitives, with a mono `Small` status label above `H1`.
- MDX docs live in `content/docs/`, blog posts under `content/blog/posts/`, and authors under `content/blog/authors/`. Preserve existing metadata and syntax-highlighting conventions.
- A page that moves or leaves gets a rule in `publishedMoves` (`next.config.mjs`) in the same change: releases, READMEs and search results keep the old address.
- Use kebab-case files, named exports, functional components, strict types, and `@/*` imports. Generated `.velite/`, `out/`, `.next/`, and `tsconfig.tsbuildinfo` are not committed.

## References and Validation

Use `fumadocs` or `next-best-practices` for framework-specific work, `documentation-writer` for substantial doc structure, `copywriting` for marketing, and `eng-design` for redesign.

Source generation, build, metadata, and link checks often cover editorial changes without a new Vitest test. CI runs frontend validation through Turbo from the repo root on the pushed head; agents do not run it locally (root `CLAUDE.md`):

```bash
bunx turbo run typecheck --filter=./packages/site
bunx turbo run test --filter=./packages/site
bunx turbo run build --filter=./packages/site
make cli-docs
make cli-docs-check
```

The Turbo `generate:openapi → generate:content` graph owns generation. Local `make site-dev` runs dev generators. `packages/site/lib/docs-collection.ts` owns the Fumadocs collection, and the Next.js build compiles its MDX macro.

<!-- BEGIN:nextjs-agent-rules -->

# This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->
