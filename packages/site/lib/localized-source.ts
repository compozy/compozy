import type { Locale } from "@compozy/i18n";
import { normalizeDocsUrl } from "./docs-navigation";
import { basePath } from "./site-locale";
import { docsSource, portugueseSource } from "./source";

function docSlugsFromPath(url: string): string[] | null {
  const normalized = normalizeDocsUrl(basePath(url));
  if (normalized === "/docs") return [];
  if (!normalized.startsWith("/docs/")) return null;
  return normalized.slice("/docs/".length).split("/").filter(Boolean);
}

// Both trees keep the same logical URLs. Apply the locale only at the public URL boundary.
export function docsFor(locale: Locale) {
  return locale === "pt-BR" ? portugueseSource : docsSource;
}

/** Logical `/docs/...` paths registered for `locale` (without locale prefix or trailing slash). */
export function docPathsFor(locale: Locale): string[] {
  return docsFor(locale)
    .getPages()
    .map(page => normalizeDocsUrl(page.url));
}

/** Checks whether a logical or locale-prefixed `/docs/...` path exists in `locale`. */
export function hasDocPath(url: string, locale: Locale): boolean {
  const slugs = docSlugsFromPath(url);
  if (slugs === null) return false;
  return Boolean(docsFor(locale).getPage(slugs));
}
