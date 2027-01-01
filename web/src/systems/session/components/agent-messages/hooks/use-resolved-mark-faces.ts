// Resolves the up-to-6 visible session faces for one agent message mark through `useSessionLabel`.

import type { AgentMessageMarkFaceSummary } from "@compozy/client-core/transcript";

import { useSessionLabel } from "../../session-messages/use-session-label";
import type { AgentMessageMarkFaceItem } from "../agent-message-mark-summary";

const EMPTY_LABEL_INPUT = {
  sessionId: "",
  workspaceId: "",
  currentWorkspaceId: "",
  agentName: null,
  titleAtSend: null,
  address: null,
} as const;

function useMarkFaceSlot(
  face: AgentMessageMarkFaceSummary | undefined,
  currentWorkspaceId: string
): AgentMessageMarkFaceItem | null {
  const party = useSessionLabel(
    face
      ? {
          sessionId: face.peer.sessionId,
          workspaceId: face.peer.workspaceId,
          currentWorkspaceId,
          agentName: face.peer.agentName,
          titleAtSend: face.peer.titleAtSend,
          address: face.peer,
        }
      : EMPTY_LABEL_INPUT
  );
  if (!face) return null;
  return {
    key: face.peerKey,
    party,
    count: face.count,
    firstItemKey: face.firstItemKey,
  };
}

/** Resolves up to six visible peer faces via fixed hook slots without issuing reads for empty slots. */
export function useResolvedMarkFaces(
  faces: readonly AgentMessageMarkFaceSummary[],
  currentWorkspaceId: string
): readonly AgentMessageMarkFaceItem[] {
  const slot0 = useMarkFaceSlot(faces[0], currentWorkspaceId);
  const slot1 = useMarkFaceSlot(faces[1], currentWorkspaceId);
  const slot2 = useMarkFaceSlot(faces[2], currentWorkspaceId);
  const slot3 = useMarkFaceSlot(faces[3], currentWorkspaceId);
  const slot4 = useMarkFaceSlot(faces[4], currentWorkspaceId);
  const slot5 = useMarkFaceSlot(faces[5], currentWorkspaceId);
  return [slot0, slot1, slot2, slot3, slot4, slot5].filter(
    (slot): slot is AgentMessageMarkFaceItem => slot !== null
  );
}
