import type { SessionPayload } from "@/systems/session/types";
import { useState } from "react";

// Deep import: the session barrel reaches this system through the window.
import { useSessionDetails } from "@/systems/session/hooks/use-sessions";

import {
  panelAttentionAsks,
  uniqueSessionIds,
  type PanelAttentionAsk,
} from "../lib/panel-attention";
import { panelBoundSession } from "../lib/panel-bound-session";
import { usePanelBlockHost } from "./use-panel-block-host";

export interface UseTeamAsksResult {
  credentials?: readonly SessionPayload[];
  /** Approvals first, then questions. Each kind has its oldest request first (R4). */
  asks: readonly PanelAttentionAsk[];
  /** Sessions that this panel cannot read. */
  unavailable: number;
  loading: boolean;
  /** An answer that was sent here leaves the list before the session read has it. */
  markResolved: (id: string) => void;
}

/** The open approvals and questions of the sessions that the program names. */
export function useTeamAsks(sessionIds: readonly string[]): UseTeamAsksResult {
  const { workspaceId } = usePanelBlockHost();
  const ids = uniqueSessionIds(sessionIds);
  const reads = useSessionDetails(ids);
  const sessions = reads.map((read, index) => panelBoundSession(read, workspaceId, ids[index]));
  const [resolved, setResolved] = useState<ReadonlySet<string>>(() => new Set());
  const outstanding = sessions.filter(
    bound => bound.kind === "live" && !bound.session.attention_acknowledged
  );
  const credentials = outstanding.flatMap(bound =>
    bound.kind === "live" && bound.session.pending_credential_count ? [bound.session] : []
  );
  const asks = panelAttentionAsks(outstanding, resolved);
  const approvals = asks.filter(entry => entry.ask.kind === "permission");
  const questions = asks.filter(entry => entry.ask.kind !== "permission");
  return {
    credentials,
    asks: [...approvals, ...questions],
    unavailable: sessions.filter(session => session.kind === "unavailable").length,
    loading: sessions.some(session => session.kind === "loading"),
    markResolved: id => setResolved(previous => new Set(previous).add(id)),
  };
}
