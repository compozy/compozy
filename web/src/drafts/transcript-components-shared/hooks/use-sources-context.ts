import { createContext, useContext } from "react";

import type { SourceItem } from "../types";

export interface SourcesContextValue {
  items: readonly SourceItem[];
  hotId: string | null;
  openId: string | null;
  setHotId: (id: string | null) => void;
  toggleOpenId: (id: string) => void;
  indexOfNumber: (num: number) => SourceItem | null;
}

/** Card-level citation state shared by `markdown` markers and the `sources` chips. */
export const SourcesContext = createContext<SourcesContextValue | null>(null);

export function useSourcesContext(): SourcesContextValue | null {
  return useContext(SourcesContext);
}
