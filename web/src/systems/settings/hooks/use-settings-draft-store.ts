import { createStore } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useEffect, useRef, type SetStateAction } from "react";

import { useStoreBinding } from "@/hooks/use-store-binding";

export interface SettingsDraftState<T> {
  draft: T | null;
  hasDraft: boolean;
  baseRevision: string | undefined;
  lastAppliedLabel: string | null;
  resetRevision: number;
  draftVersion: number;
}

function createSettingsDraftStore<T>() {
  return createStore({
    context: {
      draft: null,
      hasDraft: false,
      baseRevision: undefined,
      lastAppliedLabel: null,
      resetRevision: 0,
      draftVersion: 0,
    } as SettingsDraftState<T>,
    on: {
      draftChanged: (
        context,
        event: {
          update: SetStateAction<T | null>;
          fallbackDraft: T | null;
          sectionRevision: string | undefined;
        }
      ): SettingsDraftState<T> => {
        const currentDraft = context.hasDraft ? context.draft : event.fallbackDraft;
        const nextDraft =
          typeof event.update === "function"
            ? (event.update as (prev: T | null) => T | null)(currentDraft)
            : event.update;
        const nextVersion = context.draftVersion + 1;
        if (nextDraft === null) {
          return {
            ...context,
            draft: null,
            hasDraft: false,
            baseRevision: undefined,
            draftVersion: nextVersion,
          };
        }
        return {
          ...context,
          draft: nextDraft,
          hasDraft: true,
          baseRevision: context.hasDraft ? context.baseRevision : event.sectionRevision,
          draftVersion: nextVersion,
        };
      },
      baseRevisionPinned: (
        context,
        event: { revision: string | undefined }
      ): SettingsDraftState<T> =>
        context.hasDraft ? { ...context, baseRevision: event.revision } : context,
      saveSucceeded: (
        context,
        event: {
          submittedDraft: T;
          nextRevision?: string;
          label?: string | null;
        }
      ): SettingsDraftState<T> => {
        const lastAppliedLabel = event.label !== undefined ? event.label : context.lastAppliedLabel;
        if (context.hasDraft && context.draft === event.submittedDraft) {
          return {
            ...context,
            draft: null,
            hasDraft: false,
            baseRevision: undefined,
            lastAppliedLabel,
          };
        }
        return {
          ...context,
          baseRevision:
            context.hasDraft && event.nextRevision ? event.nextRevision : context.baseRevision,
          lastAppliedLabel,
        };
      },
      labelUpdated: (context, event: { label: string | null }): SettingsDraftState<T> => ({
        ...context,
        lastAppliedLabel: event.label,
      }),
      draftReset: (context): SettingsDraftState<T> => ({
        ...context,
        draft: null,
        hasDraft: false,
        baseRevision: undefined,
        resetRevision: context.resetRevision + 1,
        draftVersion: context.draftVersion + 1,
      }),
    },
  });
}

/**
 * XState Store-backed draft state for single-section settings pages.
 * Captures the section revision on the first edit, preserves edits made while a
 * save or conflict-recovery refetch is pending, and advances any retained draft's
 * base revision to the saved revision returned by the server.
 */
export function useSettingsDraftStore<T>(
  scopeKey: string,
  fallbackDraft: T | null,
  sectionRevision: string | undefined
) {
  const { store } = useStoreBinding(scopeKey, () => createSettingsDraftStore<T>());
  const activeScopeRef = useRef({ scopeKey, store });
  useEffect(() => {
    activeScopeRef.current = { scopeKey, store };
  }, [scopeKey, store]);
  const state = useSelector(store, snapshot => snapshot.context);
  const draft = state.hasDraft ? state.draft : fallbackDraft;
  const baseRevision = state.hasDraft ? state.baseRevision : sectionRevision;

  return {
    draft,
    baseRevision,
    hasDraft: state.hasDraft,
    lastAppliedLabel: state.lastAppliedLabel,
    resetRevision: state.resetRevision,
    isScopeActive: () =>
      activeScopeRef.current.scopeKey === scopeKey && activeScopeRef.current.store === store,
    readDraft: () => {
      const current = store.getSnapshot().context;
      return current.hasDraft ? current.draft : fallbackDraft;
    },
    readDirtyDraft: () => {
      const current = store.getSnapshot().context;
      return current.hasDraft ? current.draft : null;
    },
    readDraftVersion: () => store.getSnapshot().context.draftVersion,
    readBaseRevision: () => {
      const current = store.getSnapshot().context;
      return current.hasDraft ? current.baseRevision : sectionRevision;
    },
    setDraft: (update: SetStateAction<T | null>) => {
      store.trigger.draftChanged({ update, fallbackDraft, sectionRevision });
    },
    pinBaseRevision: (revision: string | undefined) => {
      store.trigger.baseRevisionPinned({ revision });
    },
    markSaved: (submittedDraft: T, nextRevision?: string, label?: string | null) => {
      store.trigger.saveSucceeded({ submittedDraft, nextRevision, label });
    },
    setLastAppliedLabel: (label: string | null) => {
      store.trigger.labelUpdated({ label });
    },
    resetDraft: () => {
      store.trigger.draftReset();
    },
  };
}
