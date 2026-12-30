import { AsyncLocalStorage } from "node:async_hooks";
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { getPathMatch } from "next/dist/shared/lib/router/utils/path-match";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { cliHeadings } from "../cli-doc";
import { contentRoot, siteRoot } from "../content-test-utils";
import { bundledExtensions } from "../marketplace-bundled";
import { extensionEntries, marketplaceEntryPath } from "../marketplace-catalog";
import { marketplacePluginPath, marketplacePlugins } from "../marketplace-plugins";
import { absoluteUrl, canonicalPath, createPageMetadata, siteConfig } from "../site-config";
import { basePath, sitePath } from "../site-locale";

describe("site config metadata helpers", () => {
  it("builds absolute URLs and canonical paths consistently", () => {
    expect(siteConfig.url).toBe("https://compozy.com");
    expect(siteConfig.sameAs).toEqual([
      "https://github.com/compozy",
      "https://github.com/compozy/compozy",
    ]);
    expect(absoluteUrl("/docs")).toBe("https://compozy.com/docs");
    expect(absoluteUrl("/docs/")).toBe("https://compozy.com/docs/");
    expect(canonicalPath()).toBe("/");
    expect(canonicalPath("")).toBe("/");
    expect(canonicalPath("/")).toBe("/");
    expect(canonicalPath("/docs")).toBe("/docs/");
    expect(canonicalPath("/docs/")).toBe("/docs/");
    expect(canonicalPath("docs")).toBe("/docs/");
    expect(canonicalPath("/changelog/v0.3.0-beta.1")).toBe("/changelog/v0.3.0-beta.1");
    expect(canonicalPath("/changelog/v0.3.0-beta.1/")).toBe("/changelog/v0.3.0-beta.1");
    expect(canonicalPath("/llms.txt/")).toBe("/llms.txt");
  });

  it("creates canonical OpenGraph and Twitter metadata with dynamic OG images", () => {
    const metadata = createPageMetadata({
      title: "Runtime Overview",
      path: "/docs",
    });

    expect(metadata).toEqual({
      title: "Runtime Overview",
      description: siteConfig.description,
      keywords: undefined,
      alternates: {
        canonical: "/docs/",
        languages: { en: "/docs/", "pt-BR": "/pt-BR/docs/", "x-default": "/docs/" },
      },
      openGraph: {
        type: "website",
        title: "Runtime Overview",
        description: siteConfig.description,
        url: "https://compozy.com/docs/",
        locale: "en_US",
        alternateLocale: "pt_BR",
        siteName: "CompozyOS",
        images: [
          {
            url: "/og/docs/image.png",
            width: 1200,
            height: 630,
            type: "image/png",
            alt: "Runtime Overview | CompozyOS",
          },
        ],
      },
      twitter: {
        card: "summary_large_image",
        title: "Runtime Overview",
        description: siteConfig.description,
        images: [{ url: "/og/docs/image.png", alt: "Runtime Overview | CompozyOS" }],
      },
    });
  });

  it("identifies the translated page and its unprefixed alternate", () => {
    const metadata = createPageMetadata({
      title: "Sessões",
      path: "/docs/sessions",
      locale: "pt-BR",
    });
    expect(metadata.alternates.canonical).toBe("/pt-BR/docs/sessions/");
    expect(metadata.alternates.languages?.en).toBe("/docs/sessions/");
    expect(metadata.openGraph.type).toBe("website");
    expect(metadata.openGraph.locale).toBe("pt_BR");
    expect(metadata.openGraph.alternateLocale).toBe("en_US");
    expect(metadata.openGraph.images[0]?.url).toBe("/pt-BR/og/docs/sessions/image.png");
    expect(metadata.twitter.images).toEqual([
      { url: "/pt-BR/og/docs/sessions/image.png", alt: "Sessões | CompozyOS" },
    ]);
  });

  it("routes public sections to dedicated OG images and falls back to the site image on /", () => {
    expect(createPageMetadata({ title: "CompozyOS", path: "/" }).openGraph.images).toEqual([
      {
        url: "/opengraph-image/",
        width: 1200,
        height: 630,
        type: "image/png",
        alt: "CompozyOS: the autonomous control plane for your agents",
      },
    ]);
    const homePt = createPageMetadata({ title: "CompozyOS", path: "/", locale: "pt-BR" });
    expect(homePt.twitter.images).toEqual([
      {
        url: "/pt-BR/opengraph-image/",
        alt: homePt.openGraph.images[0]?.alt,
      },
    ]);

    for (const path of [
      "/download",
      "/pricing",
      "/blog",
      "/changelog",
      "/marketplace",
      "/integrations",
      "/glossary",
      "/compare",
      "/legal/terms",
      "/abuse",
    ]) {
      const enMeta = createPageMetadata({ title: "Page", path });
      const ptMeta = createPageMetadata({ title: "Página", path, locale: "pt-BR" });
      expect(enMeta.openGraph.images[0]?.url, path).toBe(`/og${path}/image.png`);
      expect(ptMeta.twitter.images, path).toEqual([
        { url: `/pt-BR/og${path}/image.png`, alt: "Página | CompozyOS" },
      ]);
    }
  });

  it("supports article type, robots overrides, and locale subsets", () => {
    const metadata = createPageMetadata({
      title: "Third-Party Plugin",
      path: "/marketplace/example-plugin",
      type: "article",
      robots: { index: false, follow: true },
      locales: ["en"],
      image: { url: "/static/blog/launch.webp" },
    });
    expect(metadata.openGraph.type).toBe("article");
    expect(metadata.openGraph.images[0]?.type).toBe("image/webp");
    expect(metadata.openGraph.alternateLocale).toBeUndefined();
    expect(metadata.robots).toEqual({ index: false, follow: true });
    expect(metadata.alternates).toEqual({
      canonical: "/marketplace/example-plugin/",
      languages: {
        en: "/marketplace/example-plugin/",
        "x-default": "/marketplace/example-plugin/",
      },
    });

    const excluded = createPageMetadata({
      title: "Plugin",
      path: "/marketplace/example-plugin",
      locale: "pt-BR",
      locales: ["en"],
    });
    expect(excluded.alternates).toEqual({ canonical: "/pt-BR/marketplace/example-plugin/" });
    expect(excluded.alternates.languages).toBeUndefined();
    expect(excluded.openGraph.alternateLocale).toBeUndefined();

    const empty = createPageMetadata({
      title: "Empty",
      path: "/blog/categories/runtime",
      locales: [],
    });
    expect(empty.alternates).toEqual({ canonical: "/blog/categories/runtime/" });
    expect(empty.alternates.languages).toBeUndefined();
    expect(empty.openGraph.alternateLocale).toBeUndefined();
  });

  it("shortens a long description at a sentence or a word", () => {
    const sentence = "Search messages, read threads, and follow the discussions of your team.";
    const more = "Find the context that you need without a change of window ";
    function published(description: string) {
      return createPageMetadata({ title: "Slack", path: "/marketplace/slack", description });
    }

    expect(published(`${sentence}\n ${more.repeat(3)}`).description).toBe(sentence);
    const words = published(more.repeat(4));
    expect(words.description.length).toBeLessThanOrEqual(165);
    expect(more.repeat(4).startsWith(words.description.replace(/…$/, " "))).toBe(true);
    expect(words.openGraph.description).toBe(words.description);
  });

  it("emits keywords when provided", () => {
    const metadata = createPageMetadata({
      title: "Launch Post",
      path: "/blog/launch",
      keywords: ["alpha", "compozy.loop/v1"],
    });
    expect(metadata.keywords).toEqual(["alpha", "compozy.loop/v1"]);
  });

  it("preserves page descriptions and custom social images", () => {
    const metadata = createPageMetadata({
      title: "Launch Post",
      description: "A public alpha announcement for CompozyOS.",
      path: "/blog/launch",
      image: {
        url: "/static/blog/launch.png",
        alt: "CompozyOS launch cover",
        width: 1600,
        height: 1000,
      },
    });

    expect(metadata.description).toBe("A public alpha announcement for CompozyOS.");
    expect(metadata.alternates.canonical).toBe("/blog/launch/");
    expect(metadata.openGraph.description).toBe("A public alpha announcement for CompozyOS.");
    expect(metadata.openGraph.url).toBe("https://compozy.com/blog/launch/");
    expect(metadata.openGraph.images).toEqual([
      {
        url: "/static/blog/launch.png",
        alt: "CompozyOS launch cover",
        width: 1600,
        height: 1000,
        type: "image/png",
      },
    ]);
    expect(metadata.twitter.images).toEqual([
      { url: "/static/blog/launch.png", alt: "CompozyOS launch cover" },
    ]);
  });

  it("ships a valid web manifest whose icon assets all exist in public/", () => {
    const manifest = JSON.parse(
      readFileSync(resolve(siteRoot, "public/site.webmanifest"), "utf8")
    ) as {
      id: string;
      name: string;
      short_name: string;
      description: string;
      lang: string;
      start_url: string;
      scope: string;
      icons: Array<{ src: string; purpose?: string }>;
    };
    expect(manifest.id).toBe("/");
    expect(manifest.start_url).toBe("/");
    expect(manifest.scope).toBe("/");
    expect(manifest.lang).toBe("en");
    expect(manifest.description).toBe(siteConfig.description);
    expect(manifest.icons.length).toBeGreaterThanOrEqual(3);
    for (const icon of manifest.icons) {
      expect(icon.purpose).toBeTruthy();
      expect(existsSync(resolve(siteRoot, "public", icon.src.replace(/^\//, ""))), icon.src).toBe(
        true
      );
    }
  });
});

/** The English page files by canonical address. Each translated tree has the same files. */
function pageFiles(): Map<string, string> {
  return new Map(
    [
      ["docs", "/docs/"],
      ["blog/posts", "/blog/"],
    ].flatMap(([tree, address]) =>
      readdirSync(resolve(contentRoot, tree), { recursive: true, encoding: "utf8" })
        .filter(file => file.endsWith(".mdx"))
        .map((file): [string, string] => [
          canonicalPath(address + file.replace(/(?:(?:^|\/)index)?\.mdx$/, "")),
          `${tree}/${file}`,
        ])
    )
  );
}

/** The sections and the pages that come from data and not from a page file. */
function dataPages(): Set<string> {
  return new Set(
    [
      "/",
      "/blog",
      "/marketplace",
      ...bundledExtensions.map(extension => extension.path),
      ...extensionEntries.map(marketplaceEntryPath),
      ...marketplacePlugins.map(marketplacePluginPath),
    ].map(canonicalPath)
  );
}

/** Addresses that a tagged release, a README or the npm page of a package still points at. */
const publishedAddresses = [
  ["/docs/operations/desktop-release/", "/docs/operations/desktop-app/"],
  ["/docs/computers/cloud-service/", "/docs/computers/hosted-service/"],
  ["/docs/cli-reference/", "/docs/cli/"],
  ["/docs/install/", "/docs/getting-started/installation/"],
  ["/docs/network/protocol/", "/docs/migration/#networks-bridges-and-sandbox-removal"],
  ["/docs/bridges/progress/", "/docs/migration/#networks-bridges-and-sandbox-removal"],
  ["/docs/cli/bridge/create/", "/docs/migration/#networks-bridges-and-sandbox-removal"],
  ["/docs/memory/", "/docs/migration/#memory-removal"],
  ["/docs/cli/memory/search/", "/docs/migration/#memory-removal"],
  ["/docs/cli/skill/install/", "/docs/migration/#marketplace-acquisition-hard-cut"],
  ["/docs/cli/window/float/", "/docs/cli/window/move/"],
  ["/docs/cli/window/zoom/", "/docs/cli/window/move/"],
  ["/docs/cli/window/group/", "/docs/cli/window/move/"],
  ["/docs/cli/window/resize/", "/docs/cli/layout/resize/"],
  ["/docs/cli/layout/frame-resize/", "/docs/cli/layout/resize/"],
  ["/docs/cli/bundle/activate/", "/docs/cli/extension/"],
  ["/docs/sdk/tasks/", "/docs/migration/#loop-substrate-0-9-0"],
  ["/marketplace/bundled/dev-cycle/", "/marketplace/bundled/spec-cycle/"],
  ["/marketplace/extensions/", "/marketplace/"],
  ["/marketplace/skills/find-skills/", "/marketplace/"],
  ["/protocol/", "/docs/migration/#networks-bridges-and-sandbox-removal"],
  ["/protocol/wire-format/", "/docs/migration/#networks-bridges-and-sandbox-removal"],
  ["/runtime/", "/docs/"],
  ["/runtime/migration/", "/docs/migration/"],
  ["/runtime/cli-reference/", "/docs/cli/"],
  ["/runtime/cli-reference/session/new/", "/docs/cli/session/new/"],
  ["/runtime/api-reference/sessions/", "/docs/api/"],
  ["/runtime/guides/build-your-first-extension/", "/docs/guides/build-your-first-extension/"],
  ["/runtime/core/extensions/commands/", "/docs/extensions/commands/"],
  ["/runtime/core/memory/", "/docs/migration/#memory-removal"],
] as const;

describe("public routes", () => {
  it("serves canonical English URLs from the localized routes without a redirect", async () => {
    // Next.js reads this global when the routing helper loads.
    vi.stubGlobal("AsyncLocalStorage", AsyncLocalStorage);
    const { getRedirectUrl, getRewrittenUrl, unstable_getResponseFromNextConfig } =
      await import("next/experimental/testing/server");
    const { default: nextConfig } = await import("../../next.config.mjs");

    for (const path of [
      "/",
      "/changelog",
      "/changelog/v0.3.0-beta.1",
      "/changelog/feed.xml",
      "/blog/feed.xml",
      "/docs",
      "/docs/sessions/lifecycle",
      "/integrations",
      "/integrations/claude-code",
      "/glossary",
      "/compare",
      "/llms.txt",
      "/llms-full.txt",
      "/pricing.md",
      "/llms.mdx/docs/sessions/lifecycle",
    ]) {
      const canonical = canonicalPath(path);
      const response = await unstable_getResponseFromNextConfig({
        url: absoluteUrl(canonical),
        nextConfig,
      });
      expect(getRedirectUrl(response), canonical).toBeNull();
      expect(getRewrittenUrl(response), canonical).toBe(absoluteUrl(`/en${canonical}`));
    }

    for (const [sourceUrl, expectedDestination] of [
      ["https://www.compozy.com/", "https://compozy.com/"],
      ["https://www.compozy.com/docs/", "https://compozy.com/docs/"],
      ["https://www.compozy.com/pt-BR/docs/", "https://compozy.com/pt-BR/docs/"],
      [
        "https://www.compozy.com/changelog/v0.3.0-beta.1",
        "https://compozy.com/changelog/v0.3.0-beta.1",
      ],
      ["https://compozy.com/en/", "https://compozy.com/"],
      ["https://compozy.com/en/docs/", "https://compozy.com/docs/"],
      [
        "https://compozy.com/en/docs/sessions/lifecycle/",
        "https://compozy.com/docs/sessions/lifecycle/",
      ],
      [
        "https://compozy.com/en/changelog/v0.3.0-beta.1",
        "https://compozy.com/changelog/v0.3.0-beta.1",
      ],
      ["https://compozy.com/en/llms.txt", "https://compozy.com/llms.txt"],
      ["https://compozy.com/en/pricing.md", "https://compozy.com/pricing.md"],
      ["https://compozy.com/en/blog/feed.xml", "https://compozy.com/blog/feed.xml"],
      ["https://compozy.com/en/og/docs/image.png", "https://compozy.com/og/docs/image.png"],
    ] as const) {
      const response = await unstable_getResponseFromNextConfig({
        url: sourceUrl,
        nextConfig,
      });
      expect(getRedirectUrl(response), sourceUrl).toBe(expectedDestination);
    }

    // The helper cannot show this one: Vercel writes an empty `:path*` as nothing, so a slash on
    // each side of it becomes `//`, and the page returns 404 in production only.
    const rewrites = await nextConfig.rewrites?.();
    const rules = Array.isArray(rewrites) ? rewrites : (rewrites?.beforeFiles ?? []);
    const redirects = (await nextConfig.redirects?.()) ?? [];
    expect(rules.length).toBeGreaterThan(0);
    expect(redirects.length).toBeGreaterThan(0);
    expect([...rules, ...redirects].filter(rule => /:\w+\*\//.test(rule.destination))).toEqual([]);
  });

  describe("published addresses that moved", () => {
    let redirectOf: (url: string) => Promise<string | null>;

    beforeAll(async () => {
      vi.stubGlobal("AsyncLocalStorage", AsyncLocalStorage);
      const { getRedirectUrl, unstable_getResponseFromNextConfig } =
        await import("next/experimental/testing/server");
      const { default: nextConfig } = await import("../../next.config.mjs");
      redirectOf = async url =>
        getRedirectUrl(await unstable_getResponseFromNextConfig({ url, nextConfig }));
    });

    async function follow(address: string): Promise<string> {
      let url = address;
      for (let hop = 0; hop < 3; hop += 1) {
        const target = await redirectOf(url);
        if (!target) return url;
        url = target;
      }
      return `${url} redirects again`;
    }

    it.each(publishedAddresses)("opens the current page of %s", async (published, current) => {
      for (const prefix of ["", "/pt-BR"]) {
        const address = absoluteUrl(prefix + published);
        expect(await follow(address), address).toBe(absoluteUrl(prefix + current));
      }
    });

    it.each([
      ["/runtime/core/memory/", "/docs/migration/#memory-removal"],
      ["/runtime/memory/", "/docs/migration/#memory-removal"],
      [
        "/runtime/cli-reference/bridge/create/",
        "/docs/migration/#networks-bridges-and-sandbox-removal",
      ],
      ["/runtime/install/", "/docs/getting-started/installation/"],
    ] as const)(
      "resolves legacy %s in a single hop without chaining",
      async (published, current) => {
        for (const prefix of ["", "/pt-BR"]) {
          const address = absoluteUrl(prefix + published);
          expect(await redirectOf(address), address).toBe(absoluteUrl(prefix + current));
        }
      }
    );
  });

  it("redirects to pages and headings that exist, and hides no current page", async () => {
    const { default: nextConfig } = await import("../../next.config.mjs");
    const redirects = (await nextConfig.redirects?.()) ?? [];
    const files = pageFiles();
    const pages = dataPages();

    function exists(destination: string): boolean {
      const [path = "", heading] = basePath(destination).split("#");
      const file = files.get(path);
      if (!file) return pages.has(path) && !heading;
      if (!heading) return true;
      // A translated heading keeps the ID of the English one. Each language writes its own anchors.
      const english = readFileSync(resolve(contentRoot, file), "utf8");
      if (cliHeadings(english).some(({ id }) => id === heading)) return true;
      const translated = destination.startsWith("/pt-BR/")
        ? readFileSync(resolve(contentRoot, file.replace(/^docs\//, "docs-pt-BR/")), "utf8")
        : english;
      return translated.includes(`<a id="${heading}"></a>`);
    }

    const fixed = redirects.filter(rule => !rule.destination.includes(":"));
    expect(fixed.length).toBeGreaterThan(0);
    expect(fixed.filter(rule => !exists(rule.destination))).toEqual([]);

    const current = [...files.keys(), ...pages].map(page => sitePath(page, "pt-BR"));
    const hidden = redirects
      .filter(rule => rule.source.startsWith("/pt-BR/"))
      .flatMap(rule => {
        const match = getPathMatch(rule.source, { strict: true });
        return current.filter(page => match(page)).map(page => `${rule.source} hides ${page}`);
      });
    expect(hidden).toEqual([]);
  });
});

describe("site build", () => {
  // CI has Go, so only this test can find a new dependency that stops the deploy of compozy.com.
  it("needs no Go task, because Vercel has no Go toolchain", () => {
    const repoRoot = resolve(siteRoot, "../..");
    const result = spawnSync(
      resolve(repoRoot, "node_modules/.bin/turbo"),
      ["run", "build", "--filter=@compozy/site", "--dry=json"],
      { cwd: repoRoot, encoding: "utf8", maxBuffer: 32 * 1024 * 1024 }
    );
    expect(result.status, result.stderr).toBe(0);

    const plan = JSON.parse(result.stdout) as { tasks: { taskId: string }[] };
    const tasks = plan.tasks.map(task => task.taskId);
    expect(tasks).toContain("@compozy/site#build");
    expect(tasks).not.toContain("//#codegen-check");
  });
});
