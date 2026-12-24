import { useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { useRovingRows } from "../../hooks/use-roving-rows";
import { involves, ladderColumns } from "../talk-ladder-model";
import { inOrder } from "../talk-model";
import type { TalkMessage, TalkParticipant } from "../talk-types";

/** Width before the first measurement, so the first render has the drawing. */
const FALLBACK_WIDTH = 600;

export interface UseTalkLadderOptions {
  participants: readonly TalkParticipant[];
  messages: readonly TalkMessage[];
}

/** Filter, columns and row focus of the ladder. */
export function useTalkLadder({ participants, messages }: UseTalkLadderOptions) {
  const [only, setOnly] = useState<string | null>(null);
  const [measureRef, { width }] = useMeasure<HTMLElement>();
  const shown = only !== null && messages.some(message => involves(message, only)) ? only : null;
  const ordered = inOrder(messages);
  const rows = shown === null ? ordered : ordered.filter(message => involves(message, shown));
  const roving = useRovingRows<HTMLButtonElement>({ count: rows.length });
  return {
    measureRef,
    columns: ladderColumns(participants, messages, width || FALLBACK_WIDTH),
    rows,
    only: shown,
    toggleOnly: (id: string) => setOnly(prev => (prev === id ? null : id)),
    showAll: () => setOnly(null),
    roving,
  };
}
