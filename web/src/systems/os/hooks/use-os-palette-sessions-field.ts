import { useSelector, useStore } from "@xstate/store-react";

import {
  sessionSearchText,
  type SessionSearchChip,
  type SessionSearchSuggestionOption,
} from "@/systems/session";

import type { PaletteViewSearch } from "../lib/palette-view-stack";
import {
  osPaletteSessionsFieldLogic,
  type OsPaletteSessionsFieldState,
} from "../stores/os-palette-sessions-field-store";

export interface OsPaletteSessionsField extends OsPaletteSessionsFieldState {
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

/** The words of a search in the Sessions view, and its filters as chips under them. */
export function useOsPaletteSessionsField(search: PaletteViewSearch): OsPaletteSessionsField {
  const store = useStore(osPaletteSessionsFieldLogic, search);
  const state = useSelector(store, snapshot => snapshot.context);
  return {
    ...state,
    query: sessionSearchText(state.chips, state.text),
    change: text => store.trigger.textChanged({ text }),
    setChips: chips => store.trigger.chipsChanged({ chips }),
    accept: option => store.trigger.suggestionAccepted({ option }),
    dropChip: () => {
      if (state.chips.length === 0) return false;
      store.trigger.lastChipDropped();
      return true;
    },
  };
}
