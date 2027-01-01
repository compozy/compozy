import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { continueInterruptedSession } from "../adapters/session-restart-api";
import { restartReasonSentence } from "../lib/session-restart-line";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";

export interface ContinueInterruptedTarget {
  sessionId: string;
  workspaceId: string;
  profile: string | undefined;
}

/**
 * Continues the turn that a restart stopped. The daemon owns the state: each answer, a failure
 * included, reads the session again, and the request stays pending until that read ends.
 */
export function useContinueInterrupted({
  sessionId,
  workspaceId,
  profile,
}: ContinueInterruptedTarget) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const { mutate, isPending } = useMutation({
    mutationFn: (interruptionId: string) =>
      continueInterruptedSession(sessionId, interruptionId, profile, computerId),
    onSuccess: result => {
      if (result.status === "refused") toast.error(restartReasonSentence(result.reason, locale));
    },
    onError: error =>
      toast.error(error.message || m.transcript_restart_continue_failed({}, { locale })),
    onSettled: () =>
      invalidateSessionMutationQueries(queryClient, workspaceId, sessionId, computerId),
  });
  return { continueTurn: mutate, isContinuing: isPending };
}
