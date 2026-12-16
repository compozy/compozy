import type { TranscriptBlock } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { sessionDetailOptions } from "../lib/query-options";
import type { SessionPayload } from "../types";
import {
  useComponentLiveSession,
  type ComponentLiveSessionView,
} from "./use-component-live-session";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

function selectProfileName(session: SessionPayload): string {
  return session.profile_name;
}

/** A persisted component render: a tool card or an extension node of an agent fence. */
export interface ComponentLiveBlockSource {
  blockId: string;
  block: TranscriptBlock | null;
  live: boolean;
}

/**
 * The live session of a transcript card in a session timeline. A remote session's card reaches
 * its computer through `/c/{computer_id}`. A card that is not live, or outside a session
 * transcript, shows its snapshot.
 */
export function useComponentLiveBlock(part: ComponentLiveBlockSource): ComponentLiveSessionView {
  const render = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const live = part.live && part.block !== null && render !== null;
  const resolved = render?.sessionResolved === true;
  const profile = useQuery({
    ...sessionDetailOptions(render?.workspaceId ?? "", render?.sessionId ?? "", computerId),
    select: selectProfileName,
    enabled: live && !resolved && Boolean(render?.workspaceId) && Boolean(render?.sessionId),
    refetchInterval: false,
  });
  // A User-scope session has no workspace read; its card opens without a profile.
  const settled = resolved || !profile.isPending || profile.fetchStatus === "idle";
  const resolvedProfile = resolved ? render?.sessionProfileName : profile.data;
  const target =
    live && settled && render
      ? {
          sessionId: render.sessionId,
          blockId: part.blockId,
          computerId,
          ...(resolvedProfile ? { profile: resolvedProfile } : {}),
        }
      : null;
  return useComponentLiveSession(target, part.block);
}
