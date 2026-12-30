import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import BlogIndexPage from "../../app/[locale]/blog/page";
import BlogPostPage, {
  generateMetadata,
  generateStaticParams,
} from "../../app/[locale]/blog/[slug]/page";
import { categoryLabel } from "@/components/blog/format";
import { siteLocales, sitePath } from "../site-locale";
import { allPosts, authorByHandle, blogPostCover } from "../blog";

vi.mock("@/components/blog/blog-page", () => ({
  BlogPage: () => null,
}));

vi.mock("@/components/blog/post-article", () => ({
  PostArticle: () => null,
}));

vi.mock("@/components/blog/mdx-content", () => ({
  MdxContent: () => null,
}));

function pageProps(slug: string, locale = "en") {
  return {
    params: Promise.resolve({ slug, locale }),
  };
}

function parseJsonLd(html: string): Record<string, unknown> {
  const match = /<script type="application\/ld\+json">([\s\S]*?)<\/script>/.exec(html);
  if (!match?.[1]) throw new Error("Expected JSON-LD script in rendered blog post HTML");
  return JSON.parse(match[1]) as Record<string, unknown>;
}

describe("blog metadata", () => {
  it("generates one static route per public post slug", () => {
    expect(generateStaticParams()).toEqual(
      allPosts().map(post => ({ slug: post.slug.replace(/^posts\//, "") }))
    );
  });

  it("publishes canonical metadata, branded OG image, and RSS/Markdown alternates for every blog post", async () => {
    for (const locale of siteLocales) {
      for (const post of allPosts(locale)) {
        const publicSlug = post.slug.replace(/^posts\//, "");
        const metadata = await generateMetadata(pageProps(publicSlug, locale));
        const expectedCanonical = sitePath(`${post.permalink}/`, locale);
        const expectedOgImage = sitePath(`/og/blog/${publicSlug}/image.png`, locale);

        expect(metadata.title, `${locale}:${post.slug}`).toBe(post.title);
        expect(metadata.description, `${locale}:${post.slug}`).toBe(post.description);
        expect(metadata.alternates?.canonical, `${locale}:${post.slug}`).toBe(expectedCanonical);
        expect(metadata.alternates?.types, `${locale}:${post.slug}`).toEqual({
          "application/rss+xml": sitePath("/blog/feed.xml", locale),
          "text/markdown": sitePath(`/llms.mdx/blog/${publicSlug}/`, locale),
        });
        expect(metadata.openGraph?.title, `${locale}:${post.slug}`).toBe(post.title);
        expect(metadata.openGraph?.description, `${locale}:${post.slug}`).toBe(post.description);
        expect(metadata.openGraph?.url, `${locale}:${post.slug}`).toBe(
          `https://compozy.com${expectedCanonical}`
        );
        const author = authorByHandle(post.author, locale);
        expect(metadata.authors, `${locale}:${post.slug}`).toEqual([
          { name: author?.name ?? post.author, url: author?.github },
        ]);
        expect(metadata.openGraph, `${locale}:${post.slug}`).toMatchObject({
          type: "article",
          publishedTime: post.date,
          modifiedTime: post.updated ?? post.date,
          authors: author?.github ? [author.github] : undefined,
          section: categoryLabel(post.category, locale),
          tags: post.tags,
        });
        const openGraphImage =
          Array.isArray(metadata.openGraph?.images) &&
          typeof metadata.openGraph.images[0] === "object"
            ? (metadata.openGraph.images[0] as {
                url?: string;
                width?: number;
                height?: number;
                type?: string;
              })
            : null;
        expect(openGraphImage, `${locale}:${post.slug}`).toMatchObject({
          url: expectedOgImage,
          width: 1200,
          height: 630,
          type: "image/png",
        });
        expect(metadata.robots, `${locale}:${post.slug}`).toEqual({
          index: true,
          follow: true,
          googleBot: { index: true, follow: true, "max-image-preview": "large" },
        });
        expect(metadata.twitter?.title, `${locale}:${post.slug}`).toBe(post.title);
        expect(metadata.twitter?.description, `${locale}:${post.slug}`).toBe(post.description);
      }
    }
  });

  it("triggers notFound for unknown posts in generateMetadata", async () => {
    await expect(generateMetadata(pageProps("unknown-post"))).rejects.toThrow(
      "NEXT_HTTP_ERROR_FALLBACK;404"
    );
  });

  it("renders BlogPostJsonLd graph with category breadcrumb, author E-E-A-T, and cover ImageObject", async () => {
    const post = allPosts("en")[0]!;
    const publicSlug = post.slug.replace(/^posts\//, "");
    const cover = blogPostCover(post);
    const html = renderToStaticMarkup(await BlogPostPage(pageProps(publicSlug, "en")));
    const doc = parseJsonLd(html);
    const graph = doc["@graph"] as Array<Record<string, unknown>>;

    const posting = graph.find(node => node["@type"] === "BlogPosting");
    const breadcrumbs = graph.find(node => node["@type"] === "BreadcrumbList");
    const person = graph.find(node => node["@type"] === "Person");

    expect(posting).toMatchObject({
      headline: post.title,
      articleSection: categoryLabel(post.category, "en"),
      image: {
        "@type": "ImageObject",
        url: `https://compozy.com${cover.src}`,
        width: cover.width,
        height: cover.height,
        caption: cover.alt,
      },
    });
    expect(person).toMatchObject({
      name: "Pedro Nauck",
      sameAs: ["https://github.com/pedronauck"],
    });
    const crumbs = breadcrumbs?.itemListElement as Array<{ name: string; item: string }>;
    expect(crumbs.map(crumb => crumb.name)).toEqual([
      "Home",
      "Blog",
      categoryLabel(post.category, "en"),
      post.title,
    ]);
    expect(crumbs[2]?.item).toBe(`https://compozy.com/blog/categories/${post.category}/`);
  });

  it("renders BlogIndexJsonLd graph with CollectionPage, Blog, ItemList, and breadcrumbs", async () => {
    const html = renderToStaticMarkup(
      await BlogIndexPage({ params: Promise.resolve({ locale: "en" }) })
    );
    const doc = parseJsonLd(html);
    const graph = doc["@graph"] as Array<Record<string, unknown>>;

    expect(graph.some(node => node["@type"] === "CollectionPage")).toBe(true);
    expect(graph.some(node => node["@type"] === "Blog")).toBe(true);
    expect(graph.some(node => node["@type"] === "ItemList")).toBe(true);
    expect(graph.some(node => node["@type"] === "BreadcrumbList")).toBe(true);
  });
});
