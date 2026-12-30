import type { Locale } from "@compozy/i18n";
import type { Metadata } from "next";
import { describe, expect, it, vi } from "vitest";
import type { ChangelogRelease, ChangelogReleasesResult } from "@/lib/changelog/types";

const mockedRelease = vi.hoisted((): ChangelogRelease => ({
  version: "v0.3.0-beta.1",
  name: null,
  summary: "First public beta introducing local agent sessions, permissions, and the compozy CLI.",
  body: "### Features\n\n- Local agent sessions, permissions, and CLI.",
  publishedAt: "2026-07-01T00:00:00Z",
  channel: "beta",
  prerelease: true,
  url: "https://github.com/compozy/compozy/releases/tag/v0.3.0-beta.1",
  assets: [],
  sourceArchiveUrl: "https://github.com/compozy/compozy/archive/refs/tags/v0.3.0-beta.1.tar.gz",
  sourceZipUrl: "https://github.com/compozy/compozy/archive/refs/tags/v0.3.0-beta.1.zip",
  headings: [],
  pullRequestNumbers: [],
}));

vi.mock("@/lib/changelog/github-client", () => ({
  loadChangelogReleases: vi.fn(async (): Promise<ChangelogReleasesResult> => ({
    status: "ready",
    releases: [mockedRelease],
  })),
  loadChangelogReleaseByTag: vi.fn(async () => ({ status: "missing" as const })),
  loadReleasePullRequests: vi.fn(async () => ({
    status: "ready" as const,
    contributors: [],
    pullRequests: [],
  })),
}));

import { generateMetadata as generateAbuseMetadata } from "@/app/[locale]/(home)/abuse/page";
import { generateMetadata as generateCompareMetadata } from "@/app/[locale]/(home)/compare/page";
import { generateMetadata as generateDownloadMetadata } from "@/app/[locale]/(home)/download/page";
import { generateMetadata as generateGlossaryMetadata } from "@/app/[locale]/(home)/glossary/page";
import { generateMetadata as generateIntegrationDetailMetadata } from "@/app/[locale]/(home)/integrations/[provider]/page";
import { generateMetadata as generateIntegrationsMetadata } from "@/app/[locale]/(home)/integrations/page";
import { generateMetadata as generateHomeMetadata } from "@/app/[locale]/(home)/page";
import { generateMetadata as generatePricingMetadata } from "@/app/[locale]/(home)/pricing/page";
import { generateMetadata as generateBlogPostMetadata } from "@/app/[locale]/blog/[slug]/page";
import { generateMetadata as generateBlogCategoryMetadata } from "@/app/[locale]/blog/categories/[category]/page";
import { generateMetadata as generateBlogIndexMetadata } from "@/app/[locale]/blog/page";
import { generateMetadata as generateChangelogReleaseMetadata } from "@/app/[locale]/changelog/[version]/page";
import { generateMetadata as generateChangelogIndexMetadata } from "@/app/[locale]/changelog/page";
import { generateMetadata as generatePrivacyMetadata } from "@/app/[locale]/legal/privacy/page";
import { generateMetadata as generateRefundsMetadata } from "@/app/[locale]/legal/refunds/page";
import { generateMetadata as generateTermsMetadata } from "@/app/[locale]/legal/terms/page";
import { INTEGRATION_SLUGS } from "@/components/integrations/provider-specs";
import { BLOG_CATEGORIES, allPosts } from "@/lib/blog";
import { hreflangLanguages, ogAlternateLocalesFor, ogLocaleFor } from "@/lib/seo-alternates";
import { absoluteUrl, canonicalPath, siteConfig } from "@/lib/site-config";
import { siteLocales, sitePath } from "@/lib/site-locale";

interface MatrixRoute {
  readonly label: string;
  readonly path: string;
  readonly expectedOgTypes: readonly string[];
  readonly expectTranslatedTitle?: boolean;
  readonly expectTranslatedDescription?: boolean;
  readonly load: (locale: Locale) => Promise<Metadata>;
}

function resolveRenderedTitle(title: Metadata["title"]): string {
  if (typeof title === "string") return `${title} | ${siteConfig.name}`;
  if (title && typeof title === "object") {
    if ("absolute" in title && typeof title.absolute === "string") return title.absolute;
    if ("default" in title && typeof title.default === "string") return title.default;
  }
  return "";
}

function normalizeStringList(value: string | string[] | undefined): string[] {
  if (value === undefined) return [];
  return Array.isArray(value) ? value : [value];
}

function openGraphFields(metadata: Metadata) {
  return metadata.openGraph as
    | {
        type?: string;
        url?: string | URL;
        locale?: string;
        alternateLocale?: string | string[];
        siteName?: string;
        images?: unknown;
      }
    | undefined;
}

function twitterCardOf(metadata: Metadata): string | undefined {
  return (metadata.twitter as { card?: string } | undefined)?.card;
}

const ROUTES: readonly MatrixRoute[] = [
  {
    label: "home",
    path: "/",
    expectedOgTypes: ["website"],
    load: locale => generateHomeMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "download",
    path: "/download",
    expectedOgTypes: ["website"],
    load: locale => generateDownloadMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "pricing",
    path: "/pricing",
    expectedOgTypes: ["website"],
    load: locale => generatePricingMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "abuse",
    path: "/abuse",
    expectedOgTypes: ["website"],
    load: locale => generateAbuseMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "legal/terms",
    path: "/legal/terms",
    expectedOgTypes: ["website"],
    load: locale => generateTermsMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "legal/privacy",
    path: "/legal/privacy",
    expectedOgTypes: ["website"],
    load: locale => generatePrivacyMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "legal/refunds",
    path: "/legal/refunds",
    expectedOgTypes: ["website"],
    load: locale => generateRefundsMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "blog",
    path: "/blog",
    expectedOgTypes: ["website"],
    load: locale => generateBlogIndexMetadata({ params: Promise.resolve({ locale }) }),
  },
  ...BLOG_CATEGORIES.map(category => ({
    label: `blog/categories/${category}`,
    path: `/blog/categories/${category}`,
    expectedOgTypes: ["website"] as const,
    load: (locale: Locale) =>
      generateBlogCategoryMetadata({ params: Promise.resolve({ locale, category }) }),
  })),
  ...allPosts("en").map(post => {
    const slug = post.slug.replace(/^posts\//, "");
    return {
      label: `blog/${slug}`,
      path: post.permalink,
      expectedOgTypes: ["article"] as const,
      load: (locale: Locale) =>
        generateBlogPostMetadata({ params: Promise.resolve({ locale, slug }) }),
    };
  }),
  {
    label: "changelog",
    path: "/changelog",
    expectedOgTypes: ["website"],
    load: locale => generateChangelogIndexMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: `changelog/${mockedRelease.version}`,
    path: `/changelog/${mockedRelease.version}`,
    expectedOgTypes: ["website", "article"],
    // Release headlines and notes preserve the published English GitHub Release record.
    expectTranslatedTitle: false,
    expectTranslatedDescription: false,
    load: locale =>
      generateChangelogReleaseMetadata({
        params: Promise.resolve({ locale, version: mockedRelease.version }),
      }),
  },
  {
    label: "integrations",
    path: "/integrations",
    expectedOgTypes: ["website"],
    load: locale => generateIntegrationsMetadata({ params: Promise.resolve({ locale }) }),
  },
  ...INTEGRATION_SLUGS.map(provider => ({
    label: `integrations/${provider}`,
    path: `/integrations/${provider}`,
    expectedOgTypes: ["website"] as const,
    load: (locale: Locale) =>
      generateIntegrationDetailMetadata({ params: Promise.resolve({ locale, provider }) }),
  })),
  {
    label: "glossary",
    path: "/glossary",
    expectedOgTypes: ["website"],
    load: locale => generateGlossaryMetadata({ params: Promise.resolve({ locale }) }),
  },
  {
    label: "compare",
    path: "/compare",
    expectedOgTypes: ["website"],
    load: locale => generateCompareMetadata({ params: Promise.resolve({ locale }) }),
  },
];

describe("public route metadata matrix (en and pt-BR)", () => {
  it.each(ROUTES)(
    "publishes self-canonical, reciprocal hreflang, OG, and Twitter metadata for $label",
    async route => {
      const byLocale = new Map<Locale, { title: string; description: string; meta: Metadata }>();
      const expectedLanguages = hreflangLanguages(route.path);

      for (const locale of siteLocales) {
        const meta = await route.load(locale);
        const expectedCanonical = sitePath(canonicalPath(route.path), locale);
        const renderedTitle = resolveRenderedTitle(meta.title);
        const description = meta.description ?? "";
        const og = openGraphFields(meta);

        const languages = meta.alternates?.languages as Record<string, unknown> | undefined;

        // Self-referencing canonical and reciprocal hreflang + x-default (never cross-locale).
        expect(meta.alternates?.canonical, `${route.label} (${locale})`).toBe(expectedCanonical);
        expect(languages, `${route.label} (${locale})`).toEqual(expectedLanguages);
        expect(languages?.[locale], `${route.label} (${locale})`).toBe(expectedCanonical);
        expect(languages?.["x-default"], `${route.label} (${locale})`).toBe(
          canonicalPath(route.path)
        );

        // Non-empty title with zero double-brand duplication and search-safe description bounds.
        expect(renderedTitle.length, `${route.label} (${locale}) title`).toBeGreaterThan(10);
        expect(
          (renderedTitle.match(/CompozyOS/g) ?? []).length,
          `${route.label} (${locale}) title: ${renderedTitle}`
        ).toBeLessThanOrEqual(1);
        expect(description.length, `${route.label} (${locale}) desc`).toBeGreaterThanOrEqual(50);
        expect(description.length, `${route.label} (${locale}) desc`).toBeLessThanOrEqual(165);

        // Open Graph and Twitter card completeness.
        expect(route.expectedOgTypes, `${route.label} (${locale}) og:type`).toContain(og?.type);
        expect(og?.url, `${route.label} (${locale}) og:url`).toBe(absoluteUrl(expectedCanonical));
        expect(og?.locale, `${route.label} (${locale}) og:locale`).toBe(ogLocaleFor(locale));
        expect(
          normalizeStringList(og?.alternateLocale),
          `${route.label} (${locale}) og:locale:alternate`
        ).toEqual(ogAlternateLocalesFor(locale));
        expect(og?.siteName, `${route.label} (${locale}) og:site_name`).toBe(siteConfig.name);
        expect(
          Array.isArray(og?.images) && og.images.length > 0,
          `${route.label} (${locale})`
        ).toBe(true);
        expect(twitterCardOf(meta), `${route.label} (${locale}) twitter:card`).toBe(
          "summary_large_image"
        );

        byLocale.set(locale, { title: renderedTitle, description, meta });
      }

      const en = byLocale.get("en");
      const pt = byLocale.get("pt-BR");
      expect(en?.meta.alternates?.canonical).not.toBe(pt?.meta.alternates?.canonical);
      expect(en?.meta.alternates?.languages).toEqual(pt?.meta.alternates?.languages);

      if (route.expectTranslatedTitle !== false) {
        expect(pt?.title, route.label).not.toBe(en?.title);
      }
      if (route.expectTranslatedDescription !== false) {
        expect(pt?.description, route.label).not.toBe(en?.description);
      }
    }
  );
});
