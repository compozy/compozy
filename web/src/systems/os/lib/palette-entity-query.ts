import type { CmdPaletteRankSignals } from "./cmd-palette-types";

/** Whether the palette reads its entities for a text. A destination also lists them without one. */
export function paletteEntityQueryEnabled(
  destination: boolean,
  query: string,
  signals: CmdPaletteRankSignals | null
): boolean {
  const normalizedLength = query.trim().normalize("NFKD").length;
  return (
    destination ||
    (signals !== null &&
      normalizedLength >= signals.weights.min_entity_query_length &&
      normalizedLength <= signals.weights.max_query_length)
  );
}
