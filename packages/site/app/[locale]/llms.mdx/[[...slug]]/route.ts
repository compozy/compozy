import { siteLocale } from "@/lib/site-route";
import { docsFor } from "@/lib/localized-source";
import { type NextRequest, NextResponse } from "next/server";
import { notFound } from "next/navigation";
import { getLLMText } from "@/lib/get-llm-text";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { docsSource } from "@/lib/source";

export const dynamic = "force-static";
export const revalidate = false;

export function generateStaticParams() {
  return docsSource
    .generateParams()
    .map(p => ({ locale: "en", slug: ["docs", ...(p.slug ?? [])] }));
}

export async function GET(
  _req: NextRequest,
  { params }: { params: Promise<{ locale?: string; slug?: string[] }> }
) {
  const { slug = [], locale: segment } = await params;
  const locale = siteLocale(segment);
  const [tree, ...rest] = slug;
  if (tree !== "docs") notFound();

  const page = docsFor(locale).getPage(rest);
  if (!page) notFound();

  const body = await getLLMText(page, locale);
  return new NextResponse(body, {
    headers: {
      "Content-Type": "text/markdown; charset=utf-8",
      // Search engines list the page and not its Markdown copy.
      Link: `<${absoluteUrl(sitePath(canonicalPath(page.url), locale))}>; rel="canonical"`,
    },
  });
}
