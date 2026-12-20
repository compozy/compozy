import { getLocale, type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_layout";
import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { useStoreBinding } from "@/hooks/use-store-binding";

import {
  updateWindowManagerSettings,
  WindowManagerSettingsApplyError,
  type WindowManagerSettingsSaveResult,
} from "../adapters/window-manager-layouts-api";
import { isSettingsStaleError, staleErrorCurrentRevision } from "../lib/revision";
import { WINDOW_MANAGER_RANGES } from "../lib/window-manager-config-ranges";
import {
  type WindowManagerConfig,
  type WindowManagerSettingsSection,
  windowManagerKeys,
} from "@/systems/os";

export type WindowManagerConfigEditorPhase =
  | "baseline"
  | "draft"
  | "dirty"
  | "saving"
  | "conflict"
  | "error";

export type WindowManagerConfigProblem =
  | { field: "gaps"; message: string }
  | { field: "historyLimit"; message: string };

interface WindowManagerConfigEditorStoreContext {
  baseline: WindowManagerConfig;
  baselineRevision: string;
  inputRevision: string;
  inputSectionRevision: string | undefined;
  sectionRevision: string | undefined;
  draftBaseRevision: string | undefined;
  hasDraftBaseRevision: boolean;
  draft: WindowManagerConfig;
  draftRevision: number;
  error: Error | null;
  result: WindowManagerSettingsSaveResult | null;
  operation: number;
  phase: WindowManagerConfigEditorPhase;
}

interface WindowManagerConfigEditorStoreInput {
  baseline: WindowManagerConfig;
  sectionRevision?: string;
  previous?: WindowManagerConfigEditorStoreContext;
}

type WindowManagerConfigEditorStoreEvents = {
  draftChanged: { draft: WindowManagerConfig };
  resetRequested: {};
  saveFailed: { error: Error; operation: number; revision: string; draftRevision: number };
  saveRequested: {
    execute: (
      draft: WindowManagerConfig,
      expectedRevision: string | undefined
    ) => Promise<WindowManagerSettingsSaveResult>;
    expectedRevisionOverride?: string;
  };
  saveSucceeded: {
    operation: number;
    revision: string;
    draftRevision: number;
    result: WindowManagerSettingsSaveResult;
  };
};

/** Track behavior changes independently of separately edited shortcut maps. */
function configRevision(config: WindowManagerConfig): string {
  const {
    shortcuts: _shortcuts,
    globalShortcuts: _globalShortcuts,
    shortcutDefaults: _defaults,
    effectiveShortcuts: _effective,
    ...behavior
  } = config;
  return JSON.stringify(behavior);
}

/** Fence asynchronous results against the canonical baseline that started the save. */
function isCurrentConfig(
  context: WindowManagerConfigEditorStoreContext,
  revision: string
): boolean {
  return context.baselineRevision === revision;
}

/** Recognize the transport conflict status without replacing the original error. */
function isConflictError(error: Error): boolean {
  return Reflect.get(error, "status") === 409;
}

/** Create independent baseline and draft snapshots for a newly loaded configuration. */
function initialConfigEditorContext(
  baseline: WindowManagerConfig,
  sectionRevision?: string
): WindowManagerConfigEditorStoreContext {
  return {
    baseline: structuredClone(baseline),
    baselineRevision: configRevision(baseline),
    inputRevision: configRevision(baseline),
    inputSectionRevision: sectionRevision,
    sectionRevision,
    draftBaseRevision: undefined,
    hasDraftBaseRevision: false,
    draft: structuredClone(baseline),
    draftRevision: 0,
    error: null,
    result: null,
    operation: 0,
    phase: "baseline",
  };
}

/** Adopt a new server baseline while preserving an existing behavior draft and its base revision. */
function reconcileConfigEditorContext(
  previous: WindowManagerConfigEditorStoreContext,
  baseline: WindowManagerConfig,
  sectionRevision?: string
): WindowManagerConfigEditorStoreContext {
  const revision = configRevision(baseline);
  if (revision === previous.inputRevision && sectionRevision === previous.inputSectionRevision) {
    return previous;
  }
  const clean = configRevision(previous.draft) === previous.baselineRevision;
  const draft = clean ? structuredClone(baseline) : previous.draft;
  const nextClean = configRevision(draft) === revision;
  return {
    ...previous,
    baseline: structuredClone(baseline),
    baselineRevision: revision,
    inputRevision: revision,
    inputSectionRevision: sectionRevision,
    sectionRevision,
    draftBaseRevision: nextClean ? undefined : previous.draftBaseRevision,
    hasDraftBaseRevision: nextClean ? false : previous.hasDraftBaseRevision,
    draft,
    draftRevision: previous.draftRevision + 1,
    error: previous.error,
    phase: nextClean ? "baseline" : "dirty",
  };
}

export const windowManagerConfigEditorLogic = createStoreLogic<
  WindowManagerConfigEditorStoreContext,
  WindowManagerConfigEditorStoreEvents,
  never,
  WindowManagerConfigEditorStoreInput
>({
  context: input =>
    input.previous
      ? reconcileConfigEditorContext(input.previous, input.baseline, input.sectionRevision)
      : initialConfigEditorContext(input.baseline, input.sectionRevision),
  on: {
    draftChanged: (context, event: { draft: WindowManagerConfig }) => ({
      ...context,
      draft: event.draft,
      draftBaseRevision: context.hasDraftBaseRevision
        ? context.draftBaseRevision
        : context.sectionRevision,
      hasDraftBaseRevision: true,
      draftRevision: context.draftRevision + 1,
      error: null,
      result: null,
      phase: context.phase === "saving" ? "saving" : "dirty",
    }),
    resetRequested: context => ({
      ...context,
      draft: structuredClone(context.baseline),
      draftBaseRevision: undefined,
      hasDraftBaseRevision: false,
      draftRevision: context.draftRevision + 1,
      error: null,
      result: null,
      phase: "baseline",
    }),
    saveFailed: (
      context,
      event: { error: Error; operation: number; revision: string; draftRevision: number }
    ) => {
      if (context.operation !== event.operation || !isCurrentConfig(context, event.revision))
        return;
      const saved =
        event.error instanceof WindowManagerSettingsApplyError ? event.error.result : null;
      const nextContext = saved
        ? {
            ...context,
            baseline: structuredClone(saved.config),
            baselineRevision: configRevision(saved.config),
            sectionRevision: saved.revision ?? context.sectionRevision,
            draftBaseRevision: undefined,
            hasDraftBaseRevision: false,
            result: saved,
          }
        : context;
      if (context.draftRevision !== event.draftRevision) {
        return { ...nextContext, phase: "dirty" };
      }
      return {
        ...nextContext,
        error: event.error,
        phase: isConflictError(event.error) ? "conflict" : "error",
      };
    },
    saveRequested: (context, event, enqueue) => {
      if (context.phase === "saving") return;
      const draft = structuredClone(context.draft);
      const draftRevision = context.draftRevision;
      const operation = context.operation + 1;
      const revision = context.baselineRevision;
      const expectedRevision =
        event.expectedRevisionOverride ??
        (context.hasDraftBaseRevision ? context.draftBaseRevision : context.sectionRevision);
      enqueue.effect(async ({ trigger }) => {
        try {
          const result = await event.execute(draft, expectedRevision);
          trigger.saveSucceeded({ draftRevision, operation, revision, result });
        } catch (cause) {
          const error =
            cause instanceof Error
              ? cause
              : new Error(
                  m.settings_layout_unable_to_save_window_manager_settings(
                    {},
                    { locale: getLocale() }
                  )
                );
          trigger.saveFailed({ draftRevision, error, operation, revision });
        }
      });
      return { ...context, error: null, result: null, operation, phase: "saving" };
    },
    saveSucceeded: (
      context,
      event: {
        operation: number;
        revision: string;
        draftRevision: number;
        result: WindowManagerSettingsSaveResult;
      }
    ) => {
      if (context.operation !== event.operation || !isCurrentConfig(context, event.revision))
        return;
      const cleanAfter = context.draftRevision === event.draftRevision;
      const nextSectionRevision = event.result.revision ?? context.sectionRevision;
      return {
        ...context,
        baseline: structuredClone(event.result.config),
        baselineRevision: configRevision(event.result.config),
        sectionRevision: nextSectionRevision,
        draftBaseRevision: cleanAfter ? undefined : nextSectionRevision,
        hasDraftBaseRevision: !cleanAfter,
        draft: cleanAfter ? structuredClone(event.result.config) : context.draft,
        error: null,
        result: event.result,
        phase: cleanAfter ? "baseline" : "dirty",
      };
    },
  },
});

/** Accept finite values within the inclusive limits, including valid zero spacing. */
function inRange(value: number, range: { min: number; max: number }): boolean {
  return Number.isInteger(value) && value >= range.min && value <= range.max;
}

/** Validate editable behavior before submitting a full configuration to the daemon. */
function collectProblems(
  config: WindowManagerConfig,
  locale: Locale = getLocale()
): WindowManagerConfigProblem[] {
  const problems: WindowManagerConfigProblem[] = [];
  const ranges = WINDOW_MANAGER_RANGES;
  if (!Object.values(config.gaps).every(gap => inRange(gap, ranges.gap))) {
    problems.push({
      field: "gaps",
      message: m.settings_layout_gaps_run_from_min_to_max_pixels(
        {
          min: ranges.gap.min,
          max: ranges.gap.max,
        },
        { locale }
      ),
    });
  }
  if (!inRange(config.historyLimit, ranges.historyLimit)) {
    problems.push({
      field: "historyLimit",
      message: m.settings_layout_layout_history_runs_from_min_to_max_steps(
        {
          min: ranges.historyLimit.min,
          max: ranges.historyLimit.max,
        },
        { locale }
      ),
    });
  }
  return problems;
}

async function resolveGlobalWindowManagerRevision(
  queryClient: ReturnType<typeof useQueryClient>,
  refetchGlobalRevision: (() => Promise<string | undefined>) | undefined,
  fallbackRevision: string | undefined,
  sectionRevision: string | undefined
): Promise<string | undefined> {
  if (refetchGlobalRevision) {
    const refreshed = (await refetchGlobalRevision())?.trim();
    if (refreshed) return refreshed;
  } else {
    // Only inspect global (user-scope) window-manager config queries — workspace
    // shortcut queries hold a different scope revision and must not be reused here.
    await queryClient.refetchQueries({ queryKey: windowManagerKeys.globalConfigs() });
    const queries = queryClient.getQueriesData<WindowManagerSettingsSection>({
      queryKey: windowManagerKeys.globalConfigs(),
    });
    const latestRevision = queries
      .map(([, data]) => data?.revision?.trim())
      .find((rev): rev is string => Boolean(rev));
    if (latestRevision) return latestRevision;
  }
  return fallbackRevision ?? sectionRevision;
}

/** Expose a retryable, single-flight behavior draft with canonical persistence and apply outcomes. */
export function useWindowManagerConfigEditor(
  baseline: WindowManagerConfig,
  sectionRevision?: string,
  refetchGlobalRevision?: () => Promise<string | undefined>
) {
  const locale = useLocale();

  const baselineRevision = configRevision(baseline);
  const bindingKey = `${baselineRevision}:${sectionRevision ?? ""}`;
  const { store } = useStoreBinding(
    bindingKey,
    () => windowManagerConfigEditorLogic.createStore({ baseline, sectionRevision }),
    previous =>
      windowManagerConfigEditorLogic.createStore({
        baseline,
        sectionRevision,
        previous: previous.getSnapshot().context,
      }),
    current => {
      const previousContext = current.store.getSnapshot().context;
      return (
        previousContext.phase !== "saving" &&
        (previousContext.inputRevision !== baselineRevision ||
          previousContext.inputSectionRevision !== sectionRevision)
      );
    }
  );
  const storeRef = useRef(store);
  useEffect(() => {
    storeRef.current = store;
  }, [store]);
  const context = useSelector(store, snapshot => snapshot.context);
  const queryClient = useQueryClient();

  const saveMutation = useMutation({
    mutationFn: async (input: { draft: WindowManagerConfig; expectedRevision?: string }) => {
      return input.expectedRevision !== undefined
        ? updateWindowManagerSettings(input.draft, undefined, input.expectedRevision)
        : updateWindowManagerSettings(input.draft);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: windowManagerKeys.configs() });
    },
  });
  const dirty = configRevision(context.draft) !== context.baselineRevision;
  const problems = collectProblems(context.draft, locale);
  const setDraft = (
    next: WindowManagerConfig | ((current: WindowManagerConfig) => WindowManagerConfig)
  ) => {
    const draft = typeof next === "function" ? next(context.draft) : next;
    storeRef.current.trigger.draftChanged({ draft });
  };
  const submitSave = (expectedRevisionOverride?: string) =>
    storeRef.current.trigger.saveRequested({
      expectedRevisionOverride,
      execute: async (draft, expectedRevision) => {
        return saveMutation.mutateAsync({ draft, expectedRevision });
      },
    });

  return {
    canSave:
      (dirty || context.error !== null) && problems.length === 0 && context.phase !== "saving",
    dirty,
    draft: context.draft,
    error: context.error,
    isConflict: isSettingsStaleError(context.error) || context.phase === "conflict",
    result: context.result,
    phase: context.phase,
    problems,
    reset: () => store.trigger.resetRequested(),
    reloadLatest: () => {
      store.trigger.resetRequested();
      void queryClient.invalidateQueries({ queryKey: windowManagerKeys.configs() });
    },
    reapply: () => {
      const clickedDraft = storeRef.current.getSnapshot().context.draft;
      const fallbackRevision = staleErrorCurrentRevision(context.error);
      void resolveGlobalWindowManagerRevision(
        queryClient,
        refetchGlobalRevision,
        fallbackRevision,
        sectionRevision
      ).then(nextRevision => {
        if (storeRef.current.getSnapshot().context.draft !== clickedDraft) return;
        submitSave(nextRevision);
      });
    },
    save: () => submitSave(),
    setDraft,
  };
}

export type WindowManagerConfigEditorModel = ReturnType<typeof useWindowManagerConfigEditor>;
