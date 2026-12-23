import { createStoreLogic } from "@xstate/store";

import { terminalLauncherSearching } from "../lib/terminal-launcher-model";
import type { TerminalLauncherPlaces } from "../lib/terminal-launcher-terminals";

interface TerminalLauncherContext {
  /** The row the operator moved to; `null` follows the launcher's default row. */
  chosen: string | null;
  query: string;
  /** Projects the operator unfolded while browsing. */
  unfolded: ReadonlySet<string>;
  /** Projects whose search unfolding the operator flipped; cleared as the search changes. */
  searchFlips: ReadonlySet<string>;
  /** The idle terminals show their rows. */
  idleOpen: boolean;
  /** The places the pointer found when it entered the list; `null` while it is elsewhere. */
  held: TerminalLauncherPlaces | null;
}

type TerminalLauncherEvents = {
  /** A row became selected; the default row keeps following a default that settles later. */
  rowSelected: { value: string; defaultValue: string | undefined };
  searched: { query: string };
  /** The project's fold flipped, against browsing or the current search. */
  projectFolded: { project: string };
  idleFolded: {};
  pointerEntered: { places: TerminalLauncherPlaces };
  pointerLeft: {};
};

const flip = (set: ReadonlySet<string>, value: string) => {
  const next = new Set(set);
  if (!next.delete(value)) next.add(value);
  return next;
};

/** The terminal launcher's interaction state: search, selected row, folds, and held places. */
export const terminalLauncherLogic = createStoreLogic<
  TerminalLauncherContext,
  TerminalLauncherEvents
>({
  context: {
    chosen: null,
    query: "",
    unfolded: new Set<string>(),
    searchFlips: new Set<string>(),
    idleOpen: false,
    held: null,
  },
  on: {
    rowSelected: (context, event) => ({
      ...context,
      // An operator who moved and came back chose the row: it no longer follows the default.
      chosen: context.chosen === null && event.value === event.defaultValue ? null : event.value,
    }),
    searched: (context, event) => ({
      ...context,
      query: event.query,
      searchFlips: new Set<string>(),
    }),
    projectFolded: (context, event) =>
      terminalLauncherSearching(context.query)
        ? { ...context, searchFlips: flip(context.searchFlips, event.project) }
        : { ...context, unfolded: flip(context.unfolded, event.project) },
    idleFolded: context => ({ ...context, idleOpen: !context.idleOpen }),
    pointerEntered: (context, event) => ({ ...context, held: event.places }),
    pointerLeft: context => ({ ...context, held: null }),
  },
});
