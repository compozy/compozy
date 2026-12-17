import { withSessionOccurrence } from "./session-row-ref";

/**
 * The section key of one board section (a Status swimlane or a label column) when the group is
 * Multiple, else `null`. A Single group keeps the canonical row keys.
 */
export function boardOccurrenceSectionKey(
  multiple: boolean,
  kind: "lane" | "column",
  bandComputerId: string | undefined,
  bucketKey: string
): string | null {
  return multiple ? `${kind}:${bandComputerId ?? "all"}:${bucketKey}` : null;
}

/**
 * Stamps one section key on every card of a section. Selection, React keys and drawer stepping
 * then tell the copies of a root apart. Metadata and verbs still use the real computer and id.
 */
export function withBoardSectionOccurrence<T extends { id: string }>(
  sessions: readonly T[],
  sectionKey: string | null
): T[] {
  if (sectionKey === null) return [...sessions];
  return sessions.map(session => withSessionOccurrence(session, sectionKey));
}
