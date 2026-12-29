import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Clock3, RefreshCcw } from "@compozy/ui/icons";
import type { ComponentProps, ReactNode } from "react";

import { CatalogEmptyPanel } from "@/components/catalog-empty-state";
import {
  Button,
  CatalogEmptyDisclosureRow,
  Pill,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Spinner,
} from "@compozy/ui";

import { routineReason } from "../lib/automation-routine-reason";
import { RoutineEvidenceLinks } from "./automation-routine-evidence";
import { describeFireLimit, formatPromptPreview } from "../lib/automation-formatters";
import { describeSchedule } from "../lib/automation-sentence";
import { projectAutomationTarget } from "../lib/automation-target";
import type { AutomationSuggestion } from "../types";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

export type AutomationSuggestionPendingAction = "accept" | "dismiss";

export interface AutomationSuggestionsCardProps {
  renderEvidence?: (sessionIds: readonly string[]) => ReactNode;
  actionErrors?: Partial<Record<string, string>>;
  className?: string;
  errorMessage?: string | null;
  isLoading?: boolean;
  onAccept: (suggestionID: string) => void;
  onDismiss: (suggestionID: string) => void;
  onRetry?: () => void;
  pendingActions?: Partial<Record<string, AutomationSuggestionPendingAction>>;
  /** All projects: the project badge each suggestion leads its pill with. */
  projectBadge?: (suggestion: AutomationSuggestion) => ReactNode;
  suggestions: AutomationSuggestion[];
  /** The global automation time zone the schedule phrases read in. */
  timeZone?: string;
}

function SuggestionsShell({
  children,
  className,
  count,
}: {
  children: ReactNode;
  className?: string;
  count?: number;
}) {
  const locale = useLocale();

  return (
    <CatalogEmptyPanel
      aria-label={m.automation_suggested_automations({}, { locale })}
      className={className}
      count={count}
      data-testid="automation-suggestions-card"
      label={m.automation_suggested_automations({}, { locale })}
      note={m.automation_review_each_suggestion_before_creating_it({}, { locale })}
    >
      {children}
    </CatalogEmptyPanel>
  );
}

const SUGGESTION_SKELETON_IDS = ["suggestion-skeleton-1", "suggestion-skeleton-2"] as const;

/**
 * Two collapsed suggestion rows in the real disclosure grid: the 12px chevron column, the 28px
 * icon well, the title and description lines, and the two action buttons.
 */
function AutomationSuggestionsLoading({ className }: { className?: string }) {
  const locale = useLocale();

  return (
    <SuggestionsShell className={className}>
      <SkeletonRegion
        data-testid="automation-suggestions-loading"
        label={m.automation_loading_suggested_automations({}, { locale })}
      >
        <ul>
          {SUGGESTION_SKELETON_IDS.map(id => (
            <li
              aria-hidden="true"
              className="@container/catalog-row animate-skeleton-reveal border-t border-line-soft first:border-t-0"
              key={id}
            >
              <div className="grid grid-cols-1 items-center gap-3.5 px-4 @lg/catalog-row:grid-cols-[minmax(0,1fr)_auto]">
                <div className="grid grid-cols-[12px_28px_minmax(0,1fr)] items-start gap-2.5 py-3">
                  <span />
                  <Skeleton className="mt-px size-7" />
                  <span className="min-w-0">
                    <b className="block text-card-title font-medium tracking-row-title">
                      <SkeletonText className="w-40" />
                    </b>
                    <span className="mt-0.5 block text-small-body">
                      <SkeletonText className="w-64" />
                    </span>
                  </span>
                </div>
                <div className="flex shrink-0 flex-wrap items-center gap-1.5 pb-3 pl-16 @lg/catalog-row:pb-0 @lg/catalog-row:pl-0">
                  <Skeleton className="h-button-sm w-32" />
                  <Skeleton className="h-button-sm w-16" />
                </div>
              </div>
            </li>
          ))}
        </ul>
      </SkeletonRegion>
    </SuggestionsShell>
  );
}

function AutomationSuggestionsError({
  className,
  errorMessage,
  onRetry,
}: {
  className?: string;
  errorMessage: string;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  return (
    <SuggestionsShell className={className}>
      <div
        className="flex items-center justify-between gap-4 px-4 py-3"
        data-testid="automation-suggestions-error"
        role="alert"
      >
        <div className="flex min-w-0 items-start gap-2 text-small-body text-destructive">
          <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <span>{errorMessage}</span>
        </div>
        {onRetry ? (
          <Button onClick={onRetry} type="button" variant="neutral">
            {m.automation_retry({}, { locale })}
          </Button>
        ) : null}
      </div>
    </SuggestionsShell>
  );
}

function AutomationSuggestionActionButton({
  children,
  isPending,
  ...props
}: ComponentProps<typeof Button> & { isPending: boolean }) {
  return (
    <Button {...props} aria-busy={isPending} disabled={isPending || props.disabled}>
      {isPending ? <Spinner aria-hidden="true" className="size-3" /> : null}
      {children}
    </Button>
  );
}

function suggestionFacts(
  suggestion: AutomationSuggestion,
  schedule: string,
  target: ReturnType<typeof projectAutomationTarget>,
  agentLabel: (name: string) => string,
  locale = getLocale()
): string {
  const payload = suggestion.payload;
  const targetLabel =
    target.kind === "loop"
      ? m.automation_loop_value_3(
          { value: target.loopName || m.automation_not_selected({}, { locale }) },
          { locale }
        )
      : m.automation_agent_value(
          {
            value: target.agentName
              ? agentLabel(target.agentName)
              : m.automation_unassigned_agent({}, { locale }),
          },
          { locale }
        );
  return [
    schedule,
    targetLabel,
    describeFireLimit(payload.fire_limit, locale),
    payload.enabled
      ? m.automation_starts_enabled({}, { locale })
      : m.automation_starts_disabled({}, { locale }),
  ].join(" · ");
}

export function AutomationSuggestionsCard({
  renderEvidence,
  actionErrors = {},
  className,
  errorMessage = null,
  isLoading = false,
  onAccept,
  onDismiss,
  onRetry,
  pendingActions = {},
  projectBadge,
  suggestions,
  timeZone,
}: AutomationSuggestionsCardProps) {
  const locale = useLocale();

  if (isLoading && suggestions.length === 0) {
    return <AutomationSuggestionsLoading className={className} />;
  }

  if (errorMessage && suggestions.length === 0) {
    return (
      <AutomationSuggestionsError
        className={className}
        errorMessage={errorMessage}
        onRetry={onRetry}
      />
    );
  }

  if (suggestions.length === 0) {
    return null;
  }

  return (
    <SuggestionsShell className={className} count={suggestions.length}>
      <ul aria-label={m.automation_pending_automation_suggestions({}, { locale })}>
        {suggestions.map(suggestion => (
          <AutomationSuggestionRow
            key={suggestion.id}
            renderEvidence={renderEvidence}
            suggestion={suggestion}
            pendingAction={pendingActions[suggestion.id]}
            actionError={actionErrors[suggestion.id]}
            onAccept={onAccept}
            onDismiss={onDismiss}
            projectBadge={projectBadge}
            timeZone={timeZone}
          />
        ))}
      </ul>
    </SuggestionsShell>
  );
}

function AutomationSuggestionRow({
  suggestion,
  renderEvidence,
  pendingAction,
  actionError,
  onAccept,
  onDismiss,
  projectBadge,
  timeZone,
}: Pick<
  AutomationSuggestionsCardProps,
  "onAccept" | "onDismiss" | "projectBadge" | "timeZone" | "renderEvidence"
> & {
  suggestion: AutomationSuggestion;
  pendingAction?: AutomationSuggestionPendingAction;
  actionError?: string;
}) {
  const locale = useLocale();

  const identityOf = useAgentIdentityResolverView({
    workspace: suggestion.workspace_id || null,
    profile: suggestion.payload.profile_name,
  });
  const payload = suggestion.payload;
  const routine = suggestion.source === "usage";
  const sessionIds = routine ? [...new Set(suggestion.evidence?.map(item => item.session_id))] : [];
  const reason = routine ? routineReason(suggestion, timeZone, locale) : null;
  const schedule = describeSchedule(payload.schedule, { timeZone }, locale);
  const target = projectAutomationTarget(payload);

  return (
    <CatalogEmptyDisclosureRow
      busy={Boolean(pendingAction)}
      actions={
        <>
          <AutomationSuggestionActionButton
            disabled={Boolean(pendingAction)}
            isPending={pendingAction === "accept"}
            onClick={() => onAccept(suggestion.id)}
            size="sm"
            type="button"
            variant="neutral"
          >
            {routine
              ? m.automation_routine_review({}, { locale })
              : m.automation_create_automation({}, { locale })}
          </AutomationSuggestionActionButton>
          <AutomationSuggestionActionButton
            disabled={Boolean(pendingAction)}
            isPending={pendingAction === "dismiss"}
            onClick={() => onDismiss(suggestion.id)}
            size="sm"
            type="button"
            variant="ghost"
          >
            {m.automation_dismiss({}, { locale })}
          </AutomationSuggestionActionButton>
        </>
      }
      description={reason ?? formatPromptPreview(payload.prompt)}
      detail={
        <>
          <div className="rounded-lg bg-sunken px-3 py-2.5">
            <p className="text-form-label leading-relaxed text-fg">{payload.prompt}</p>
          </div>
          {sessionIds.length > 0
            ? (renderEvidence?.(sessionIds) ?? <RoutineEvidenceLinks sessionIds={sessionIds} />)
            : null}
          <p className="font-mono text-mono-id text-subtle tabular-nums">
            {suggestionFacts(suggestion, schedule, target, name => identityOf(name).label, locale)}
          </p>
        </>
      }
      error={
        actionError ? (
          <p className="text-form-label text-destructive" role="alert">
            {actionError}
          </p>
        ) : null
      }
      icon={
        target.kind === "loop" ? (
          <RefreshCcw className="size-3.5" />
        ) : (
          <Clock3 className="size-3.5" />
        )
      }
      data-testid={`automation-suggestion-${suggestion.id}`}
      pill={
        <span className="flex min-w-0 items-center gap-2">
          {projectBadge?.(suggestion)}
          <Pill mono size="sm" tone="neutral">
            {schedule}
          </Pill>
        </span>
      }
      title={payload.name}
      tone="neutral"
    />
  );
}
