import { useState } from "react";

import { useSourcesContext } from "./use-sources-context";

export interface SourceSelection {
  hotId: string | null;
  openId: string | null;
  setHot: (id: string | null) => void;
  toggleOpen: (id: string) => void;
}

/** Uses the card-level `SourcesProvider` when present, otherwise node-local hover/open state. */
export function useSourceSelection(): SourceSelection {
  const ctx = useSourcesContext();
  const [localHot, setLocalHot] = useState<string | null>(null);
  const [localOpen, setLocalOpen] = useState<string | null>(null);
  if (ctx) {
    return {
      hotId: ctx.hotId,
      openId: ctx.openId,
      setHot: ctx.setHotId,
      toggleOpen: ctx.toggleOpenId,
    };
  }
  return {
    hotId: localHot,
    openId: localOpen,
    setHot: setLocalHot,
    toggleOpen: id => setLocalOpen(prev => (prev === id ? null : id)),
  };
}
