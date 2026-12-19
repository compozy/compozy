export interface JournalRange {
  preset?: string;
  since?: string;
  until?: string;
}

export function journalPreset(label: string, now = new Date()): JournalRange {
  const start = new Date(now);
  if (label === "Last hour") start.setTime(now.getTime() - 3600000);
  else {
    start.setHours(0, 0, 0, 0);
    if (label === "Last 7 days") start.setDate(start.getDate() - 6);
    if (label === "Yesterday") {
      const until = new Date(start.getTime() - 1).toISOString();
      start.setDate(start.getDate() - 1);
      return { preset: label, since: start.toISOString(), until };
    }
  }
  return { preset: label, since: start.toISOString(), until: undefined };
}
export function rangeLabel(range: JournalRange) {
  if (range.preset) return range.preset;
  if (!range.since && !range.until) return "Time";
  const format = (date: string) =>
    new Date(date).toLocaleString(undefined, {
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
    });
  return [
    range.since ? format(range.since) : "Start",
    range.until ? format(range.until) : "Now",
  ].join(" – ");
}
