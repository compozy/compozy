import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import CategoryArchivePage, {
  generateMetadata,
  generateStaticParams,
} from "@/app/[locale]/blog/categories/[category]/page";
import { categoryLabel } from "@/components/blog/format";
import { BLOG_CATEGORIES, postsByCategory } from "../blog";
import { siteLocales, sitePath } from "../site-locale";

vi.mock("@/components/blog/blog-page", () => ({
  BlogPage: () => null,
}));

vi.mock("@/lib/blog", async importOriginal => {
  const actual = await importOriginal<typeof import("../blog")>();
  return {
    ...actual,
    postsByCategory: vi.fn((category, locale) => actual.postsByCategory(category, locale)),
  };
});

function pageProps(category: string, locale = "en") {
  return {
    params: Promise.resolve({ category, locale }),
  };
}

function parseJsonLd(html: string): Record<string, unknown> {
  const match = /<script type="application\/ld\+json">([\s\S]*?)<\/script>/.exec(html);
  if (!match?.[1]) throw new Error("Expected JSON-LD script in rendered category archive HTML");
  return JSON.parse(match[1]) as Record<string, unknown>;
}

afterEach(() => {
  vi.clearAllMocks();
});

describe("blog category routes", () => {
  it("generates a static route for every public blog category", () => {
    expect(generateStaticParams()).toEqual(BLOG_CATEGORIES.map(category => ({ category })));
  });

  it("publishes canonical metadata and RSS alternates for every category archive", async () => {
    for (const locale of siteLocales) {
      for (const category of BLOG_CATEGORIES) {
        const label = categoryLabel(category, locale);
        const metadata = await generateMetadata(pageProps(category, locale));
        const expectedCanonical = sitePath(`/blog/categories/${category}/`, locale);

        expect(metadata.alternates?.canonical, `${locale}:${category}`).toBe(expectedCanonical);
        expect(metadata.alternates?.languages, `${locale}:${category}`).toEqual({
          en: `/blog/categories/${category}/`,
          "pt-BR": `/pt-BR/blog/categories/${category}/`,
          "x-default": `/blog/categories/${category}/`,
        });
        expect(metadata.alternates?.types, `${locale}:${category}`).toEqual({
          "application/rss+xml": sitePath("/blog/feed.xml", locale),
        });
        expect(metadata.openGraph?.url, `${locale}:${category}`).toBe(
          `https://compozy.com${expectedCanonical}`
        );
        expect(metadata.robots, `${locale}:${category}`).toEqual({
          index: postsByCategory(category, locale).length > 0,
          follow: true,
        });
        expect(metadata.title, `${locale}:${category}`).toContain(label);
      }
    }
  });

  it("omits hreflang alternates and sets noindex when a category archive has no posts", async () => {
    vi.mocked(postsByCategory).mockReturnValueOnce([]);

    const metadata = await generateMetadata(pageProps("runtime", "en"));

    expect(metadata.robots).toEqual({ index: false, follow: true });
    expect(metadata.alternates?.canonical).toBe("/blog/categories/runtime/");
    expect(metadata.alternates?.languages).toBeUndefined();
    expect(metadata.alternates?.types).toEqual({ "application/rss+xml": "/blog/feed.xml" });
  });

  it("triggers notFound for unknown categories in generateMetadata", async () => {
    await expect(generateMetadata(pageProps("unknown-category" satisfies string))).rejects.toThrow(
      "NEXT_HTTP_ERROR_FALLBACK;404"
    );
    expect((BLOG_CATEGORIES as readonly string[]).includes("unknown-category")).toBe(false);
  });

  it("renders BlogCategoryJsonLd with CollectionPage, ItemList, and category breadcrumbs", async () => {
    const html = renderToStaticMarkup(await CategoryArchivePage(pageProps("runtime", "en")));
    const doc = parseJsonLd(html);
    const graph = doc["@graph"] as Array<Record<string, unknown>>;

    expect(graph.some(node => node["@type"] === "CollectionPage")).toBe(true);
    expect(graph.some(node => node["@type"] === "ItemList")).toBe(true);
    const breadcrumbs = graph.find(node => node["@type"] === "BreadcrumbList");
    const crumbs = breadcrumbs?.itemListElement as Array<{ name: string }>;
    expect(crumbs.map(crumb => crumb.name)).toEqual(["Home", "Blog", "Runtime"]);
  });

  it("keeps category route slugs stable and URL-safe", () => {
    for (const category of BLOG_CATEGORIES) {
      expect(category, category).toMatch(/^[a-z0-9]+(?:-[a-z0-9]+)*$/);
      expect(categoryLabel(category), category).not.toBe(category);
    }
  });
});
