import { getLocale } from "@compozy/i18n";
/** Compact context counts shared by the composer, inspector, and turn history. */
export function formatContextTokens(value: number): string {
  if (value >= 1_000_000)
    return `${Number((value / 1_000_000).toFixed(1)).toLocaleString(getLocale(), { useGrouping: false })}M`;
  if (value >= 1_000)
    return `${Number((value / 1_000).toFixed(1)).toLocaleString(getLocale(), { useGrouping: false })}K`;
  return value.toLocaleString(getLocale());
}

export function formatContextPercent(ratio: number): string {
  const percent = ratio * 100;
  return `${percent < 10 ? Number(percent.toFixed(1)).toLocaleString(getLocale(), { useGrouping: false }) : Math.round(percent)}%`;
}

export function formatContextBytes(bytes: number): string {
  if (bytes >= 1_048_576)
    return `${Number((bytes / 1_048_576).toFixed(1)).toLocaleString(getLocale(), { useGrouping: false })} MiB`;
  if (bytes >= 1_024)
    return `${Number((bytes / 1_024).toFixed(1)).toLocaleString(getLocale(), { useGrouping: false })} KiB`;
  return `${bytes.toLocaleString(getLocale())} B`;
}

/** Only strip the conventional turn prefix; opaque ids keep their identity. */
export function formatContextTurn(id: string): string {
  return id.replace(/^turn[-_]/, "");
}
