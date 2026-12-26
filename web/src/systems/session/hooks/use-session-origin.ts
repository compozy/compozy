import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId } from "@/lib/computer-scope";

import { SESSION_NAME_STALE_TIME_MS, sessionDetailOptions } from "../lib/query-options";
import { useSessionTitleOf } from "./use-session-display-title";
import { sessionComputerOf } from "../lib/session-row-ref";
import {
  sessionOriginKind,
  sessionOriginView,
  type SessionOriginParent,
  type SessionOriginView,
} from "../lib/session-origin";
import type { SessionPayload } from "../types";

/**
 * Where a continued or forked session came from, with the source read through
 * the canonical detail cache: its title names the divider, and whether it is
 * readable decides if the pill and divider may open it (a deleted source keeps
 * the words, not the door).
 */
export function useSessionOrigin(
  session: SessionPayload,
  workspaceId: string
): SessionOriginView | null {
  const locale = useLocale();

  const computerId = sessionComputerOf(session);
  const titleOf = useSessionTitleOf({
    workspace: session.workspace_id ?? null,
    profile: session.profile_name,
    computerId,
  });
  const kind = sessionOriginKind(session);
  const parentId = session.lineage?.parent_session_id?.trim() ?? "";
  const parentQuery = useQuery({
    ...sessionDetailOptions(workspaceId, parentId, computerId),
    staleTime: SESSION_NAME_STALE_TIME_MS,
    enabled:
      kind !== null && parentId !== "" && (workspaceId !== "" || isRemoteComputerId(computerId)),
    refetchInterval: false,
    retry: false,
  });
  let parent: SessionOriginParent | null | undefined;
  if (parentQuery.data) parent = { title: titleOf(parentQuery.data) };
  else if (parentQuery.isError) parent = null;
  return sessionOriginView(session, parent, locale);
}
