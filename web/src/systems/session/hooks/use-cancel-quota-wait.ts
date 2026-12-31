import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { cancelSessionQuotaWait } from "../adapters/session-quota-api";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";

/**
 * Stops a session's quota wait and says which result won. The resume can start in the same second,
 * and then the session continues.
 */
export function useCancelQuotaWait(session: SessionPayload) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const workspaceId = session.workspace_id ?? "";
  const computerId = sessionComputerOf(session);
  const { mutate, isPending } = useMutation({
    mutationFn: () =>
      cancelSessionQuotaWait(
        requireWorkspace(workspaceId, locale),
        session.id,
        undefined,
        computerId
      ),
    onSuccess: ({ canceled, canceled_replay: messageCanceled }) => {
      if (!canceled) toast.info(m.session_actions_quota_wait_continued_first({}, { locale }));
      else if (messageCanceled)
        toast.info(m.session_actions_quota_wait_canceled_message({}, { locale }));
      else toast.info(m.session_actions_quota_wait_canceled({}, { locale }));
    },
    onError: error =>
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : m.session_actions_quota_wait_cancel_failed({}, { locale })
      ),
    // The notice stays busy until the session says which state it has now.
    onSettled: () =>
      invalidateSessionMutationQueries(queryClient, workspaceId, session.id, computerId),
  });
  return { cancel: () => mutate(), isCanceling: isPending };
}
