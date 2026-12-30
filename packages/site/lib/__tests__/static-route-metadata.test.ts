import { createElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import * as siteMessages from "@compozy/i18n/messages/site";
import { absoluteUrl, siteConfig } from "../site-config";
import { siteLocales, sitePath } from "../site-locale";

vi.mock("next/font/google", () => ({
  Figtree: () => ({ variable: "--font-figtree" }),
  Geist_Mono: () => ({ variable: "--font-geist-mono" }),
}));

vi.mock("next/font/local", () => ({
  default: () => ({ variable: "--font-instrument-sans" }),
}));

vi.mock("@vercel/analytics/next", () => ({
  Analytics: () => null,
}));

vi.mock("@vercel/speed-insights/next", () => ({
  SpeedInsights: () => null,
}));

vi.mock("fumadocs-ui/provider/next", () => ({
  RootProvider: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("@compozy/ui", () => ({
  Toaster: () => null,
  UIProvider: ({ children }: { children: ReactNode }) => children,
}));

import RootLayout, { generateMetadata, viewport } from "@/app/[locale]/layout";

describe("static public route metadata", () => {
  it("publishes canonical metadata for the blog index in en and pt-BR", async () => {
    const { blogMetadata } = await import("@/app/[locale]/blog/metadata");
    const en = blogMetadata("en");

    expect(en.title).toBe("AI agent engineering guides and experiments");
    expect(en.description).toBe(
      "Practical experiments, guides, and reusable tools for reviewing AI agent work, recovering interrupted tasks, and building automation you can inspect."
    );
    expect(en.alternates?.canonical).toBe("/blog/");
    expect(en.alternates?.types).toMatchObject({ "application/rss+xml": "/blog/feed.xml" });
    expect(en.openGraph?.title).toBe(en.title);
    expect(en.openGraph?.description).toBe(en.description);
    expect(en.openGraph?.url).toBe("https://compozy.com/blog/");
    expect(en.openGraph?.siteName).toBe(siteConfig.name);
    expect(en.twitter).toMatchObject({
      card: "summary_large_image",
      title: en.title,
      description: en.description,
    });

    const pt = blogMetadata("pt-BR");
    expect(pt.title).toBe("Guias e experimentos de engenharia de agentes de IA");
    expect(pt.alternates?.canonical).toBe("/pt-BR/blog/");
    expect(pt.alternates?.types).toMatchObject({
      "application/rss+xml": "/pt-BR/blog/feed.xml",
    });
  });

  it("publishes canonical metadata for the changelog index in en and pt-BR", async () => {
    const { changelogMetadata } = await import("@/app/[locale]/changelog/metadata");
    const en = changelogMetadata("en");

    expect(en.title).toBe("Changelog and release notes");
    expect(en.description).toBe(
      "Complete GitHub release notes, pull requests, contributors, and downloadable assets for every CompozyOS release from v0.3.0-beta.1 onward."
    );
    expect(en.alternates?.canonical).toBe("/changelog/");
    expect(en.alternates?.types).toMatchObject({
      "application/rss+xml": "/changelog/feed.xml",
    });
    expect(en.openGraph?.title).toBe("Changelog and release notes");
    expect(en.openGraph?.description).toBe(en.description);
    expect(en.openGraph?.url).toBe("https://compozy.com/changelog/");
    expect(en.openGraph?.siteName).toBe(siteConfig.name);
    expect(en.twitter).toMatchObject({
      card: "summary_large_image",
      title: "Changelog and release notes",
      description: en.description,
    });

    const pt = changelogMetadata("pt-BR");
    expect(pt.title).toBe("Histórico de versões e notas de lançamento");
    expect(pt.description).toBe(
      "Notas de versão completas do CompozyOS no GitHub com pull requests, colaboradores e arquivos disponíveis desde a v0.3.0-beta.1."
    );
    expect(pt.alternates?.canonical).toBe("/pt-BR/changelog/");
    expect(pt.alternates?.types).toMatchObject({
      "application/rss+xml": "/pt-BR/changelog/feed.xml",
    });
  });

  it("keeps root metadata aligned with site identity without leaking homepage alternates", async () => {
    expect(siteConfig.description).toBe(
      "See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you."
    );

    const en = await generateMetadata({ params: Promise.resolve({ locale: "en" }) });
    expect(en.metadataBase?.toString()).toBe("https://compozy.com/");
    expect(en.applicationName).toBe(siteConfig.name);
    expect(en.title).toEqual({
      default: siteConfig.name,
      template: "%s | CompozyOS",
    });
    expect(en.description).toBe(siteConfig.description);
    expect(en.alternates).toBeUndefined();
    expect(en.other).toEqual({ "content-language": "en" });
    expect(en.openGraph).toMatchObject({
      type: "website",
      locale: "en_US",
      alternateLocale: ["pt_BR"],
      url: "https://compozy.com/",
      siteName: siteConfig.name,
      title: siteConfig.name,
      description: siteConfig.description,
      images: [
        {
          url: "/opengraph-image/",
          width: 1200,
          height: 630,
          type: "image/png",
          alt: siteMessages.site_og({}, { locale: "en" }),
        },
      ],
    });
    expect(en.twitter).toMatchObject({
      card: "summary_large_image",
      title: siteConfig.name,
      description: siteConfig.description,
      images: [{ url: "/opengraph-image/", alt: siteMessages.site_og({}, { locale: "en" }) }],
    });
    expect(en.robots).toEqual({ index: true, follow: true });
    expect(en.icons).toMatchObject({
      icon: expect.arrayContaining([
        { url: "/favicon.svg", type: "image/svg+xml" },
        { url: "/favicon.ico", sizes: "any" },
        { url: "/icon-192.png", sizes: "192x192", type: "image/png" },
      ]),
    });
    expect(en.manifest).toBe("/site.webmanifest");

    const pt = await generateMetadata({ params: Promise.resolve({ locale: "pt-BR" }) });
    expect(pt.alternates).toBeUndefined();
    expect(pt.other).toEqual({ "content-language": "pt-BR" });
    expect(pt.openGraph).toMatchObject({
      type: "website",
      locale: "pt_BR",
      alternateLocale: ["en_US"],
      url: "https://compozy.com/pt-BR/",
    });
    expect(pt.twitter).toMatchObject({
      images: [
        { url: "/pt-BR/opengraph-image/", alt: siteMessages.site_og({}, { locale: "pt-BR" }) },
      ],
    });

    expect(viewport).toEqual({
      themeColor: "#0a0a0a",
      colorScheme: "dark",
      width: "device-width",
      initialScale: 1,
    });
  });

  it("renders html lang and SiteIdentityJsonLd for every locale in RootLayout", async () => {
    for (const locale of siteLocales) {
      const html = renderToStaticMarkup(
        await RootLayout({
          params: Promise.resolve({ locale }),
          children: createElement("main", { id: "main-content" }),
        })
      );

      expect(html).toContain(`<html lang="${locale}"`);
      expect(html).toContain(siteMessages.site_skip({}, { locale }));

      const match = /<script type="application\/ld\+json">([\s\S]*?)<\/script>/.exec(html);
      expect(match?.[1], locale).toBeTruthy();
      const graph = JSON.parse(match?.[1] ?? "{}") as {
        "@context"?: string;
        "@graph"?: Array<Record<string, unknown>>;
      };
      expect(graph["@context"]).toBe("https://schema.org");
      const nodes = graph["@graph"] ?? [];
      expect(nodes).toEqual(
        expect.arrayContaining([
          expect.objectContaining({
            "@type": "Organization",
            name: siteConfig.name,
            legalName: "Compozy, LLC",
          }),
          expect.objectContaining({
            "@type": "WebSite",
            name: siteConfig.name,
            inLanguage: locale,
            url: absoluteUrl(sitePath("/", locale)),
          }),
        ])
      );
    }

    const fallbackHtml = renderToStaticMarkup(
      await RootLayout({
        params: Promise.resolve({ locale: "unknown-segment" }),
        children: createElement("main", { id: "main-content" }),
      })
    );
    expect(fallbackHtml).toContain('<html lang="en"');
  });
});
