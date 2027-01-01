import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { automationKeys } from "@/systems/automation";
import { attachToSessionComposer, markdownQuote, useSessionCreateActions } from "@/systems/session";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import {
  suggestFirstTaskRoutine,
  type FirstTaskRoutineSuggestion,
} from "../adapters/first-task-api";
import type { FirstTaskRun, FirstTaskScope } from "../types";
import { firstRunProgressStore, firstRunScopeKey } from "./first-run-progress-store";

/** One request to review a suggestion. A new request opens the editor again. */
export interface FirstTaskRoutineReview {
  request: number;
  suggestion: FirstTaskRoutineSuggestion;
}

/** What a finished result can become: a routine to review, or a session that quotes it. */
export function useFirstTaskNext(scope: FirstTaskScope, run: FirstTaskRun, title: string) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const sessionCreate = useSessionCreateActions();
  const [review, setReview] = useState<FirstTaskRoutineReview | null>(null);
  const complete = () =>
    firstRunProgressStore.trigger.completed({ scopeKey: firstRunScopeKey(scope) });

  const routine = useMutation({
    mutationFn: () => suggestFirstTaskRoutine(scope, run.id, locale),
    onSuccess: suggestion => {
      if (suggestion.status !== "pending") return;
      setReview(current => ({
        request: (current?.request ?? 0) + 1,
        // A suggestion of User has no project ID, and its routes need the selector.
        suggestion: {
          ...suggestion,
          workspace_id: workspaceSelectorForScope(ownerDataScope(suggestion.workspace_id)),
        },
      }));
      void queryClient.invalidateQueries({ queryKey: automationKeys.suggestionLists() });
    },
  });

  const continueInSession = () => {
    const quote = `${m.dashboard_first_session_intro({ title }, { locale })}\n\n${markdownQuote(run.result ?? "")}\n\n`;
    sessionCreate.openForAgent("", {
      workspaceId: scope.workspace,
      profile: scope.profile,
      // The text waits in the composer. The person completes the message and sends it.
      onCreated: (session, computerId) => {
        attachToSessionComposer(session.id, computerId, { text: quote });
        complete();
      },
    });
  };

  const settled = routine.data && routine.data.status !== "pending" ? routine.data.status : null;
  return {
    review,
    routinePending: routine.isPending,
    routineError: routine.error?.message ?? null,
    /** The suggestion already has an answer, so there is nothing to review. */
    routineSettled: settled,
    makeRoutine: () => {
      if (!routine.isPending) routine.mutate();
    },
    continueInSession,
    complete,
  };
}
