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

export const caseMemory = createStore({
  context: INITIAL,
  on: {
    viewChosen: (context, event: { view: CaseViewId }) => ({ ...context, view: event.view }),
    groupsChosen: (context, event: { groups: GroupsChoice }) => ({
      ...context,
      groups: event.groups,
    }),
    noiseToggled: (context, event: { noise: NoiseType }) => ({
      ...context,
      noise: context.noise.includes(event.noise)
        ? context.noise.filter(item => item !== event.noise)
        : [...context.noise, event.noise],
    }),
    choicesReset: context => ({ ...context, groups: INITIAL.groups, noise: INITIAL.noise }),
    listRead: (context, event: { list: CaseListSearch }) => ({ ...context, list: event.list }),
    forgotten: () => INITIAL,
  },
});
