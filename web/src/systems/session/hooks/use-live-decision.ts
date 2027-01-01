import { derivePendingPermissions } from "@compozy/client-core";
import { useDecisionDockDismissals } from "./use-decision-dock-dismissals";
import { useEarlierQuestions } from "./use-earlier-questions";
import { useSessionClarifications } from "./use-session-clarifications";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";
import { useSessionDecisionMessages } from "./use-session-transcript-thread-messages";
import { useSessionQuestionnaireQueue } from "./use-session-questionnaire";
import { permissionOccurrenceKey } from "../lib/session-pending-interactions";

export function useLiveDecision(sessionId: string, workspaceId: string, enabled: boolean) {
  const { dismissedError, dismissError, resolvedIds, markResolved } = useDecisionDockDismissals();
  const decisionMessages = useSessionDecisionMessages();
  // Decisions the daemon already settled behind the transcript's back (expired at a
  // restart) are not asks: the transcript renders their receipt, the dock never docks them.
  const expiredInteractions = useSessionRuntimeRenderContext()?.expiredInteractions;
  const clarifications = useSessionClarifications(workspaceId, sessionId, { enabled });
  const earlierQuestions = useEarlierQuestions(workspaceId, sessionId);
  // A failed read offers nothing to answer. A question that closed on an unsent answer still shows.
  const questionnaires = useSessionQuestionnaireQueue(
    sessionId,
    clarifications.error ? [] : (clarifications.data ?? []),
    earlierQuestions
  );

  const pendingPermissions = derivePendingPermissions(decisionMessages).filter(
    permission =>
      !resolvedIds.has(permissionOccurrenceKey(permission)) &&
      !expiredInteractions?.has(permissionOccurrenceKey(permission))
  );
  const permission = pendingPermissions[0];
  const total = pendingPermissions.length + questionnaires.length;
  const countLabel = total > 1 ? `1/${total}` : null;
  if (permission) {
    const occurrence = permissionOccurrenceKey(permission);
    return {
      kind: "permission" as const,
      permission,
      occurrence,
      countLabel,
      onResolved: () => markResolved(occurrence),
    };
  }
  const occurrence = JSON.stringify([workspaceId, sessionId, clarifications.errorUpdatedAt]);
  if (clarifications.error && total === 0 && dismissedError !== occurrence) {
    return {
      kind: "error" as const,
      retryDisabled: !enabled || clarifications.isFetching,
      retry: () => void clarifications.refetch(),
      dismiss: () => dismissError(occurrence),
    };
  }
  const clarification = questionnaires[0];
  if (!clarification) return null;
  return { kind: "question" as const, clarification, countLabel };
}
