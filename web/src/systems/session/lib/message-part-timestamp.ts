/** When the newest part of one message was written. Null while no part has a time. */
export function latestPartTimestampMs(content: unknown): number | null {
  if (!Array.isArray(content)) return null;
  let latest: number | null = null;
  for (const part of content) {
    if (typeof part !== "object" || part === null) continue;
    const record = part as Record<string, unknown>;
    const own = typeof record.timestamp === "string" ? record.timestamp : undefined;
    const nested =
      typeof record.data === "object" &&
      record.data !== null &&
      typeof (record.data as Record<string, unknown>).timestamp === "string"
        ? ((record.data as Record<string, unknown>).timestamp as string)
        : undefined;
    const raw = own ?? nested;
    if (!raw) continue;
    const parsed = Date.parse(raw);
    if (!Number.isNaN(parsed) && (latest === null || parsed > latest)) {
      latest = parsed;
    }
  }
  return latest;
}
