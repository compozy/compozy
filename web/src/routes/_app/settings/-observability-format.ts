import { getLocale } from "@compozy/i18n";
const GB = 1024 * 1024 * 1024;
const MB = 1024 * 1024;

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes >= GB)
    return `${(bytes / GB).toLocaleString(getLocale(), { useGrouping: false, minimumFractionDigits: 1, maximumFractionDigits: 1 })} GB`;
  if (bytes >= MB)
    return `${(bytes / MB).toLocaleString(getLocale(), { useGrouping: false, minimumFractionDigits: 0, maximumFractionDigits: 0 })} MB`;
  if (bytes >= 1024)
    return `${(bytes / 1024).toLocaleString(getLocale(), { useGrouping: false, minimumFractionDigits: 0, maximumFractionDigits: 0 })} KB`;
  return `${bytes} B`;
}
