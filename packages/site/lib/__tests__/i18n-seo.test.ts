import { readdirSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { BLOG_CATEGORIES, allPosts, postsByCategory } from "../blog";
import { contentRoot } from "../content-test-utils";
import {
  buildPageAlternates,
  canonicalizePath,
  hreflangLanguages,
  ogAlternateLocalesFor,
  ogLocaleFor,
} from "../seo-alternates";
import { defaultLocale, isPublicRoute, siteLocales, sitePath } from "../site-locale";

type MockDocPage = { slugs: string[]; url: string };

const mockedSources = vi.hoisted(() => {
  function createMockSource(pages: MockDocPage[]) {
    const bySlug = new Map(pages.map(page => [page.slugs.join("/"), page]));
    return {
      getPages: () => pages,
      getPage: (slugs: string[] = []) => bySlug.get(slugs.join("/")),
    };
  }

  const sharedPages: MockDocPage[] = [
    { slugs: [], url: "/docs" },
    { slugs: ["sessions", "lifecycle"], url: "/docs/sessions/lifecycle" },
    { slugs: ["getting-started", "installation"], url: "/docs/getting-started/installation/" },
  ];
  const englishOnlyPage: MockDocPage = {
    slugs: ["en-only-probe"],
    url: "/docs/en-only-probe",
  };

  return {
    docsSource: createMockSource([...sharedPages, englishOnlyPage]),
    portugueseSource: createMockSource(sharedPages),
  };
});

vi.mock("@/lib/source", () => mockedSources);

import { docPathsFor, docsFor, hasDocPath } from "../localized-source";

function mdxDocRoutes(dir: string): string[] {
  const routes: string[] = [];
  const files = readdirSync(resolve(contentRoot, dir), { recursive: true, encoding: "utf8" });
  for (const file of files) {
    if (!file.endsWith(".mdx")) continue;
    const withoutExt = file.replace(/(?:(?:^|\/)index)?\.mdx$/, "");
    routes.push(withoutExt ? `/docs/${withoutExt}` : "/docs");
  }
  return routes.sort();
}

describe("site locale routing helpers", () => {
  it("exports defaultLocale and registers all public localized routes", () => {
    expect(defaultLocale).toBe("en");
    expect(siteLocales).toEqual(["en", "pt-BR"]);

    for (const route of [
      "/",
      "/docs/",
      "/blog/introducing-compozyos/",
      "/changelog/v0.3.0-beta.1",
      "/marketplace/github/",
      "/pricing/",
      "/pricing.md",
      "/pt-BR/pricing.md",
      "/integrations",
      "/integrations/claude-code/",
      "/glossary/",
      "/compare/diy-agent-stack/",
      "/llms.txt",
      "/llms-full.txt",
      "/llms.mdx/docs/sessions/",
      "/en/docs/sessions/",
    ]) {
      expect(isPublicRoute(route), route).toBe(true);
    }

    for (const route of [
      "/api/search",
      "/install.sh",
      "/images/icon.png",
      "/pricing-plan",
      "/unknown-route/",
      "https://compozy.com/docs/",
      "//cdn.example.com/docs/",
      "#section",
    ]) {
      expect(isPublicRoute(route), route).toBe(false);
    }
  });

  it.each([
    "/integrations",
    "/integrations/claude-code/",
    "/glossary/",
    "/compare/diy-agent-stack/",
    "/pricing.md",
  ])("localizes and strips %s cleanly across locales", route => {
    const localized = sitePath(route, "pt-BR");
    expect(localized).toBe(`/pt-BR${route}`);
    expect(sitePath(localized, "pt-BR")).toBe(localized);
    expect(sitePath(localized, "en")).toBe(route);
  });
});

describe("seo alternates and hreflang helpers", () => {
  it("normalizes trailing slashes and dotted segments consistently", () => {
    expect(canonicalizePath()).toBe("/");
    expect(canonicalizePath("")).toBe("/");
    expect(canonicalizePath("/")).toBe("/");
    expect(canonicalizePath("/docs")).toBe("/docs/");
    expect(canonicalizePath("/docs///")).toBe("/docs/");
    expect(canonicalizePath("docs/sessions")).toBe("/docs/sessions/");
    expect(canonicalizePath("/docs/sessions?tab=1#top")).toBe("/docs/sessions/");
    expect(canonicalizePath("/changelog/v0.3.0-beta.1")).toBe("/changelog/v0.3.0-beta.1");
    expect(canonicalizePath("/changelog/v0.3.0-beta.1/")).toBe("/changelog/v0.3.0-beta.1");
    expect(canonicalizePath("/pricing.md/")).toBe("/pricing.md");
    expect(canonicalizePath("/docs/v1.0/guide")).toBe("/docs/v1.0/guide/");
  });

  it("emits self-canonicals and reciprocal hreflang with x-default as strings", () => {
    const routes = [
      "/",
      "/docs/sessions",
      "/pt-BR/docs/sessions/",
      "/integrations/claude-code",
      "/glossary",
      "/compare/diy-agent-stack",
      "/changelog/v0.3.0-beta.1/",
      "/pricing.md",
    ];

    for (const route of routes) {
      const en = buildPageAlternates(route, "en");
      const pt = buildPageAlternates(route, "pt-BR");

      // Never pass URL objects; Next.js resolveAlternateUrl requires string URLs.
      expect(typeof en.canonical).toBe("string");
      expect(typeof pt.canonical).toBe("string");
      expect(en.canonical).not.toBe(pt.canonical);
      expect(pt.canonical.startsWith("/pt-BR/")).toBe(true);

      // Reciprocal hreflang cluster matches identically on both locales.
      expect(en.languages).toEqual(pt.languages);
      expect(en.languages?.en).toBe(en.canonical);
      expect(pt.languages?.["pt-BR"]).toBe(pt.canonical);
      expect(en.languages?.["x-default"]).toBe(en.canonical);

      for (const value of Object.values(en.languages ?? {})) {
        expect(typeof value).toBe("string");
      }

      // Absolute sitemap hreflang matches HTML alternates resolved against origin.
      const sitemapLanguages = hreflangLanguages(route, { absolute: true });
      expect(sitemapLanguages).toEqual({
        en: `https://compozy.com${en.canonical}`,
        "pt-BR": `https://compozy.com${pt.canonical}`,
        "x-default": `https://compozy.com${en.canonical}`,
      });
    }
  });

  it('supports locales: ["en"] without cross-locale canonicals or orphan hreflang', () => {
    const path = "/marketplace/example-plugin";
    const enRel = buildPageAlternates(path, "en", { locales: ["en"] });
    expect(enRel).toEqual({
      canonical: "/marketplace/example-plugin/",
      languages: {
        en: "/marketplace/example-plugin/",
        "x-default": "/marketplace/example-plugin/",
      },
    });

    const enAbs = buildPageAlternates(path, "en", { locales: ["en"], absolute: true });
    expect(enAbs).toEqual({
      canonical: "https://compozy.com/marketplace/example-plugin/",
      languages: {
        en: "https://compozy.com/marketplace/example-plugin/",
        "x-default": "https://compozy.com/marketplace/example-plugin/",
      },
    });

    // A non-clustered locale page still self-canonicalizes and omits languages rather than
    // emitting a broken one-directional or non-self-referencing hreflang set.
    const ptExcluded = buildPageAlternates(path, "pt-BR", { locales: ["en"] });
    expect(ptExcluded).toEqual({ canonical: "/pt-BR/marketplace/example-plugin/" });
    expect(ptExcluded.languages).toBeUndefined();

    // Empty locale set (e.g. noindex archive) keeps self-canonical and omits hreflang.
    expect(buildPageAlternates("/blog/categories/empty", "en", { locales: [] })).toEqual({
      canonical: "/blog/categories/empty/",
    });
    expect(hreflangLanguages(path, { locales: [] })).toEqual({});
  });

  it("maps Open Graph locale and alternateLocale values symmetrically", () => {
    expect(ogLocaleFor("en")).toBe("en_US");
    expect(ogLocaleFor("pt-BR")).toBe("pt_BR");
    expect(ogAlternateLocalesFor("en")).toEqual(["pt_BR"]);
    expect(ogAlternateLocalesFor("pt-BR")).toEqual(["en_US"]);
    expect(ogAlternateLocalesFor("en", ["en"])).toEqual([]);
    expect(ogAlternateLocalesFor("pt-BR", ["en"])).toEqual(["en_US"]);
  });
});

describe("localized docs source helpers", () => {
  it("lists normalized doc paths and resolves locale-specific membership", () => {
    expect(docsFor("en")).toBe(mockedSources.docsSource);
    expect(docsFor("pt-BR")).toBe(mockedSources.portugueseSource);

    expect(docPathsFor("en")).toEqual([
      "/docs",
      "/docs/sessions/lifecycle",
      "/docs/getting-started/installation",
      "/docs/en-only-probe",
    ]);
    expect(docPathsFor("pt-BR")).toEqual([
      "/docs",
      "/docs/sessions/lifecycle",
      "/docs/getting-started/installation",
    ]);

    expect(hasDocPath("/docs", "en")).toBe(true);
    expect(hasDocPath("/docs/", "pt-BR")).toBe(true);
    expect(hasDocPath("/pt-BR/docs/sessions/lifecycle/", "pt-BR")).toBe(true);
    expect(hasDocPath("/en/docs/sessions/lifecycle?tab=1#top", "en")).toBe(true);
    expect(hasDocPath("/docs/en-only-probe/", "en")).toBe(true);
    expect(hasDocPath("/docs/en-only-probe/", "pt-BR")).toBe(false);
    expect(hasDocPath("/docs/missing-page", "en")).toBe(false);
    expect(hasDocPath("/docs-other/sessions", "en")).toBe(false);
    expect(hasDocPath("/blog/introducing-compozyos/", "en")).toBe(false);
  });
});

describe("en and pt-BR content parity for hreflang clusters", () => {
  it("keeps 1:1 MDX docs route parity across en and pt-BR", () => {
    const enDocs = mdxDocRoutes("docs");
    const ptDocs = mdxDocRoutes("docs-pt-BR");
    expect(enDocs.length).toBeGreaterThan(0);
    expect(ptDocs).toEqual(enDocs);
  });

  it("keeps 1:1 blog post and category parity with reciprocal hreflang clusters", () => {
    const enPosts = allPosts("en");
    const ptPosts = allPosts("pt-BR");
    expect(enPosts.length).toBeGreaterThan(0);
    expect(ptPosts.map(post => post.permalink)).toEqual(enPosts.map(post => post.permalink));

    for (const [index, enPost] of enPosts.entries()) {
      const ptPost = ptPosts[index];
      expect(ptPost?.title, enPost.permalink).not.toBe(enPost.title);
      expect(ptPost?.description, enPost.permalink).not.toBe(enPost.description);

      const enAlt = buildPageAlternates(enPost.permalink, "en", { absolute: true });
      const ptAlt = buildPageAlternates(enPost.permalink, "pt-BR", { absolute: true });
      expect(enAlt.languages).toEqual(ptAlt.languages);
      expect(enAlt.languages?.en).toBe(enAlt.canonical);
      expect(ptAlt.languages?.["pt-BR"]).toBe(ptAlt.canonical);
    }

    for (const category of BLOG_CATEGORIES) {
      expect(postsByCategory(category, "pt-BR").length, category).toBe(
        postsByCategory(category, "en").length
      );
    }
  });
});
