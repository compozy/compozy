import { sitePath } from "../site-locale";
import { readdirSync, statSync } from "node:fs";
import { relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { legalNav, marketingNav, isCurrentSection } from "../site-nav";
import { contentRoot } from "../content-test-utils";

type InternalLink = {
  label: string;
  href: string;
  source: string;
};

const appRoutes = new Set([
  "/",
  "/blog",
  "/changelog",
  "/blog/feed.xml",
  "/marketplace",
  "/download",
  "/pricing",
  "/legal/terms",
  "/legal/privacy",
  "/legal/refunds",
]);

function normalizeRoute(route: string): string {
  return route.replace(/\/$/, "") || "/";
}

function listMdxFiles(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = resolve(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      files.push(...listMdxFiles(fullPath));
      continue;
    }
    if (stat.isFile() && fullPath.endsWith(".mdx")) {
      files.push(fullPath);
    }
  }
  return files.sort();
}

function routeFromContentFile(file: string): string {
  const routeParts = relative(contentRoot, file)
    .replace(/\.mdx$/, "")
    .split("/");
  if (routeParts.at(-1) === "index") {
    routeParts.pop();
  }
  return normalizeRoute(`/${routeParts.join("/")}`);
}

function knownRoutes(): Set<string> {
  return new Set([...appRoutes, ...listMdxFiles(contentRoot).map(routeFromContentFile)]);
}

function marketingLinks(): InternalLink[] {
  return [
    ...marketingNav("en").map(link => ({ ...link, source: "MARKETING_NAV_LINKS" })),
    ...legalNav("en").map(link => ({ ...link, source: "LEGAL_NAV_LINKS" })),
  ];
}

function expectRouteBackedLinks(links: InternalLink[]) {
  const routes = knownRoutes();
  const missing = links
    .filter(link => !routes.has(normalizeRoute(link.href)))
    .map(link => `${link.source}: ${link.label} -> ${link.href}`);

  expect(missing).toEqual([]);
}

describe("site navigation configuration", () => {
  it("keeps configured internal navigation links backed by real routes", () => {
    expectRouteBackedLinks(marketingLinks());
  });

  it("marks a marketing section current on its route and every route nested under it", () => {
    expect(isCurrentSection("/blog", "/blog")).toBe(true);
    expect(isCurrentSection("/blog/introducing-compozyos", "/blog")).toBe(true);
    expect(isCurrentSection("/blogroll", "/blog")).toBe(false);
    expect(isCurrentSection("/", "/docs")).toBe(false);
  });
});

describe("language links", () => {
  it.each([
    "/",
    "/docs/cli/agent/?view=all#flags",
    "/changelog/v0.9.0",
    "/blog/feed.xml",
    "/llms.mdx/docs/api/",
  ])("retains the public path and suffix of %s", href => {
    const translated = sitePath(href, "pt-BR");
    expect(translated).toBe("/pt-BR" + href);
    expect(sitePath(translated, "pt-BR")).toBe(translated);
    expect(sitePath(translated, "en")).toBe(href);
  });
  it.each([
    "//cdn.example.com/docs",
    "https://example.com",
    "mailto:help@example.com",
    "#intro",
    "/install.sh",
    "/api/search",
    "/images/icon.png",
  ])("leaves %s unchanged", href => {
    expect(sitePath(href, "pt-BR")).toBe(href);
  });
});
