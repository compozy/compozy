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

interface CaseWindows {
  /** By window id. An id is never used again, so a new window has no entry. */
  windows: Readonly<Record<string, CaseMemory>>;
}

export const memoryOf = ({ windows }: CaseWindows, window: string): CaseMemory =>
  windows[window] ?? INITIAL;

function remember(context: CaseWindows, window: string, next: Partial<CaseMemory>): CaseWindows {
  return {
    windows: { ...context.windows, [window]: { ...memoryOf(context, window), ...next } },
  };
}

const NO_WINDOWS: CaseWindows = { windows: {} };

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
  },
});
