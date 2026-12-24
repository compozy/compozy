import { createStoreLogic } from "@xstate/store";

import {
  addSearchChips,
  openSearchFilter,
  replaceSearchDate,
  takeFinishedFilters,
  type SessionSearchChip,
  type SessionSearchSuggestionOption,
} from "@/systems/session";

import type { PaletteViewSearch } from "../lib/palette-view-stack";

export interface OsPaletteSessionsFieldState {
  readonly text: string;
  readonly chips: readonly SessionSearchChip[];
  readonly searchAllProjects: boolean;
}

type OsPaletteSessionsFieldEvents = {
  /** The operator edits the text. A filter that is complete becomes a chip. */
  textChanged: { text: string };
  /** The filter menu gives the chips. */
  chipsChanged: { chips: readonly SessionSearchChip[] };
  /** A value takes the place of the filter that the operator types. */
  suggestionAccepted: { option: Pick<SessionSearchSuggestionOption, "key" | "value"> };
  lastChipDropped: Record<never, never>;
};

/** A new search starts in the scope that the palette opened on. */
function settledField(state: OsPaletteSessionsFieldState): OsPaletteSessionsFieldState {
  return state.text.trim() === "" && state.chips.length === 0
    ? { ...state, searchAllProjects: false }
    : state;
}

/** The words, the filter chips and the scope of one Sessions view of the palette. */
export const osPaletteSessionsFieldLogic = createStoreLogic<
  OsPaletteSessionsFieldState,
  OsPaletteSessionsFieldEvents,
  never,
  PaletteViewSearch
>({
  context: search => {
    const { filters, text } = takeFinishedFilters(search.query, { last: true });
    return {
      text,
      chips: addSearchChips([], filters),
      searchAllProjects: search.searchAllProjects,
    };
  },
  on: {
    textChanged: (context, event) => {
      const { filters, text } = takeFinishedFilters(event.text);
      return settledField({ ...context, text, chips: addSearchChips(context.chips, filters) });
    },
    chipsChanged: (context, event) =>
      settledField({ ...context, chips: replaceSearchDate(context.chips, event.chips) }),
    suggestionAccepted: (context, event) => {
      const before = (openSearchFilter(context.text)?.before ?? context.text).trimEnd();
      return {
        ...context,
        // The caret stays after a space, so the next word does not join the last one.
        text: before === "" ? "" : `${before} `,
        chips: addSearchChips(context.chips, [event.option]),
      };
    },
    lastChipDropped: context =>
      context.chips.length === 0
        ? undefined
        : settledField({ ...context, chips: context.chips.slice(0, -1) }),
  },
});
