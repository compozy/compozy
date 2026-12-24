/** Which event row is open. The selected attempt is shared with the other views, so it wins. */
import { useState } from "react";

import type { CaseEvent } from "../types";
import type { CaseViewModel } from "./use-case-view";

export function useEventSelection(model: CaseViewModel, events: readonly CaseEvent[]) {
  const { selectedId } = model;
  const [picked, setPicked] = useState<string | null>(null);
  const own = selectedId ? events.filter(event => event.attempt_id === selectedId) : [];
  const openId = (own.find(event => event.id === picked) ?? own[0])?.id;
  return {
    openId,
    toggle: (event: CaseEvent) => {
      const closing = openId === event.id;
      setPicked(closing ? null : event.id);
      model.select(closing ? null : (event.attempt_id ?? null));
    },
    close: () => model.select(null),
  };
}

export type EventSelection = ReturnType<typeof useEventSelection>;
