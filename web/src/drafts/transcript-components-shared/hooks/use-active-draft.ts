import { createContext, useContext } from "react";

export interface DraftContextValue {
  activeBody: string | null;
  activeLabel: string | null;
  setActiveDraft: (body: string, label: string | null) => void;
}

/** The draft variant the operator picked, shared with sibling card actions. */
export const DraftContext = createContext<DraftContextValue | null>(null);

export function useActiveDraft(): DraftContextValue | null {
  return useContext(DraftContext);
}
