import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import type { Metadata } from "next";
import { DownloadPage } from "@/components/download/download-page";
import { formatDate } from "@/lib/changelog/timeline";
import { getDesktopRelease } from "@/lib/release/desktop-downloads";
import { createPageMetadata } from "@/lib/site-config";

export const revalidate = 300;

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  return createPageMetadata({
    locale,
    title: m.site_meta_download({}, { locale }),
    description: m.site_meta_download_summary({}, { locale }),
    path: "/download",
    keywords:
      locale === "pt-BR"
        ? [
            "baixar o CompozyOS",
            "CompozyOS para desktop",
            "macOS",
            "Linux",
            "Windows",
            "AppImage",
            "DMG",
            "EXE",
          ]
        : [
            "CompozyOS download",
            "CompozyOS desktop app",
            "macOS",
            "Linux",
            "Windows",
            "AppImage",
            "DMG",
            "EXE",
          ],
  });
}

export default async function Page({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const release = await getDesktopRelease();
  const releaseDate = release.status === "ready" ? formatDate(release.publishedAt, locale) : null;
  return <DownloadPage release={release} releaseDate={releaseDate} />;
}
