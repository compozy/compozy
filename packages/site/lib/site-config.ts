import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { searchDescription } from "./search-description";
import { basePath, sitePath } from "./site-locale";

export const siteConfig = {
  name: "CompozyOS",
  url: "https://compozy.com",
  description:
    "See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you.",
  githubUrl: "https://github.com/compozy",
  repoUrl: "https://github.com/compozy/compozy",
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
  if (path.endsWith("/")) return path;
  if (DOTTED_SEGMENT_PATTERN.test(path)) return path;
  return `${path}/`;
}

export function pageAlternates(path: string, locale: Locale) {
  const canonical = canonicalPath(basePath(path));
  return {
    canonical: sitePath(canonical, locale),
    languages: { en: canonical, "pt-BR": sitePath(canonical, "pt-BR"), "x-default": canonical },
  };
}

/** The image with the headline of the site. Some link previews do not follow a redirect to it. */
export const SITE_IMAGE_PATH = "/opengraph-image/";

/** A docs page and a blog post have their own image. Every other page uses the site image. */
function pageImagePath(path: string): string | undefined {
  const trimmed = path.replace(/^\//, "").replace(/\/$/, "");
  return /^docs(?:\/|$)|^blog\/[^/]+$/.test(trimmed) ? `/og/${trimmed}/image.png` : undefined;
}

export function createPageMetadata({
  title,
  description,
  path,
  image,
  keywords,
  locale = "en",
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
  };
  keywords?: readonly string[];
}) {
  const alternates = pageAlternates(path, locale);
  const resolvedDescription = searchDescription(description ?? m.site_description({}, { locale }));
  const pageImage = pageImagePath(basePath(path));
  const socialImage = {
    url: image?.url ?? sitePath(pageImage ?? SITE_IMAGE_PATH, locale),
    width: image?.width ?? 1200,
    height: image?.height ?? 630,
    alt:
      image?.alt ??
      (image || pageImage ? `${title} | ${siteConfig.name}` : m.site_og({}, { locale })),
  };

  return {
    title,
    description: resolvedDescription,
    keywords: keywords && keywords.length > 0 ? Array.from(keywords) : undefined,
    alternates,
    openGraph: {
      title,
      description: resolvedDescription,
      url: absoluteUrl(alternates.canonical),
      locale: locale === "en" ? "en_US" : "pt_BR",
      alternateLocale: locale === "en" ? "pt_BR" : "en_US",
      siteName: siteConfig.name,
      images: [socialImage],
    },
    twitter: {
      card: "summary_large_image" as const,
      title,
      description: resolvedDescription,
      images: [socialImage.url],
    },
  };
}
