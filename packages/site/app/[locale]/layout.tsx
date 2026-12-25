import "../global.css";
import * as m from "@compozy/i18n/messages/site";
import { LocaleProvider } from "@compozy/i18n/react";
import { baseLocale, isLocale } from "@compozy/i18n";
import { siteLocales, sitePath } from "@/lib/site-locale";
import { pageAlternates } from "@/lib/site-config";

import { Figtree, Geist_Mono } from "next/font/google";
import localFont from "next/font/local";
import type { CSSProperties, ReactNode } from "react";
import type { Metadata, Viewport } from "next";
import { Analytics } from "@vercel/analytics/next";
import { SpeedInsights } from "@vercel/speed-insights/next";
import { RootProvider } from "fumadocs-ui/provider/next";
import { Toaster, UIProvider } from "@compozy/ui";
import { SITE_IMAGE_PATH, siteConfig } from "@/lib/site-config";

const SITE_TOASTER_STYLE = {
  "--normal-bg": "var(--color-canvas-soft)",
  "--normal-border": "var(--color-line-soft)",
} as CSSProperties;

const figtree = Figtree({
  subsets: ["latin"],
  variable: "--font-figtree",
  display: "swap",
});

/** The display face is the same variable Instrument Sans file the app and the drafts load (`@fontsource-variable`). */
const instrumentSans = localFont({
  src: "../../node_modules/@fontsource-variable/instrument-sans/files/instrument-sans-latin-wght-normal.woff2",
  variable: "--font-instrument-sans",
  display: "swap",
  weight: "400 700",
});

const geistMono = Geist_Mono({
  subsets: ["latin"],
  variable: "--font-geist-mono",
  display: "swap",
});

interface LanguageProps {
  params: Promise<{ locale: string }>;
}

function pageLanguage(segment: string) {
  return isLocale(segment) ? segment : baseLocale;
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function generateMetadata({ params }: LanguageProps): Promise<Metadata> {
  const locale = pageLanguage((await params).locale);
  const description = m.site_description({}, { locale });
  const siteImage = sitePath(SITE_IMAGE_PATH, locale);
  return {
    metadataBase: new URL(siteConfig.url),
    applicationName: siteConfig.name,
    title: {
      default: siteConfig.name,
      template: "%s | CompozyOS",
    },
    description,
    alternates: pageAlternates("/", locale),
    openGraph: {
      type: "website",
      locale: locale === "en" ? "en_US" : "pt_BR",
      url: locale === "en" ? siteConfig.url : siteConfig.url + "/pt-BR/",
      siteName: siteConfig.name,
      title: siteConfig.name,
      description,
      images: [
        {
          url: siteImage,
          width: 1200,
          height: 630,
          alt: m.site_og({}, { locale }),
        },
      ],
    },
    twitter: {
      card: "summary_large_image",
      title: siteConfig.name,
      description,
      images: [siteImage],
    },
    robots: {
      index: true,
      follow: true,
    },
    icons: {
      icon: [
        { url: "/favicon.svg", type: "image/svg+xml" },
        { url: "/favicon.ico", sizes: "any" },
      ],
      apple: [{ url: "/apple-touch-icon.png", sizes: "180x180", type: "image/png" }],
    },
    manifest: "/site.webmanifest",
  };
}

export const viewport: Viewport = {
  themeColor: "#0a0a0a",
};

export default async function RootLayout({
  children,
  params,
}: LanguageProps & { children: ReactNode }) {
  const locale = pageLanguage((await params).locale);
  return (
    <html
      lang={locale}
      className={`dark ${figtree.variable} ${instrumentSans.variable} ${geistMono.variable}`}
    >
      <body className="flex min-h-dvh flex-col bg-fd-background font-sans text-fd-foreground antialiased">
        {/* Above the fixed site header (z-50), which paints later in the document. */}
        <a
          href="#main-content"
          className="sr-only focus:not-sr-only focus:fixed focus:top-4 focus:left-4 focus:z-[60] focus:rounded-lg focus:border focus:border-line focus:bg-elevated focus:px-4 focus:py-2 focus:text-sm focus:font-medium focus:text-fg"
        >
          {m.site_skip({}, { locale })}
        </a>
        <LocaleProvider locale={locale}>
          <UIProvider>
            <Toaster
              // D9: the site's toasts keep the lifted canvas-soft surface and soft hairline.
              style={SITE_TOASTER_STYLE}
            />
            {/* Docs search is the docs shell's own palette (components/docs/docs-search.tsx), a
              client of the same `/api/search` index; Fumadocs' dialog and its ⌘K are off. */}
            <RootProvider search={{ enabled: false }} theme={{ enabled: false }}>
              {children}
            </RootProvider>
          </UIProvider>
        </LocaleProvider>
        <Analytics />
        <SpeedInsights />
      </body>
    </html>
  );
}
