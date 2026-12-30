import { type NextRequest, NextResponse } from "next/server";
import { notFound } from "next/navigation";
import { allPosts, postBySlug } from "@/lib/blog";
import { getBlogPostMarkdown } from "@/lib/blog-markdown";
import { getLLMText } from "@/lib/get-llm-text";
import { docsFor } from "@/lib/localized-source";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { siteLocales, sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";
import { docsSource } from "@/lib/source";

export const dynamic = "force-static";
export const revalidate = false;

const POSTS_PREFIX_PATTERN = /^posts\//;

export function generateStaticParams() {
  const enDocs = docsSource
    .generateParams()
    .map(p => ({ locale: "en", slug: ["docs", ...(p.slug ?? [])] }));
  // Match `docs/[[...slug]]/page.tsx`: prerender non-CLI Portuguese docs; cache CLI leaves on demand.
  const ptDocs = docsFor("pt-BR")
    .generateParams()
    .flatMap(p =>
      p.slug?.[0] !== "cli" || p.slug.length === 1
        ? [{ locale: "pt-BR", slug: ["docs", ...(p.slug ?? [])] }]
        : []
    );
  const blogPosts = siteLocales.flatMap(locale =>
    allPosts(locale).map(post => ({
      locale,
      slug: ["blog", post.slug.replace(POSTS_PREFIX_PATTERN, "")],
    }))
  );
  return [...enDocs, ...ptDocs, ...blogPosts];
}

export async function GET(
  _req: NextRequest,
  { params }: { params: Promise<{ locale?: string; slug?: string[] }> }
) {
  const { slug = [], locale: segment } = await params;
  const locale = siteLocale(segment);
  const [tree, ...rest] = slug;

  if (tree === "docs") {
    const page = docsFor(locale).getPage(rest);
    if (!page) notFound();

    const body = await getLLMText(page, locale);
    return new NextResponse(body, {
      headers: {
        "Content-Type": "text/markdown; charset=utf-8",
        "Cache-Control": "public, max-age=3600, must-revalidate",
        // Search engines list the page and not its Markdown copy.
        Link: `<${absoluteUrl(sitePath(canonicalPath(page.url), locale))}>; rel="canonical"`,
      },
    });
  }

  if (tree === "blog") {
    if (rest.length !== 1) notFound();
    const post = postBySlug(rest[0]!, locale);
    if (!post) notFound();

    const body = getBlogPostMarkdown(post, locale);
    if (body === null) notFound();

    return new NextResponse(body, {
      headers: {
        "Content-Type": "text/markdown; charset=utf-8",
        "Cache-Control": "public, max-age=3600, must-revalidate",
        Link: `<${absoluteUrl(sitePath(canonicalPath(post.permalink), locale))}>; rel="canonical"`,
      },
    });
  }

  notFound();
}
