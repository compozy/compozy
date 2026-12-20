import { baseLocale, isLocale, type Locale } from "@compozy/i18n";
import { notFound } from "next/navigation";

// Keep dynamic fallback for translated reference and plugin pages. Reject unregistered URL prefixes.
export function siteLocale(segment?: string): Locale {
  if (segment === undefined) return baseLocale;
  if (!isLocale(segment)) notFound();
  return segment;
}
