export interface TerminalJournalClockOptions {
  /** The zone of the reader. The caller reads it one time for all its rows. */
  timeZone: string;
  /** The rail needs seconds; the row scans at minute resolution. */
  seconds?: boolean;
}

const clockFormatters = new Map<string, Intl.DateTimeFormat>();

function clockFormatter(timeZone: string): Intl.DateTimeFormat {
  const cached = clockFormatters.get(timeZone);
  if (cached) return cached;
  const formatter = new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
    timeZone,
  });
  clockFormatters.set(timeZone, formatter);
  return formatter;
}

/**
 * Operational wall-clock for journal rows and the record rail, in the zone of the reader.
 *
 * Fixed 24-hour in every language, because these are values compared down a
 * column — an AM/PM suffix or a locale-dependent pad would break the tabular
 * alignment the scan depends on.
 */
export function formatTerminalJournalClock(
  iso: string,
  { timeZone, seconds = false }: TerminalJournalClockOptions
): string {
  const parsed = new Date(iso);
  if (Number.isNaN(parsed.getTime())) return iso;
  const clock = clockFormatter(timeZone).format(parsed);
  return seconds ? clock : clock.slice(0, "00:00".length);
}
