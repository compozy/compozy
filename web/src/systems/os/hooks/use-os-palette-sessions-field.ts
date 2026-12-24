import { useState } from "react";

import {
  addSearchChips,
  openSearchFilter,
  replaceSearchDate,
  sessionSearchText,
  takeFinishedFilters,
  type SessionSearchChip,
  type SessionSearchSuggestionOption,
} from "@/systems/session";

import type { PaletteViewSearch } from "../lib/palette-view-stack";

interface FieldState {
  readonly text: string;
  readonly chips: readonly SessionSearchChip[];
  readonly searchAllProjects: boolean;
}

export interface OsPaletteSessionsField extends FieldState {
  /** The chips and the text as one search. */
  readonly query: string;
  /** Takes the text of the field. A filter that is complete becomes a chip. */
  change(text: string): void;
  /** Takes the chips from the filter menu. */
  setChips(chips: readonly SessionSearchChip[]): void;
  /** Puts a value in the place of the filter that the operator types. */
  accept(option: Pick<SessionSearchSuggestionOption, "key" | "value">): void;
  /** Removes the last chip. `false` when there is none. */
  dropChip(): boolean;
}

/** A new search starts in the scope that the palette opened on. */
function settledField(state: FieldState): FieldState {
  return state.text.trim() === "" && state.chips.length === 0
    ? { ...state, searchAllProjects: false }
    : state;
}

/** The words of a search in the Sessions view, and its filters as chips under them. */
export function useOsPaletteSessionsField(search: PaletteViewSearch): OsPaletteSessionsField {
  const [state, setState] = useState<FieldState>(() => {
    const { filters, text } = takeFinishedFilters(search.query, { last: true });
    return {
      text,
      chips: addSearchChips([], filters),
      searchAllProjects: search.searchAllProjects,
    };
  });
  return {
    ...state,
    query: sessionSearchText(state.chips, state.text),
    change: next => {
      const { filters, text } = takeFinishedFilters(next);
      setState(settledField({ ...state, text, chips: addSearchChips(state.chips, filters) }));
    },
    setChips: chips =>
      setState(settledField({ ...state, chips: replaceSearchDate(state.chips, chips) })),
    accept: option => {
      const before = (openSearchFilter(state.text)?.before ?? state.text).trimEnd();
      setState({
        ...state,
        // The caret stays after a space, so the next word does not join the last one.
        text: before === "" ? "" : `${before} `,
        chips: addSearchChips(state.chips, [option]),
      });
    },
    dropChip: () => {
      if (state.chips.length === 0) return false;
      setState(settledField({ ...state, chips: state.chips.slice(0, -1) }));
      return true;
    },
  };
}
