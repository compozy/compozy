import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import type { Metadata } from "next";
import { searchDescription } from "./search-description";
import { basePath, siteLocales, sitePath } from "./site-locale";

export const siteConfig = {
  name: "CompozyOS",
  url: "https://compozy.com",
  description:
    "See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you.",
  githubUrl: "https://github.com/compozy",
  repoUrl: "https://github.com/compozy/compozy",
  sameAs: ["https://github.com/compozy", "https://github.com/compozy/compozy"],
  repoBranch: "main",
} as const;

export function docsSourceUrl(relativePath: string, locale: Locale = "en"): string {
  const branch = siteConfig.repoBranch;
  return `${siteConfig.repoUrl}/blob/${branch}/packages/site/content/docs${locale === "en" ? "" : "-pt-BR"}/${relativePath}`;
}

/** The Markdown version of a docs page, for agents and for the copy button. */
export function docsMarkdownPath(slugs: readonly string[], locale: Locale = "en"): string {
  return sitePath(canonicalPath(["/llms.mdx/docs", ...slugs].join("/")), locale);
}

export function absoluteUrl(path = "/") {
  return new URL(path, siteConfig.url).toString();
}

/** Next.js serves a path without the trailing slash when its last segment has a dot, as in v1.2.3. */
const DOTTED_SEGMENT_PATTERN = /\.[^/]+$/;

export function canonicalPath(path = "/") {
  if (!path || path === "/") return "/";
  const normalized = path.startsWith("/") ? path : `/${path}`;
  const trimmed = normalized.replace(/\/+$/, "");
  if (!trimmed) return "/";
  if (DOTTED_SEGMENT_PATTERN.test(trimmed)) return trimmed;
  return `${trimmed}/`;
}

export function pageAlternates(
  path: string,
  locale: Locale,
  options?: { locales?: readonly Locale[] }
): { canonical: string; languages?: Partial<Record<Locale | "x-default", string>> } {
  const canonical = canonicalPath(basePath(path));
  const activeLocales = options?.locales;
  if (activeLocales !== undefined) {
    if (!activeLocales.includes(locale)) {
      return { canonical: sitePath(canonical, locale) };
    }
    const languages: Partial<Record<Locale | "x-default", string>> = {};
    for (const candidate of activeLocales) {
      languages[candidate] = sitePath(canonical, candidate);
    }
    const [fallback] = activeLocales;
    if (activeLocales.includes("en")) {
      languages["x-default"] = canonical;
    } else if (fallback) {
      languages["x-default"] = sitePath(canonical, fallback);
    }
    return {
      canonical: sitePath(canonical, locale),
      languages,
    };
  }
  return {
    canonical: sitePath(canonical, locale),
    languages: { en: canonical, "pt-BR": sitePath(canonical, "pt-BR"), "x-default": canonical },
  };
}

/** The image with the headline of the site. Some link previews do not follow a redirect to it. */
export const SITE_IMAGE_PATH = "/opengraph-image/";

const OG_PAGE_PATTERN =
  /^(?:docs|blog|changelog|marketplace|download|pricing|integrations|glossary|compare|legal|abuse)(?:\/|$)/;

/** Dedicated Open Graph cards cover every public section; the homepage uses the site image. */
function pageImagePath(path: string): string | undefined {
  const trimmed = path.replace(/^\//, "").replace(/\/$/, "");
  return OG_PAGE_PATTERN.test(trimmed) ? `/og/${trimmed}/image.png` : undefined;
}

function imageMimeType(url: string): string {
  const pathname = url.split(/[?#]/, 1)[0]?.toLowerCase() ?? "";
  if (pathname.endsWith(".webp")) return "image/webp";
  if (pathname.endsWith(".jpg") || pathname.endsWith(".jpeg")) return "image/jpeg";
  if (pathname.endsWith(".svg")) return "image/svg+xml";
  if (pathname.endsWith(".avif")) return "image/avif";
  if (pathname.endsWith(".gif")) return "image/gif";
  return "image/png";
}

function ogLocaleTag(locale: Locale): string {
  return locale === "en" ? "en_US" : "pt_BR";
}

export function createPageMetadata({
  title,
  description,
  path,
  image,
  keywords,
  locale = "en",
  type = "website",
  robots,
  locales,
}: {
  locale?: Locale;
  title: string;
  description?: string;
  path: string;
  image?: {
    url: string;
    alt?: string;
    width?: number;
    height?: number;
    type?: string;
  };
  keywords?: readonly string[];
  type?: "website" | "article";
  robots?: Metadata["robots"];
  locales?: readonly Locale[];
}) {
  const alternates = pageAlternates(path, locale, locales !== undefined ? { locales } : undefined);
  const resolvedDescription = searchDescription(description ?? m.site_description({}, { locale }));
  const pageImage = pageImagePath(basePath(path));
  const imageUrl = image?.url ?? sitePath(pageImage ?? SITE_IMAGE_PATH, locale);
  const socialImage = {
    url: imageUrl,
    width: image?.width ?? 1200,
    height: image?.height ?? 630,
    type: image?.type ?? imageMimeType(imageUrl),
    alt:
      image?.alt ??
      (image || pageImage ? `${title} | ${siteConfig.name}` : m.site_og({}, { locale })),
  };
  const cluster = locales ?? siteLocales;
  const otherLocales = cluster.includes(locale)
    ? cluster.filter(candidate => candidate !== locale)
    : [];
  const [singleAlternate] = otherLocales;
  const alternateLocale =
    otherLocales.length === 0
      ? undefined
      : otherLocales.length === 1 && singleAlternate
        ? ogLocaleTag(singleAlternate)
        : otherLocales.map(ogLocaleTag);

  return {
    title,
    description: resolvedDescription,
    keywords: keywords && keywords.length > 0 ? Array.from(keywords) : undefined,
    alternates,
    ...(robots !== undefined ? { robots } : {}),
    openGraph: {
      type,
      title,
      description: resolvedDescription,
      url: absoluteUrl(alternates.canonical),
      locale: ogLocaleTag(locale),
      ...(alternateLocale !== undefined ? { alternateLocale } : {}),
      siteName: siteConfig.name,
      images: [socialImage],
    },
    twitter: {
      card: "summary_large_image" as const,
      title,
      description: resolvedDescription,
      images: [{ url: socialImage.url, alt: socialImage.alt }],
    },
  };
}
