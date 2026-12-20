import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createStoreLogic } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent, useRef } from "react";
import { toast } from "@compozy/ui";

import {
  startSessionHistoryCleanup,
  stopSessionHistoryCleanup,
  type SessionHistoryCleanupRequest,
  type SessionHistoryCleanupRun,
} from "../adapters/session-history-cleanup-api";
import {
  DEFAULT_CLEANUP_OPTIONS,
  EMPTY_CLEANUP_IMPACT,
  cleanupImpactFromPlan,
  cleanupPhase,
  cleanupPreviewable,
  cleanupRequest,
  confirmedRequest,
  deletedSentence,
  nothingChecked,
  runCleanupOptions,
  runInScope,
  stoppedSentence,
  type CleanupChoiceCounts,
  type CleanupCount,
  type CleanupImpact,
  type CleanupOptions,
  type CleanupPhase,
  type CleanupScope,
} from "../lib/archived-cleanup-model";
import { sessionKeys } from "../lib/query-keys";
import {
  sessionHistoryCleanupPreviewOptions,
  sessionHistoryCleanupRunOptions,
} from "../lib/session-history-cleanup-options";

export interface ArchivedCleanupInput {
  /** The one profile the list is bounded by; the aggregate lens has no cleanup. */
  profile: string;
  scope: CleanupScope;
  /** Names a workspace id from the plan or a run; `@user` and `""` are the User scope. */
  projectName: (workspaceId: string) => string;
}

export interface ArchivedCleanupModel {
  open: boolean;
  setOpen: (open: boolean) => void;
  options: CleanupOptions;
  setOptions: (options: CleanupOptions) => void;
  impact?: CleanupImpact;
  /** Absent until a dry run has counted the range. */
  counts?: CleanupChoiceCounts;
  /** A dry run for the current choices is in flight; the count shown may be the previous one. */
  counting: boolean;
  previewError: string | null;
  phase: CleanupPhase;
  starting: boolean;
  /** The running cleanup's progress, for the footer; `null` when none runs. */
  progress: { done: number; total: number } | null;
  confirm: () => void;
  retry: () => void;
  stop: () => void;
}

export const getAllProjects = m.session_actions_all_projects;

function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

/**
 * A retry repeats the run's own scope, checks, cutoff, and count, limited to the threads that
 * failed, so nothing archived after the confirmed count joins it.
 */
function retryRequest(run: SessionHistoryCleanupRun): SessionHistoryCleanupRequest {
  const request: SessionHistoryCleanupRequest = run.all_workspaces
    ? { all_workspaces: true, delete: run.delete, counted_at: run.counted_at }
    : { workspace_id: run.workspace_id, delete: run.delete, counted_at: run.counted_at };
  if (run.archived_before) request.archived_before = run.archived_before;
  const ids = run.failures.map(failure => failure.session_id);
  if (ids.length > 0) request.session_ids = ids;
  return request;
}

interface CleanupDialogState {
  open: boolean;
  options: CleanupOptions;
  /** A finished run whose outcome was seen: the dialog shows its form again. */
  dismissedRunId: string | null;
}

const cleanupDialogLogic = createStoreLogic({
  context: (): CleanupDialogState => ({
    open: false,
    options: DEFAULT_CLEANUP_OPTIONS,
    dismissedRunId: null,
  }),
  on: {
    opened: context => ({ ...context, open: true }),
    closed: (context, event: { finishedRunId: string | null }) => ({
      ...context,
      open: false,
      dismissedRunId: event.finishedRunId ?? context.dismissedRunId,
    }),
    optionsChanged: (context, event: { options: CleanupOptions }) => ({
      ...context,
      options: event.options,
    }),
    /** A run that ended with nothing left to retry closes the dialog; its end was announced. */
    runSettled: (context, event: { runId: string }) => ({
      ...context,
      open: false,
      dismissedRunId: event.runId,
    }),
  },
});

/**
 * "Clean up history" for one profile's Archived list (#1717): the dialog's checks and range, the
 * daemon's dry run as the live count, and the profile's background run. The run outlives the
 * dialog; its progress and end arrive on the catalog stream, and the end is announced here.
 */
export function useArchivedCleanup({
  profile,
  scope,
  projectName,
}: ArchivedCleanupInput): ArchivedCleanupModel {
  const locale = useLocale();

  const store = useStore(cleanupDialogLogic);
  const { open, options, dismissedRunId } = useSelector(store, snapshot => snapshot.context);
  const run = useQuery(sessionHistoryCleanupRunOptions(profile)).data ?? null;
  const active = run?.state === "running" ? run : null;
  // A finished run's outcome shows in its own scope until seen; progress shows everywhere.
  const ended = run && !active && run.id !== dismissedRunId && runInScope(run, scope) ? run : null;
  const phase = cleanupPhase(active ?? ended, locale);
  const { count, ...preview } = useCleanupPreview({
    profile,
    scope,
    options,
    enabled: open && phase.kind === "form",
    projectName,
  });
  const { start, stop } = useCleanupRunMutations(profile);

  useRunEndAnnouncement(run, projectName, runId => store.trigger.runSettled({ runId }));

  const setOpen = (next: boolean) => {
    if (next) store.trigger.opened();
    // Only the outcome this dialog showed is seen; another scope's stays for its own list.
    else store.trigger.closed({ finishedRunId: ended?.id ?? null });
  };

  return {
    open,
    setOpen,
    options: active ? runCleanupOptions(active) : options,
    setOptions: next => store.trigger.optionsChanged({ options: next }),
    ...preview,
    impact: active ? undefined : preview.impact,
    phase,
    starting: start.isPending,
    progress: active ? { done: active.done, total: active.total } : null,
    confirm: () => start.mutate(confirmedRequest(options, scope, count)),
    retry: () => {
      if (ended) start.mutate(retryRequest(ended));
    },
    stop: () => stop.mutate(),
  };
}

/**
 * The live count behind the dialog: the daemon's dry run for the current choices. Each check's
 * own count does not depend on the checks, so with none checked the dry run still counts
 * Everything for the range; the preview itself then says to choose something.
 */
function useCleanupPreview({
  profile,
  scope,
  options,
  enabled,
  projectName,
}: {
  profile: string;
  scope: CleanupScope;
  options: CleanupOptions;
  enabled: boolean;
  projectName: (workspaceId: string) => string;
}): Pick<ArchivedCleanupModel, "impact" | "counts" | "counting" | "previewError"> & {
  /** What the dry run counted up to, on the daemon's clock; confirming is fenced to it. */
  count?: CleanupCount;
} {
  const locale = useLocale();

  const unchecked = nothingChecked(options.what);
  const counted = unchecked ? { ...options, what: DEFAULT_CLEANUP_OPTIONS.what } : options;
  const previewable = cleanupPreviewable(counted);
  const preview = useQuery({
    ...sessionHistoryCleanupPreviewOptions(profile, cleanupRequest(counted, scope)),
    enabled: enabled && previewable,
  });
  const plan = previewable ? preview.data : undefined;
  const shown = !unchecked && cleanupPreviewable(options);
  return {
    impact: shown ? plan && cleanupImpactFromPlan(plan, projectName) : EMPTY_CLEANUP_IMPACT,
    counts: plan?.choices,
    counting: previewable && (preview.isFetching || preview.isPlaceholderData),
    previewError: preview.error
      ? errorText(preview.error, m.session_actions_the_count_failed({}, { locale }))
      : null,
    count: plan && {
      archivedBefore: plan.archived_before ?? undefined,
      countedAt: plan.counted_at,
    },
  };
}

/** Starting and stopping the profile's run; each answer becomes the run read at once. */
function useCleanupRunMutations(profile: string) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const runKey = sessionKeys.historyCleanupRun(profile);
  const start = useMutation({
    mutationFn: (request: SessionHistoryCleanupRequest) =>
      startSessionHistoryCleanup(profile, request),
    onSuccess: started => queryClient.setQueryData(runKey, started),
    onError: error => {
      toast.error(
        errorText(error, m.session_actions_couldnt_start_cleaning_up_history({}, { locale }))
      );
      // A 409 means another window or the CLI started one: show its progress.
      void queryClient.invalidateQueries({ queryKey: runKey });
    },
  });
  const stop = useMutation({
    mutationFn: () => stopSessionHistoryCleanup(profile),
    onSuccess: stopped => queryClient.setQueryData(runKey, stopped),
    onError: error =>
      toast.error(
        errorText(error, m.session_actions_couldnt_stop_cleaning_up_history({}, { locale }))
      ),
  });
  return { start, stop };
}

/**
 * Announces how a run this window watched ended: a completed run, and a stopped one with nothing to
 * retry, close the dialog with a toast; a run that kept sessions stays on its outcome, so the
 * dialog lists them and offers Try again on its next open.
 */
function useRunEndAnnouncement(
  run: SessionHistoryCleanupRun | null,
  projectName: (workspaceId: string) => string,
  onSettled: (runId: string) => void
) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const watched = useRef<string | null>(null);
  const announce = useEffectEvent((ended: SessionHistoryCleanupRun) => {
    // Each deleted session also arrives on the catalog stream, but those reads are paced; the
    // lists catch up with the toast at once.
    void queryClient.invalidateQueries({ queryKey: sessionKeys.lists() }, { cancelRefetch: false });
    // Every list watches the profile's run; one id makes their toasts one toast.
    const id = `history-cleanup-${ended.id}`;
    if (ended.state === "completed") {
      // The run's own scope: the list may show another project by the time it ends.
      toast.success(
        deletedSentence(
          ended.deleted,
          ended.all_workspaces
            ? getAllProjects({}, { locale })
            : projectName(ended.workspace_id ?? ""),
          locale
        ),
        { id }
      );
    } else if (ended.state === "stopped") {
      toast.message(stoppedSentence(ended, locale), { id });
    } else {
      toast.error(m.session_actions_some_sessions_werent_deleted({}, { locale }), {
        id,
        description: m.session_actions_open_clean_up_history_to_see_which_and({}, { locale }),
      });
    }
    // Only an outcome with nothing to list or retry closes the dialog.
    if (cleanupPhase(ended, locale).kind === "form") onSettled(ended.id);
  });
  useEffect(() => {
    if (!run) return;
    if (run.state === "running") {
      watched.current = run.id;
      return;
    }
    if (watched.current !== run.id) return;
    watched.current = null;
    announce(run);
  }, [run]);
}
