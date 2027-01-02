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

/** Starts the run of one discarded event, and reads again the lists that the run changes. */
function useDiscardedReplay(
  kind: "job" | "trigger",
  profile: string,
  scope: ProfileScopeParams
): Pick<AutomationDiscarded, "startingId" | "failure" | "onRun"> {
  const queryClient = useQueryClient();
  const { error, isPending, mutate, variables } = useMutation({
    mutationFn: (eventId: string) => replayAutomationDiscardedEvent(eventId, profile),
    onSuccess: run => queryClient.setQueryData(automationKeys.run(run.id, scope), run),
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({
          queryKey: kind === "job" ? automationKeys.jobs() : automationKeys.triggers(),
        }),
        queryClient.invalidateQueries({ queryKey: automationKeys.runLists() }),
      ]),
  });
  return {
    startingId: isPending ? (variables ?? null) : null,
    failure: error ? { id: variables ?? "", message: error.message } : null,
    onRun: eventId => mutate(eventId),
  };
}

/** The runs that a person started from these events. The ones outside `runs` are read one by one. */
function useReplayedRuns(
  events: readonly { replay_run_id?: string | null }[],
  runs: readonly AutomationRun[],
  scope: ProfileScopeParams
): readonly AutomationRun[] {
  const known = new Set(runs.map(run => run.id));
  const missing = events.flatMap(({ replay_run_id: id }) => (id && !known.has(id) ? [id] : []));
  const replayed = useQueries({
    queries: missing.map(runId => automationRunOptions(runId, scope)),
    combine: results => results.flatMap(result => (result.data ? [result.data] : [])),
  });
  return [...runs, ...replayed];
}

/**
 * The events that a filter stopped, and the run that a person starts from one of them. They stay
 * after the person removes the last filter. Without a filter and without events there is nothing to
 * show, and a first read that is not ready shows nothing, so the section does not appear and go away.
 */
export function useAutomationDiscarded(
  entity: AutomationEntity | undefined,
  runs: readonly AutomationRun[],
  options: { enabled: boolean; profileScope?: ProfileScopeParams }
): AutomationDiscarded | undefined {
  const locale = useLocale();
  const { params } = useProfileReadScope();
  const scope = options.profileScope ?? params;
  const kind = entity && isAutomationTrigger(entity) ? "trigger" : "job";
  const query = useQuery(
    automationDiscardedOptions(kind, entity?.id ?? "", scope, options.enabled)
  );
  const events = query.data ?? [];
  const replay = useDiscardedReplay(kind, entity?.profile_name ?? "", scope);
  const allRuns = useReplayedRuns(events, runs, scope);

  if (!entity || isMissingRoute(query.error)) return undefined;
  const readFailed = query.data === undefined && query.error !== null;
  if (!automationHasFilter(entity) && events.length === 0 && !readFailed) return undefined;
  return {
    rows: automationDiscardedRows(events, entity, allRuns, locale),
    isLoading: query.isLoading,
    error: query.data ? null : query.error,
    onRetry: () => void query.refetch(),
    ...replay,
  };
}
