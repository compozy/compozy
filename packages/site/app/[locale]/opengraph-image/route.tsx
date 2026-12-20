import { renderLandingOG } from "@/lib/og/templates/landing";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";

export const dynamic = "force-static";
export function generateStaticParams() {
  return [{ locale: "pt-BR" }];
}
export async function GET(_request: Request, { params }: SitePageProps) {
  return renderLandingOG(siteLocale((await params).locale));
}
