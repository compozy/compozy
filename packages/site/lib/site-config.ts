import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { basePath, sitePath } from "./site-locale";

export const siteConfig = {
  name: "CompozyOS",
  url: "https://compozy.com",
  description:
    "The autonomous control plane for your agents. See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you.",
  githubUrl: "https://github.com/compozy",
  repoUrl: "https://github.com/compozy/compozy",
  repoBranch: "main",
} as const;

export function docsSourceUrl(relativePath: string, locale: Locale = "en"): string {
  const branch = siteConfig.repoBranch;
  return `${siteConfig.repoUrl}/blob/${branch}/packages/site/content/docs${locale === "en" ? "" : "-pt-BR"}/${relativePath}`;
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

function resolveOGImagePath(path: string): string {
  if (!path || path === "/") return "/opengraph-image";
  const trimmed = path.replace(/^\//, "").replace(/\/$/, "");
  if (!trimmed) return "/opengraph-image";
  const [head] = trimmed.split("/");
  if (head === "docs" || (head === "blog" && /^blog\/[^/]+$/.test(trimmed))) {
    return `/og/${trimmed}/image.png`;
  }
  return "/opengraph-image";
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
  const resolvedDescription = description ?? m.site_description({}, { locale });
  const socialImage = {
    url: image?.url ?? sitePath(resolveOGImagePath(basePath(path)), locale),
    width: image?.width ?? 1200,
    height: image?.height ?? 630,
    alt: image?.alt ?? `${title} | ${siteConfig.name}`,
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
