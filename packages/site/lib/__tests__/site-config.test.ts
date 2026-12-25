import { AsyncLocalStorage } from "node:async_hooks";
import { spawnSync } from "node:child_process";
import { resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { siteRoot } from "../content-test-utils";
import { absoluteUrl, canonicalPath, createPageMetadata, siteConfig } from "../site-config";

describe("site config metadata helpers", () => {
  it("builds absolute URLs and canonical paths consistently", () => {
    expect(siteConfig.url).toBe("https://compozy.com");
    expect(absoluteUrl("/docs")).toBe("https://compozy.com/docs");
    expect(absoluteUrl("/docs/")).toBe("https://compozy.com/docs/");
    expect(canonicalPath()).toBe("/");
    expect(canonicalPath("")).toBe("/");
    expect(canonicalPath("/")).toBe("/");
    expect(canonicalPath("/docs")).toBe("/docs/");
    expect(canonicalPath("/docs/")).toBe("/docs/");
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
            alt: "Runtime Overview | CompozyOS",
          },
        ],
      },
      twitter: {
        card: "summary_large_image",
        title: "Runtime Overview",
        description: siteConfig.description,
        images: ["/og/docs/image.png"],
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
    expect(metadata.alternates.languages.en).toBe("/docs/sessions/");
    expect(metadata.openGraph.locale).toBe("pt_BR");
    expect(metadata.openGraph.images[0]?.url).toBe("/pt-BR/og/docs/sessions/image.png");
  });

  it("falls back to static OG image for the home page", () => {
    const metadata = createPageMetadata({ title: "CompozyOS", path: "/" });
    expect(metadata.openGraph.images).toEqual([
      {
        url: "/opengraph-image",
        width: 1200,
        height: 630,
        alt: "CompozyOS | CompozyOS",
      },
    ]);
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
      },
    ]);
    expect(metadata.twitter.images).toEqual(["/static/blog/launch.png"]);
  });
});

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

    // The helper cannot show this one: Vercel writes an empty `:path*` as nothing, so a slash on
    // each side of it becomes `//`, and the page returns 404 in production only.
    const rewrites = await nextConfig.rewrites?.();
    const rules = Array.isArray(rewrites) ? rewrites : (rewrites?.beforeFiles ?? []);
    expect(rules.length).toBeGreaterThan(0);
    expect(rules.filter(rule => /:\w+\*\//.test(rule.destination))).toEqual([]);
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
