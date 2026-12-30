import { buildPricingMarkdown } from "@/lib/pricing-markdown";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export const dynamic = "force-static";
export const revalidate = false;

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const canonicalUrl = absoluteUrl(sitePath(canonicalPath("/pricing"), locale));

  return new Response(buildPricingMarkdown(locale), {
    headers: {
      "Content-Type": "text/markdown; charset=utf-8",
      "Cache-Control": "public, max-age=3600, must-revalidate",
      Link: `<${canonicalUrl}>; rel="canonical"`,
    },
  });
}
