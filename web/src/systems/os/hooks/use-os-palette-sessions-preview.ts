import {
  useSessionSearchPreview,
  type SessionSearchPreviewModel,
  type SessionSearchPreviewTarget,
} from "@/systems/session";

import type { PaletteSearchResult } from "../lib/palette-session-rows";
import type { PaletteViewRow } from "../lib/palette-view-registry";
import type { OsPaletteSessionsViewModel } from "./use-os-palette-sessions-view";

function previewTarget({
  sessionId,
  computerId,
  profile,
  find,
  match,
}: PaletteSearchResult): SessionSearchPreviewTarget {
  return {
    sessionId: match?.sessionId ?? sessionId,
    computerId,
    profile,
    sequence: (match?.find ?? find)?.sequence ?? undefined,
  };
}

export interface OsPaletteSessionsPreview {
  /** The conversation beside the results, with the result that it belongs to. */
  readonly shown: {
    readonly preview: SessionSearchPreviewModel;
    readonly result: PaletteSearchResult;
  } | null;
  /** The preview while the arrow keys can go through its matches. */
  readonly steps: SessionSearchPreviewModel | null;
  /** The rows of the view. The selected one opens at the match that the preview is on. */
  readonly rows: readonly PaletteViewRow[];
}

/** The conversation of the selected row. It comes when the selection rests on the row. */
export function useOsPaletteSessionsPreview(
  { content, openAt, previews, suggestions }: OsPaletteSessionsViewModel,
  selected: string
): OsPaletteSessionsPreview {
  const source = previews.get(selected);
  const preview = useSessionSearchPreview({
    selected,
    targetOf: value => {
      const entry = previews.get(value);
      return entry && previewTarget(entry.result);
    },
    words: source?.words ?? "",
    from: source?.from ?? null,
  });
  const result = preview === null ? undefined : previews.get(preview.value)?.result;
  // The arrows can be on the next row before the preview is.
  const steps = suggestions.length === 0 && preview?.value === selected ? preview : null;
  const open =
    source !== undefined && steps?.status === "ready" ? () => openAt(source, steps) : null;
  return {
    shown: preview === null || result === undefined ? null : { preview, result },
    steps,
    rows:
      open === null
        ? content.rows
        : content.rows.map(row =>
            row.value === selected && row.disabled !== true ? { ...row, onSelect: open } : row
          ),
  };
}
