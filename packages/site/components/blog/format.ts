import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
export function categoryLabel(slug: string, locale: Locale = "en"): string {
  if (slug === "engineering") return m.site_meta_engineering({}, { locale });
  return slug.charAt(0).toUpperCase() + slug.slice(1);
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB"];
  let value = bytes / 1024;
  let unitIndex = 0;
  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024;
    unitIndex += 1;
  }
  return `${value >= 10 ? value.toFixed(0) : value.toFixed(1)} ${units[unitIndex]}`;
}
