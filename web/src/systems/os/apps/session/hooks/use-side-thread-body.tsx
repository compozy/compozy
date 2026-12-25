import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import { SessionThreadSkeleton } from "@/components/assistant-ui/session-thread-skeleton";
import {
  appendToSessionComposer,
  canPromptSession,
  type SessionPayload,
  type SessionSidePanelBodyState,
  sessionDetailOptions,
} from "@/systems/session";

import { SessionSideThread } from "../session-side-thread";
import type { SessionWindowSideChat } from "../use-session-window-side-chat";

/**
 * The body for an existing side chat: its thread once its session reads, Retry when it can't.
 * "Send to main" is offered only while the main session takes prompts (not archived, moved or
 * replaced) and the operator may write to it.
 */
export function useSideThreadBody({
  chat,
  parent,
  workspaceId,
  sideId,
  readOnly,
}: {
  chat: SessionWindowSideChat;
  parent: SessionPayload;
  workspaceId: string;
  sideId: string | null;
  readOnly: boolean;
}): SessionSidePanelBodyState {
  const computerId = useCurrentComputerId();
  const query = useQuery({
    ...sessionDetailOptions(workspaceId, sideId ?? "", computerId),
    enabled: sideId !== null,
  });
  if (sideId === null) return { kind: "thread", thread: <SessionThreadSkeleton /> };
  if (query.isError) return { kind: "unavailable", onRetry: () => void query.refetch() };
  const side: SessionPayload | undefined = query.data;
  if (!side) return { kind: "thread", thread: <SessionThreadSkeleton /> };
  const mainOpen = !readOnly && parent.archived_at === null && canPromptSession(parent);
  return {
    kind: "thread",
    stopped: side.state === "stopped",
    thread: (
      <SessionSideThread
        onSendToMain={
          mainOpen ? text => appendToSessionComposer(parent.id, parent.computerId, text) : null
        }
        readOnly={readOnly}
        side={side}
        store={chat.store}
        workspaceId={workspaceId}
      />
    ),
  };
}
