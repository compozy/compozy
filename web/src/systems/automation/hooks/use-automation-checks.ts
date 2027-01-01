import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { AutomationApiError } from "../adapters/automation-api-error";
import {
  replayAutomationDiscardedEvent,
  testAutomationPrecheck,
} from "../adapters/automation-checks-api";
import {
  checkTestFailure,
  checkTestOutcome,
  type CheckTestOutcome,
} from "../lib/automation-check-results";
import {
  automationDiscardedRows,
  automationHasFilter,
  type AutomationDiscardedRow,
} from "../lib/automation-discarded";
import { isAutomationTrigger, type AutomationEntity } from "../lib/automation-entity";
import { automationKeys } from "../lib/query-keys";
import {
  automationDiscardedOptions,
  automationRunOptions,
  automationTriggerTemplatesOptions,
} from "../lib/query-options";
import { sameCheck } from "../lib/automation-precheck";
import type { AutomationPrecheck, AutomationRun } from "../types";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";

export interface AutomationCheckTest {
  outcome: CheckTestOutcome | null;
  pending: boolean;
  run: () => void;
}

/** Tests the saved check of one job. It starts nothing, so no cached state changes. */
export function useAutomationCheckTest({
  id,
  profile,
  check,
  computerId,
}: {
  id: string;
  profile: string;
  /** The saved check. The result of a test goes away when the check changes. */
  check: AutomationPrecheck | null;
  computerId?: ComputerId;
}): AutomationCheckTest {
  const locale = useLocale();
  const { data, error, isPending, mutate, variables } = useMutation({
    mutationFn: (_tested: AutomationPrecheck | null) =>
      testAutomationPrecheck(id, profile, undefined, computerId),
  });
  const outcome = error
    ? checkTestFailure(error, locale)
    : data
      ? checkTestOutcome(data, locale)
      : null;
  const current = !isPending && variables !== undefined && sameCheck(variables, check);
  return { outcome: current ? outcome : null, pending: isPending, run: () => mutate(check) };
}

/** Whether this computer knows checks and ready triggers, and the example of each trigger. */
export function useAutomationTemplates({
  workspaceId,
  profile,
  computerId,
}: {
  workspaceId: string;
  profile?: string;
  computerId?: ComputerId;
}) {
  const { destination } = useProfileReadScope();
  const query = useQuery(
    automationTriggerTemplatesOptions(
      workspaceId,
      { profile: profile ?? destination },
      normalizeComputerId(computerId)
    )
  );
  return {
    /** An older CompozyOS has no such route. Until it answers, the new steps stay available. */
    supported: !isMissingRoute(query.error),
    templates: query.data ?? [],
    isLoading: query.isLoading,
  };
}

function isMissingRoute(error: unknown): boolean {
  return error instanceof AutomationApiError && (error.status === 404 || error.status === 405);
}

export interface AutomationDiscarded {
  rows: readonly AutomationDiscardedRow[];
  isLoading: boolean;
  error: Error | null;
  /** The event whose run starts now. */
  startingId: string | null;
  /** The event whose run did not start, and why. */
  failure: { id: string; message: string } | null;
  onRetry: () => void;
  onRun: (eventId: string) => void;
}

/** The events that the filter stopped, and the run that a person starts from one of them. */
export function useAutomationDiscarded(
  entity: AutomationEntity | undefined,
  runs: readonly AutomationRun[],
  options: { enabled: boolean; profileScope?: ProfileScopeParams }
): AutomationDiscarded | undefined {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { params } = useProfileReadScope();
  const scope = options.profileScope ?? params;
  const kind = entity && isAutomationTrigger(entity) ? "trigger" : "job";
  const id = entity?.id ?? "";
  const applies = entity !== undefined && automationHasFilter(entity);
  const query = useQuery(automationDiscardedOptions(kind, id, scope, options.enabled && applies));
  const events = query.data ?? [];

  const replay = useMutation({
    mutationFn: (eventId: string) =>
      replayAutomationDiscardedEvent(eventId, entity?.profile_name ?? ""),
    onSuccess: run => queryClient.setQueryData(automationKeys.run(run.id, scope), run),
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({
          queryKey: kind === "job" ? automationKeys.jobs() : automationKeys.triggers(),
        }),
        queryClient.invalidateQueries({ queryKey: automationKeys.runLists() }),
      ]),
  });

  const missing = events.flatMap(event =>
    event.replay_run_id && !runs.some(run => run.id === event.replay_run_id)
      ? [event.replay_run_id]
      : []
  );
  const replayed = useQueries({
    queries: missing.map(runId => automationRunOptions(runId, scope)),
    combine: results => results.flatMap(result => (result.data ? [result.data] : [])),
  });

  if (!entity || !applies || isMissingRoute(query.error)) return undefined;
  return {
    rows: automationDiscardedRows(events, entity, [...runs, ...replayed], locale),
    isLoading: query.isLoading,
    error: query.data ? null : query.error,
    startingId: replay.isPending ? (replay.variables ?? null) : null,
    failure: replay.error ? { id: replay.variables ?? "", message: replay.error.message } : null,
    onRetry: () => void query.refetch(),
    onRun: eventId => replay.mutate(eventId),
  };
}
