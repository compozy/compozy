import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { createClientId } from "@/lib/client-id";

import { FirstTaskApiError, startFirstTask } from "../adapters/first-task-api";
import { dashboardKeys } from "../lib/query-keys";
import type { FirstTaskCatalog, FirstTaskOption, FirstTaskScope } from "../types";
import { firstRunProgressStore, firstRunScopeKey } from "./first-run-progress-store";
import type { firstRunViewLogic } from "./first-run-view-store";

export type FirstRunViewStore = ReturnType<typeof firstRunViewLogic.createStore>;

interface ConfirmedFirstTask {
  attemptKey: string;
  catalog: FirstTaskCatalog;
  option: FirstTaskOption;
  text: string;
}

function startErrorMessage(error: unknown, locale: Locale): string {
  // Without a run to show, the active run belongs to another project of this profile.
  if (error instanceof FirstTaskApiError && error.code === "first_task_running")
    return m.dashboard_first_running_elsewhere({}, { locale });
  return error instanceof Error && error.message.trim() !== ""
    ? error.message
    : m.dashboard_first_failed_to_start({}, { locale });
}

/** The answers of the daemon that refuse a start (`firstTaskError`), with the status of each one. */
const START_REFUSALS: ReadonlyMap<string, number> = new Map([
  ["invalid_first_task", 400],
  ["person_only", 403],
  ["first_task_not_found", 404],
  ["first_task_running", 409],
  ["first_task_preview_changed", 409],
  ["read_only_unsupported", 422],
]);

/**
 * True when the daemon refused the start. Each other answer leaves the result unknown, also one with a
 * code: a gateway can answer in place of the daemon while the run continues.
 */
function isDefiniteRefusal(error: unknown): boolean {
  return (
    error instanceof FirstTaskApiError &&
    error.code !== undefined &&
    START_REFUSALS.get(error.code) === error.status
  );
}

/** Starts the task that the person confirmed. Two clicks give one run. */
export function useFirstTaskStart(scope: FirstTaskScope, store: FirstRunViewStore) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const scopeKey = firstRunScopeKey(scope);

  const mutation = useMutation({
    mutationFn: ({ attemptKey, catalog, option, text }: ConfirmedFirstTask) =>
      startFirstTask(scope.profile, {
        workspace: scope.workspace,
        task_id: option.id,
        preview_id: option.preview_id,
        provider: catalog.provider,
        model: catalog.model,
        locale,
        idempotency_key: attemptKey,
        ...(option.input === "text" ? { input: text } : {}),
      }),
    onSuccess: (run, { option }) => {
      queryClient.setQueryData(dashboardKeys.firstTaskRun(scope, run.id), run);
      firstRunProgressStore.trigger.runStarted({
        scopeKey,
        run: { id: run.id, title: option.title, startedAt: Date.now() },
      });
      store.trigger.started();
    },
    onError: (error, { option }) => {
      const failure = error instanceof FirstTaskApiError ? error : null;
      if (failure?.runId) {
        firstRunProgressStore.trigger.runStarted({ scopeKey, run: { id: failure.runId } });
        store.trigger.started();
        return;
      }
      if (failure?.code === "first_task_preview_changed") {
        store.trigger.previewChanged({ reads: option.reads });
      } else {
        store.trigger.startFailed({
          message: startErrorMessage(error, locale),
          refused: isDefiniteRefusal(error),
        });
      }
      if (failure !== null) {
        void queryClient.invalidateQueries({
          queryKey: dashboardKeys.firstTaskCatalogs(scope),
        });
      }
    },
  });

  return (catalog: FirstTaskCatalog, option: FirstTaskOption) => {
    const { attemptKey, starting, text } = store.getSnapshot().context;
    if (starting) return;
    const key = attemptKey ?? createClientId();
    store.trigger.startRequested({ attemptKey: key });
    mutation.mutate({ attemptKey: key, catalog, option, text });
  };
}
