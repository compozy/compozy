import { sessionMoveMarkerView } from "@compozy/client-core/transcript";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { useSessionMoveComputers } from "../hooks/use-session-move-computers";
import { SessionMoveDivider } from "./session-move-divider";

export interface SessionMoveMarkerProps {
  kind: string;
  summary: string;
}

/**
 * The transcript divider of a move (`_uiux.md` S4): "Session moved · A → B" on both copies, or
 * "Move failed" on the source when the move aborted. Null for any other marker.
 */
export function SessionMoveMarker({ kind, summary }: SessionMoveMarkerProps) {
  const computers = useSessionMoveComputers();
  const computerId = useCurrentComputerId();
  const view = sessionMoveMarkerView(kind, summary);
  if (!view) return null;
  const from = view.from ? computers.named(view.from) : computers.computer(computerId);
  return <SessionMoveDivider from={from} state={view.state} to={computers.named(view.to)} />;
}
