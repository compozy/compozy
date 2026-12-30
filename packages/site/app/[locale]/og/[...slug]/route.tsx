import { notFound } from "next/navigation";
import { collectStaticOGSlugs, resolveOGRoute } from "@/lib/og/resolve-route";
import { renderBlogOG } from "@/lib/og/templates/blog";
import { renderDocsOG } from "@/lib/og/templates/docs";
import { renderPageOG } from "@/lib/og/templates/section";
import { siteLocale } from "@/lib/site-route";

export const dynamic = "force-static";

interface RouteParams {
  locale?: string;
  slug: string[];
}

const TRAILING = "image.png" as const;

function withImageSuffix(slug: string[]): string[] {
  return [...slug, TRAILING];
}

export function generateStaticParams(): RouteParams[] {
  // Generate translated, CLI-leaf, plugin, and release images on first request and reuse the static response.
  return collectStaticOGSlugs().map(slug => ({
    locale: "en",
    slug: withImageSuffix(slug),
  }));
}

export async function GET(_req: Request, { params }: { params: Promise<RouteParams> }) {
  const { slug, locale: segment } = await params;
  const locale = siteLocale(segment);
  if (slug.length < 2 || slug[slug.length - 1] !== TRAILING) notFound();

  const [tree, ...rest] = slug.slice(0, -1);
  const resolved = await resolveOGRoute(tree, rest, locale);
  if (!resolved) notFound();
  if (resolved.kind === "missing-release") {
    // Return a normal 404 Response instead of throwing notFound() so Next.js finalizes the
    // response and collects the release fetch's bounded revalidation interval.
    return new Response("Not found", {
      status: 404,
      headers: { "Cache-Control": "public, max-age=60, s-maxage=60" },
    });
  }

  if (resolved.kind === "doc") {
    return renderDocsOG({
      locale: resolved.locale,
      variant: resolved.variant,
      title: resolved.title,
      description: resolved.description,
      path: resolved.path,
    });
  }
  if (resolved.kind === "blog") {
    return renderBlogOG({
      locale: resolved.locale,
      title: resolved.title,
      description: resolved.description,
      slug: resolved.slug,
      date: resolved.date,
      author: resolved.author,
    });
  }
  return renderPageOG({
    locale: resolved.locale,
    eyebrow: resolved.eyebrow,
    title: resolved.title,
    description: resolved.description,
    path: resolved.path,
    meta: resolved.meta,
    chips: resolved.chips,
  });
}
