import { isExternalHref } from "@/components/site/links";
import { sitePath } from "../site-locale";
import { readdirSync, statSync } from "node:fs";
import { relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
  footerSections,
  isCurrentSection,
  legalNav,
  localizedRouteHref,
  marketingNav,
} from "../site-nav";
import { contentRoot } from "../content-test-utils";

type InternalLink = {
  label: string;
  href: string;
  source: string;
};

const appRoutes = new Set([
  "/",
  "/abuse",
  "/blog",
  "/blog/feed.xml",
  "/changelog",
  "/changelog/feed.xml",
  "/compare",
  "/download",
  "/glossary",
  "/integrations",
  "/legal/privacy",
  "/legal/refunds",
  "/legal/terms",
  "/llms.txt",
  "/marketplace",
  "/pricing",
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
    ...footerSections("en").flatMap(section =>
      section.links.flatMap(link =>
        isExternalHref(link.href) ? [] : [{ ...link, source: `FOOTER_${section.id.toUpperCase()}` }]
      )
    ),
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

  it("keeps English and Portuguese footer sections structurally aligned", () => {
    const enSections = footerSections("en");
    const ptSections = footerSections("pt-BR");

    expect(ptSections.map(section => section.id)).toEqual(enSections.map(section => section.id));
    for (const [index, section] of enSections.entries()) {
      expect(ptSections[index]?.links.map(link => link.href)).toEqual(
        section.links.map(link => link.href)
      );
    }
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

  it.each([
    ["/", "en", "/"],
    ["/", "pt-BR", "/pt-BR/"],
    ["/pricing", "en", "/pricing/"],
    ["/pricing", "pt-BR", "/pt-BR/pricing/"],
    ["/pt-BR/pricing/", "en", "/pricing/"],
    ["/pt-BR/pricing/", "pt-BR", "/pt-BR/pricing/"],
    ["/en/docs/cli/", "en", "/docs/cli/"],
    ["/en/docs/cli/", "pt-BR", "/pt-BR/docs/cli/"],
    ["/changelog/v0.9.0", "en", "/changelog/v0.9.0"],
    ["/changelog/v0.9.0", "pt-BR", "/pt-BR/changelog/v0.9.0"],
    ["/missing", "en", "/"],
    ["/missing", "pt-BR", "/pt-BR/"],
    [null, "en", "/"],
    [null, "pt-BR", "/pt-BR/"],
  ] as const)(
    "resolves canonical locale-switcher href for %s -> %s",
    (pathname, target, expected) => {
      expect(localizedRouteHref(pathname, target)).toBe(expected);
    }
  );

  it("appends query and fragment suffixes only to public routes after canonicalization", () => {
    expect(localizedRouteHref("/docs/cli/agent", "pt-BR", "?view=all#flags")).toBe(
      "/pt-BR/docs/cli/agent/?view=all#flags"
    );
    expect(localizedRouteHref("/pt-BR/blog/", "en", "?topic=automation")).toBe(
      "/blog/?topic=automation"
    );
    expect(localizedRouteHref("/missing", "pt-BR", "?view=all#flags")).toBe("/pt-BR/");
    expect(localizedRouteHref(null, "en", "#top")).toBe("/");
  });
});
