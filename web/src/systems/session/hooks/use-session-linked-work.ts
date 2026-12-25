import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  addSessionWorkLink,
  refreshSessionWorkLink,
  removeSessionWorkLink,
} from "../adapters/session-linked-work-api";
import { sessionKeys } from "../lib/query-keys";
import {
  leadLink,
  linkCount,
  linkKey,
  linkRequest,
  linkShortName,
  linkUnlinkedNote,
  summaryLinkCount,
  type LinkedWorkCount,
  type SessionLinkedWorkItem,
  type SessionLinkedWorkResponse,
  type SessionWorkLinkRequest,
} from "../lib/session-linked-work";
import { sessionLinkedWorkOptions } from "../lib/session-linked-work-options";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { PULL_REQUEST_REREAD_INTERVAL_MS } from "../lib/session-pull-request";
import type { SessionPayload } from "../types";

/**
 * The two list writes: the response replaces the list, and the catalog rereads its summary. An
 * unlink says how it went from here, not from the caller: `mutate` keeps only the latest call's
 * callbacks, and a burst must not lose an earlier row's toast and Undo.
 */
export function useSessionLinkMutations(
  workspaceId: string,
  sessionId: string,
  profile: string,
  computerIdOverride?: ComputerId
) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const currentComputerId = useCurrentComputerId();
  const computerId = normalizeComputerId(computerIdOverride ?? currentComputerId);
  const queryKey = sessionKeys.forComputer(computerId).linkedWork(workspaceId, sessionId);
  const reread = () =>
    invalidateSessionMutationQueries(queryClient, workspaceId, sessionId, computerId);
  const settle = (response: SessionLinkedWorkResponse) => {
    queryClient.setQueryData(queryKey, response);
    return reread();
  };
  const add = useMutation({
    mutationFn: (request: SessionWorkLinkRequest) =>
      addSessionWorkLink(workspaceId, sessionId, profile, request, undefined, computerId),
    // Adds run in parallel, so a response can predate its neighbours: only a reread settles them.
    onSuccess: reread,
  });
  const refresh = useMutation({
    mutationFn: (item: SessionLinkedWorkItem) =>
      refreshSessionWorkLink(
        workspaceId,
        sessionId,
        profile,
        linkRequest({ repository: item.repository, branch: item.branch }),
        undefined,
        computerId
      ),
    onError: (_error, item) => {
      toast.error(
        m.session_actions_couldnt_refresh_value({ value: linkShortName(item, locale) }, { locale })
      );
    },
    onSuccess: settle,
  });
  const remove = useMutation({
    mutationFn: (item: SessionLinkedWorkItem) =>
      removeSessionWorkLink(
        workspaceId,
        sessionId,
        profile,
        linkRequest({ repository: item.repository, branch: item.branch }),
        undefined,
        computerId
      ),
    onMutate: async item => {
      await queryClient.cancelQueries({ queryKey });
      const previous = queryClient.getQueryData<SessionLinkedWorkResponse>(queryKey);
      if (previous) {
        const key = linkKey(item);
        queryClient.setQueryData<SessionLinkedWorkResponse>(queryKey, {
          ...previous,
          items: previous.items.filter(current => linkKey(current) !== key),
        });
      }
      return { previous };
    },
    onError: (_error, item, context) => {
      if (context?.previous) queryClient.setQueryData(queryKey, context.previous);
      toast.error(
        m.session_actions_couldnt_unlink_value({ value: linkShortName(item, locale) }, { locale })
      );
    },
    onSuccess: (response, item) => {
      queryClient.setQueryData(queryKey, response);
      toast.message(
        m.session_actions_unlinked_value({ value: linkShortName(item, locale) }, { locale }),
        {
          description: linkUnlinkedNote(item, locale),
          action: {
            label: m.session_actions_undo({}, { locale }),
            // A toast outlives a session switch, so Undo stays on the session it came from.
            onClick: () => {
              addSessionWorkLink(
                workspaceId,
                sessionId,
                profile,
                linkRequest(item),
                undefined,
                computerId
              )
                .then(settle)
                .catch(() => {
                  toast.error(
                    m.session_actions_couldnt_link_value_again(
                      { value: linkShortName(item, locale) },
                      { locale }
                    )
                  );
                });
            },
          },
        }
      );
    },
    // A snapshot predates the unlinks after it, so only the daemon's list can settle a burst.
    onSettled: reread,
  });
  return { add, remove, refresh };
}

export interface SessionLinkedWorkModel {
  items: readonly SessionLinkedWorkItem[];
  lead: SessionLinkedWorkItem | null;
  /** Past one item the header shows this count in place of the lead's chip. */
  count: LinkedWorkCount;
  refreshing: boolean;
  /** Whether the header's status zone has clipped the chip, moving the list to the actions zone. */
  clipped: boolean;
  setClipped: (clipped: boolean) => void;
  refresh: (item: SessionLinkedWorkItem) => void;
  unlink: (item: SessionLinkedWorkItem) => void;
}

interface UseSessionLinkedWorkInput {
  session: SessionPayload;
  workspaceId: string;
  computerId?: ComputerId;
  enabled: boolean;
  /** `false` skips the full read, leaving the catalog summary: a menu whose session links nothing. */
  read?: boolean;
}

/** The session window's list: the catalog summary answers first, then the full read takes over. */
export function useSessionLinkedWork({
  session,
  workspaceId,
  computerId: computerIdOverride,
  enabled,
  read = true,
}: UseSessionLinkedWorkInput): SessionLinkedWorkModel {
  const locale = useLocale();

  const [clipped, setClipped] = useState(false);
  const currentComputerId = useCurrentComputerId();
  const computerId = normalizeComputerId(
    computerIdOverride ?? session.computerId ?? currentComputerId
  );
  const list = useQuery({
    ...sessionLinkedWorkOptions(workspaceId, session.id, computerId),
    // A window that isn't live still shows the whole list; it just stops rereading it.
    enabled: read && !!session.id,
    refetchInterval: enabled ? PULL_REQUEST_REREAD_INTERVAL_MS : false,
  });
  const { remove, refresh } = useSessionLinkMutations(
    workspaceId,
    session.id,
    session.profile_name,
    computerId
  );
  const summary = session.linked_work;
  const items = list.data?.items ?? (summary?.lead ? [summary.lead] : []);

  return {
    items,
    lead: list.data ? leadLink(list.data.items) : (summary?.lead ?? null),
    count: list.data || !summary ? linkCount(items, locale) : summaryLinkCount(summary),
    // Only what the person asked for: background rereads must not spin the chip every minute.
    refreshing: refresh.isPending,
    clipped,
    setClipped,
    refresh: item => refresh.mutate(item),
    unlink: item => remove.mutate(item),
  };
}
