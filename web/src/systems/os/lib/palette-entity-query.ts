import type { CmdPaletteRankSignals } from "./cmd-palette-types";

/** The text bounds of the session search where no project gives its own. */
const SESSION_SEARCH_MIN_LENGTH = 2;
const SESSION_SEARCH_MAX_LENGTH = 256;

function queryLength(query: string): number {
  return query.trim().normalize("NFKD").length;
}

/** Whether the palette reads its entities for a text. A destination also lists them without one. */
export function paletteEntityQueryEnabled(
  destination: boolean,
  query: string,
  signals: CmdPaletteRankSignals | null
): boolean {
  const normalizedLength = queryLength(query);
  return (
    destination ||
    (signals !== null &&
      normalizedLength >= signals.weights.min_entity_query_length &&
      normalizedLength <= signals.weights.max_query_length)
  );
}

/**
 * Whether a text searches the sessions. Rank signals belong to one project, so All projects and User
 * never have them. The search orders its own results and must not wait for the signals.
 */
export function paletteSessionSearchEnabled(
  destination: boolean,
  query: string,
  signals: CmdPaletteRankSignals | null
): boolean {
  if (signals !== null) return paletteEntityQueryEnabled(destination, query, signals);
  const length = queryLength(query);
  return (
    destination || (length >= SESSION_SEARCH_MIN_LENGTH && length <= SESSION_SEARCH_MAX_LENGTH)
  );
}
