/**
 * Session stream cursor and resume. The daemon sends the transcript sequence as the SSE event ID.
 * A client resumes from the sequence it applied, not from the last one it received: a frame that
 * did not apply must come again (US-013.AC-2, US-013.EC-1).
 */

/** Reads an SSE event ID as a transcript sequence. A blank or non-numeric ID gives null. */
export function numberFromEventID(value: unknown): number | null {
  if (typeof value !== "string") {
    return null;
  }
  const trimmed = value.trim();
  if (trimmed.length === 0) {
    return null;
  }
  const parsed = Number.parseInt(trimmed, 10);
  return Number.isFinite(parsed) ? parsed : null;
}

/** Parses an SSE event `data` string as JSON. Blank or unreadable data gives null. */
export function parseStreamPayload<T>(data: unknown): T | null {
  if (typeof data !== "string" || data.trim().length === 0) {
    return null;
  }
  try {
    return JSON.parse(data) as T;
  } catch {
    return null;
  }
}

/** Where a transcript stream resumes: the last applied sequence and the history it belongs to. */
export interface SessionStreamCursor {
  afterSequence?: number;
  epoch?: number;
  generation?: number;
  limit?: number;
}

/**
 * The query of the session stream route. `epoch` and `generation` must travel with the sequence:
 * the daemon answers a cursor without them with a reset snapshot instead of the missed entries.
 */
export function sessionStreamQuery(cursor: SessionStreamCursor = {}): Record<string, string> {
  const query: Record<string, string> = { frames: "transcript" };
  if (cursor.afterSequence !== undefined && cursor.afterSequence > 0) {
    query.after_sequence = String(cursor.afterSequence);
  }
  if (cursor.epoch !== undefined) query.epoch = String(cursor.epoch);
  if (cursor.generation !== undefined) query.generation = String(cursor.generation);
  if (cursor.limit !== undefined) query.limit = String(cursor.limit);
  return query;
}
