import { getLocale, type Locale } from "@compozy/i18n";
import { paletteStatusLabel } from "../lib/palette-status-label";
import * as m from "@compozy/i18n/messages/shell_commands";
import type { PaletteDomainChip } from "../components/os-palette-domain-chips";
import type { OsPaletteDomainRow } from "./use-os-palette-domain-search";

export function domainFilter(row: OsPaletteDomainRow): string {
  const status = row.status?.trim().toLowerCase();
  if (!status) return "all";
  if (["draft", "pending", "ready"].includes(status)) return "queued";
  if (status === "in_progress") return "running";
  if (["blocked", "needs_attention"].includes(status)) return "needs-approval";
  if (status === "completed") return "done";
  return status;
}

export function filterLabel(filter: string, locale: Locale): string {
  return paletteStatusLabel(filter, locale).replaceAll("-", " ");
}

export function domainChips(
  _title: string,
  rows: readonly OsPaletteDomainRow[],
  locale = getLocale()
): readonly PaletteDomainChip[] {
  const counts = new Map<string, number>();
  for (const row of rows) {
    const id = domainFilter(row);
    if (id !== "all") counts.set(id, (counts.get(id) ?? 0) + 1);
  }
  const ordered = [...counts.keys()].sort();
  const chips: PaletteDomainChip[] = [
    { id: "all", label: m.shell_commands_all({}, { locale }), count: rows.length },
  ];
  for (const id of ordered) {
    chips.push({ id, label: filterLabel(id, locale), count: counts.get(id) ?? 0 });
  }
  return chips;
}

export function domainEmptyMessage(
  title: string,
  query: string,
  filter: string,
  loading: boolean,
  error: string | null,
  locale: Locale = getLocale()
): string {
  if (loading)
    return m.shell_commands_loading({ title: title.toLocaleLowerCase(locale) }, { locale });
  if (error) return error;
  if (query.trim() !== "")
    return m.shell_commands_no_match(
      { title: title.toLocaleLowerCase(locale), query: query.trim() },
      { locale }
    );
  if (filter !== "all")
    return m.shell_commands_no_are(
      {
        title: title.toLocaleLowerCase(locale),
        filterLabel: filterLabel(filter, locale).toLocaleLowerCase(locale),
      },
      { locale }
    );
  return m.shell_commands_no_yet({ title: title.toLocaleLowerCase(locale) }, { locale });
}
