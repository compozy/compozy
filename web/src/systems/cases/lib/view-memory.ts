/**
 * What the window remembers about the case screens while it stays open. Nothing is saved: a new
 * window starts at Path (`_uiux.md` S10).
 */
import { createStore } from "@xstate/store";

import type { CaseListSearch, CaseViewId } from "./case-search";

export type GroupsChoice = "collapsed" | "expanded";
export type NoiseType = "repeated_signals" | "messages";
export const NOISE_TYPES: readonly NoiseType[] = ["repeated_signals", "messages"];

interface CaseMemory {
  view: CaseViewId;
  groups: GroupsChoice;
  noise: readonly NoiseType[];
  /** The query that the list had, for the way back from a case. */
  list: CaseListSearch;
}

const INITIAL: CaseMemory = {
  view: "path",
  groups: "collapsed",
  noise: ["repeated_signals"],
  list: {},
};

export const isDefaultChoice = ({ groups, noise }: Pick<CaseMemory, "groups" | "noise">) =>
  groups === INITIAL.groups && noise.length === 1 && noise[0] === "repeated_signals";

/** Where the reader was on one case of one window, for the way back from a session (US-009 AC-3). */
export interface CasePlace {
  groups?: readonly string[];
  selected?: string | null;
  scroll?: number;
}

interface CaseWindows {
  /** By window id. An id is never used again, so a new window has no entry. */
  windows: Readonly<Record<string, CaseMemory>>;
  /** By `placeKey`. Nothing renders from it, so it is read once, when a case mounts. */
  places: Readonly<Record<string, CasePlace>>;
}

export const placeKey = (window: string, caseId: string) => `${window}/${caseId}`;

export const memoryOf = ({ windows }: CaseWindows, window: string): CaseMemory =>
  windows[window] ?? INITIAL;

function remember(context: CaseWindows, window: string, next: Partial<CaseMemory>): CaseWindows {
  return {
    ...context,
    windows: { ...context.windows, [window]: { ...memoryOf(context, window), ...next } },
  };
}

function keep(context: CaseWindows, place: string, next: CasePlace): CaseWindows {
  return {
    ...context,
    places: { ...context.places, [place]: { ...context.places[place], ...next } },
  };
}

const NO_WINDOWS: CaseWindows = { windows: {}, places: {} };

export const placeOf = (place: string): CasePlace =>
  caseMemory.getSnapshot().context.places[place] ?? {};

export const caseMemory = createStore({
  context: NO_WINDOWS,
  on: {
    viewChosen: (context, event: { window: string; view: CaseViewId }) =>
      remember(context, event.window, { view: event.view }),
    groupsChosen: (context, event: { window: string; groups: GroupsChoice }) =>
      remember(context, event.window, { groups: event.groups }),
    noiseToggled: (context, event: { window: string; noise: NoiseType }) => {
      const { noise } = memoryOf(context, event.window);
      return remember(context, event.window, {
        noise: noise.includes(event.noise)
          ? noise.filter(item => item !== event.noise)
          : [...noise, event.noise],
      });
    },
    choicesReset: (context, event: { window: string }) =>
      remember(context, event.window, { groups: INITIAL.groups, noise: INITIAL.noise }),
    listRead: (context, event: { window: string; list: CaseListSearch }) =>
      remember(context, event.window, { list: event.list }),
    groupsKept: (
      context,
      event: { place: string; groups: readonly string[]; selected: string | null }
    ) => keep(context, event.place, { groups: event.groups, selected: event.selected }),
    scrollKept: (context, event: { place: string; scroll: number }) =>
      keep(context, event.place, { scroll: event.scroll }),
  },
});
