/** What waits for the operator, in the order of the program (R4). */
import type { ReactNode } from "react";

import type { PendingNeeds } from "./state-sentence";
import type { TeamAttention } from "./types";

/** One item that only the operator can settle, ready to draw. */
export interface NeedEntry {
  count?: number;
  id: string;
  kind: "question" | "approval" | "stopped" | "other";
  title: string;
  member?: string;
  /** When it started to wait, as epoch ms. */
  since?: number;
  content: ReactNode;
  /** The content writes the title itself, as the question and approval controls of a session do. */
  ownTitle?: boolean;
}

/** The facts of the list that the state sentence needs. */
export function pendingNeeds(entries: readonly NeedEntry[]): PendingNeeds {
  const [first] = entries;
  return {
    count: entries.reduce((sum, entry) => sum + (entry.count ?? 1), 0),
    only: first && entries.length === 1 ? { kind: first.kind, member: first.member } : undefined,
  };
}

export function attentionKind(item: TeamAttention): NeedEntry["kind"] {
  if (item.code === "question") return "question";
  return item.code === "member_stopped" ? "stopped" : "other";
}
