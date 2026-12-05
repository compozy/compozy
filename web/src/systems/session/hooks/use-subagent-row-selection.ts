import type { MouseEvent } from "react";

import { sessionSelectionGesture } from "../lib/session-selection-gesture";
import type { SessionRowSelection } from "./use-session-selection";

/** A delegated row's place in the rail's bulk selection. */
export interface SubagentRowSelection {
  /** The row's selection key (`subagentSelectionKey`). */
  key: string;
  selection: SessionRowSelection;
}

/** The row's bulk-selection state and gestures; inert without a selection. */
export function useSubagentRowSelection(bulk: SubagentRowSelection | undefined) {
  const selection = bulk?.selection;
  const key = bulk?.key ?? "";
  const checked = selection?.selectedIds.has(key) ?? false;
  const selecting = selection?.mode ?? false;
  const multi = checked && (selection?.verbs?.count ?? 0) > 1;
  return {
    checked,
    selecting,
    /** The selection's verbs replace the row's own menu inside a multi-selection. */
    selectionVerbs: multi ? selection?.verbs : undefined,
    /** Finder's retarget: a context click outside the selection selects that row alone. */
    retarget: selecting && !checked ? () => selection?.selectOnly(key) : undefined,
    /** The row's click: a selection gesture first, else `onOpen`; absent when neither applies. */
    activate: (onOpen?: OpenRow): OpenRow | undefined => {
      if (!selection) return onOpen;
      return event => {
        const gesture = sessionSelectionGesture(event, selection.mode);
        if (gesture === "range") selection.toggleRange(key);
        else if (gesture === "toggle") selection.toggle(key);
        else onOpen?.(event);
      };
    },
  };
}

export type OpenRow = (event: MouseEvent<HTMLButtonElement>) => void;
