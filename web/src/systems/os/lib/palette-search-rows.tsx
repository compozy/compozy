import type { Locale } from "@compozy/i18n";

import { SessionSearchResultRow } from "@/systems/session";

import type { PaletteSessionFilterId } from "./palette-session-filters";
import { paletteSessionRowKind, paletteSessionRowValue } from "./palette-session-row-value";
import type { PaletteSearchResult, ProjectPaletteSessionsOptions } from "./palette-session-rows";
import type { PaletteViewRow } from "./palette-view-registry";

/** What the lists of the Sessions view share, with a text and without one. */
export interface PaletteSessionsRows {
  filterId: PaletteSessionFilterId;
  locale: Locale;
  openResult: (result: PaletteSearchResult) => void;
  projection: ProjectPaletteSessionsOptions;
  scopeKey: string;
  setFilterId: (filterId: PaletteSessionFilterId) => void;
  /** The field has a newer text than the rows. */
  waiting: boolean;
}

/** One group of sessions. Rows of an earlier answer stay on screen, and nothing opens from them. */
export function paletteSearchRows(
  results: readonly PaletteSearchResult[],
  {
    busy,
    group,
    openResult,
  }: {
    busy: boolean;
    group: string;
    openResult: (result: PaletteSearchResult) => void;
  }
): PaletteViewRow[] {
  return results.map(result => ({
    value: paletteSessionRowValue(result),
    testId: `os-palette-${paletteSessionRowKind(result)}-view-${result.sessionId}`,
    group,
    disabled: busy,
    node: <SessionSearchResultRow result={result.view} size="view" />,
    onSelect: () => {
      if (!busy) openResult(result);
    },
  }));
}
