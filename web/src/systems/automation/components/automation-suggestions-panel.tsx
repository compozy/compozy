import { useUnavailableEvidenceSessions } from "@/systems/agent";
import { RoutineEvidenceLinks } from "./automation-routine-evidence";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import {
  useAcceptAutomationSuggestion,
  useDismissAutomationSuggestion,
} from "../hooks/use-automation-suggestion-actions";
import { useAutomationSuggestions } from "../hooks/use-automation-suggestions";
import {
  AutomationSuggestionsCard,
  type AutomationSuggestionPendingAction,
} from "./automation-suggestions-card";
import type { AutomationSuggestion, AutomationSuggestionsSource } from "../types";

const loadErrorForLocale = (locale = getLocale()) =>
  m.automation_couldnt_load_automation_suggestions_retry_the_request({}, { locale });
const acceptErrorForLocale = (locale = getLocale()) =>
  m.automation_couldnt_create_this_job_review_the_proposal_and({}, { locale });
const dismissErrorForLocale = (locale = getLocale()) =>
  m.automation_couldnt_dismiss_this_suggestion_try_again({}, { locale });

function actionErrorMessage(error: unknown, fallback: string): string {
  if (!(error instanceof Error)) return fallback;
  const message = error.message.trim();
  return message === "" ? fallback : message;
}

function RoutineEvidence({ sessionIds }: { sessionIds: readonly string[] }) {
  const unavailable = useUnavailableEvidenceSessions(sessionIds);
  return <RoutineEvidenceLinks sessionIds={sessionIds} unavailable={unavailable} />;
}

export function AutomationSuggestionsPanel({
  onReview,
  routinesOnly = false,
  className,
  projectBadge,
  source,
  timeZone,
}: {
  onReview: (suggestion: AutomationSuggestion) => void;
  routinesOnly?: boolean;
  className?: string;
  /** All projects: each suggestion names its project. */
  projectBadge?: (suggestion: AutomationSuggestion) => ReactNode;
  source: AutomationSuggestionsSource;
  /** The global automation time zone the suggested schedules read in. */
  timeZone?: string;
}) {
  const locale = useLocale();

  const suggestionsQuery = useAutomationSuggestions(source);
  const acceptSuggestion = useAcceptAutomationSuggestion();
  const dismissSuggestion = useDismissAutomationSuggestion();
  const pending = suggestionsQuery.data?.suggestions ?? [];
  const suggestions = routinesOnly ? pending.filter(item => item.source === "usage") : pending;
  const findSuggestion = (id: string) => suggestions.find(suggestion => suggestion.id === id);
  const [pendingActions, setPendingActions] = useState<
    Partial<Record<string, AutomationSuggestionPendingAction>>
  >({});
  const [actionErrors, setActionErrors] = useState<Partial<Record<string, string>>>({});

  async function runAction(
    suggestion: AutomationSuggestion,
    action: AutomationSuggestionPendingAction
  ): Promise<void> {
    const { id: suggestionID, workspace_id: workspaceID } = suggestion;
    setPendingActions(current => ({ ...current, [suggestionID]: action }));
    setActionErrors(current => {
      const next = { ...current };
      delete next[suggestionID];
      return next;
    });

    try {
      if (action === "accept") {
        await acceptSuggestion.mutateAsync({ workspaceID, suggestionID });
      } else {
        await dismissSuggestion.mutateAsync({ workspaceID, suggestionID });
      }
    } catch (error) {
      const fallback =
        action === "accept" ? acceptErrorForLocale(locale) : dismissErrorForLocale(locale);
      setActionErrors(current => ({
        ...current,
        [suggestionID]: actionErrorMessage(error, fallback),
      }));
    } finally {
      setPendingActions(current => {
        const next = { ...current };
        delete next[suggestionID];
        return next;
      });
    }
  }

  return (
    <AutomationSuggestionsCard
      timeZone={timeZone}
      actionErrors={actionErrors}
      className={className}
      errorMessage={suggestionsQuery.isError ? loadErrorForLocale(locale) : null}
      isLoading={!routinesOnly && suggestionsQuery.isPending}
      renderEvidence={ids => <RoutineEvidence sessionIds={ids} />}
      onAccept={suggestionID => {
        const item = findSuggestion(suggestionID);
        if (!item) return;
        if (item.source === "usage") onReview(item);
        else void runAction(item, "accept");
      }}
      onDismiss={suggestionID => {
        const item = findSuggestion(suggestionID);
        if (item) void runAction(item, "dismiss");
      }}
      onRetry={() => void suggestionsQuery.refetch()}
      pendingActions={pendingActions}
      projectBadge={projectBadge}
      suggestions={suggestions}
    />
  );
}
