import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";

import { providerNeedsAuth } from "@/systems/model-catalog";
import { useProviders, type ProviderSummary } from "@/systems/providers";

import { cancelFirstTaskRun } from "../adapters/first-task-api";
import {
  firstRunGoals,
  firstTaskBlock,
  isFirstTaskEditable,
  newFirstTaskReads,
  type FirstRunGoal,
} from "../lib/first-run";
import { dashboardKeys } from "../lib/query-keys";
import { firstTaskCatalogOptions, firstTaskRunOptions } from "../lib/query-options";
import type {
  FirstTaskCatalog,
  FirstTaskGoal,
  FirstTaskOption,
  FirstTaskRun,
  FirstTaskScope,
} from "../types";
import {
  firstRunProgressStore,
  firstRunScopeKey,
  useFirstRunProgress,
  type FirstRunTaskRef,
} from "./first-run-progress-store";
import { firstRunViewLogic } from "./first-run-view-store";
import { useFirstTaskStart } from "./use-first-task-start";

export interface FirstRunProvider {
  id: string;
  name: string;
  model: string;
  signedOut: boolean;
}

export interface FirstTaskPreviewModel {
  catalog: FirstTaskCatalog;
  option: FirstTaskOption;
  provider: FirstRunProvider;
  alternates: { id: string; name: string }[];
  /** The last run of this task, when it ended without a result. */
  ended: FirstTaskRun | null;
  changed: boolean;
  newReads: ReadonlySet<string>;
  text: string;
  startError: string | null;
  starting: boolean;
  /** A start or a new preview is on its way. */
  busy: boolean;
  canRun: boolean;
}

export type FirstRunScreen =
  | { kind: "loading" }
  | { kind: "error"; message: string; of: "catalog" | "run"; retry: () => void }
  | { kind: "goals"; goals: FirstRunGoal[]; goal: FirstRunGoal | null }
  | { kind: "preview"; preview: FirstTaskPreviewModel }
  | {
      kind: "output";
      run: FirstTaskRun;
      option: FirstTaskOption | null;
      ref: FirstRunTaskRef;
      provider: FirstRunProvider;
    };

function providerOf(
  inventory: readonly ProviderSummary[],
  id: string,
  model: string
): FirstRunProvider {
  const summary = inventory.find(provider => provider.name === id);
  return {
    id,
    name: summary?.display_name?.trim() || id,
    model,
    signedOut: providerNeedsAuth(summary?.auth_status.state),
  };
}

/** Everything that one first run shows and does. The caller mounts one for each project. */
export function useFirstRun(scope: FirstTaskScope) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const scopeKey = firstRunScopeKey(scope);
  const { run: ref } = useFirstRunProgress(scopeKey);
  const store = useStore(firstRunViewLogic);
  const view = useSelector(store, snapshot => snapshot.context);
  const catalogQuery = useQuery(firstTaskCatalogOptions(scope, locale, view.provider));
  const runQuery = useQuery(firstTaskRunOptions(scope, ref?.id ?? ""));
  const providersQuery = useProviders({ profile: scope.profile });
  const start = useFirstTaskStart(scope, store);
  const cancel = useMutation({
    mutationFn: (id: string) => cancelFirstTaskRun(scope, id),
    onSuccess: run => queryClient.setQueryData(dashboardKeys.firstTaskRun(scope, run.id), run),
  });

  const inventory = providersQuery.data?.providers ?? [];
  const catalog = catalogQuery.data;
  const run = ref ? runQuery.data : undefined;

  const previewOf = (current: FirstTaskCatalog, option: FirstTaskOption): FirstTaskPreviewModel => {
    const provider = providerOf(inventory, current.provider, current.model);
    const busy = view.starting || catalogQuery.isFetching;
    const block = firstTaskBlock({
      catalog: current,
      option,
      signedOut: provider.signedOut,
      text: view.text,
    });
    return {
      catalog: current,
      option,
      provider,
      alternates: current.alternate_providers.map(id => ({
        id,
        name: providerOf(inventory, id, "").name,
      })),
      ended: run?.task_id === option.id && !view.starting ? run : null,
      changed: view.changedFrom !== null && !busy,
      newReads: newFirstTaskReads(option.reads, view.changedFrom),
      text: view.text,
      startError: view.startError,
      starting: view.starting,
      busy,
      canRun: block === null && !busy,
    };
  };

  const resolveScreen = (): FirstRunScreen => {
    if (ref && !run) {
      return runQuery.isError
        ? {
            kind: "error",
            of: "run",
            message: runQuery.error.message,
            retry: () => void runQuery.refetch(),
          }
        : { kind: "loading" };
    }
    if (ref && run && !isFirstTaskEditable(run.state)) {
      return {
        kind: "output",
        run,
        ref,
        option: catalog?.tasks.find(task => task.id === run.task_id) ?? null,
        provider: providerOf(inventory, run.provider, run.model),
      };
    }
    if (!catalog) {
      return catalogQuery.isError
        ? {
            kind: "error",
            of: "catalog",
            message: catalogQuery.error.message,
            retry: () => void catalogQuery.refetch(),
          }
        : { kind: "loading" };
    }
    const taskId = view.taskId ?? run?.task_id;
    const option = catalog.tasks.find(task => task.id === taskId);
    if (option) return { kind: "preview", preview: previewOf(catalog, option) };
    const goals = firstRunGoals(catalog.tasks);
    return { kind: "goals", goals, goal: goals.find(goal => goal.id === view.goal) ?? null };
  };

  return {
    screen: resolveScreen(),
    canceling: cancel.isPending,
    cancelError: cancel.error?.message ?? null,
    actions: {
      skip: () => firstRunProgressStore.trigger.skipped({ scopeKey }),
      chooseGoal: (goal: FirstTaskGoal) => store.trigger.goalChosen({ goal }),
      openTask: (option: FirstTaskOption) => store.trigger.taskOpened({ taskId: option.id }),
      closeTask: () => {
        store.trigger.taskClosed();
        if (ref) firstRunProgressStore.trigger.runClosed({ scopeKey });
      },
      changeText: (text: string) => store.trigger.textChanged({ text }),
      chooseProvider: (provider: string) => store.trigger.providerChosen({ provider }),
      checkAgain: () => void catalogQuery.refetch(),
      start,
      cancel: (id: string) => {
        if (!cancel.isPending) cancel.mutate(id);
      },
    },
  };
}

export type FirstRunActions = ReturnType<typeof useFirstRun>["actions"];
