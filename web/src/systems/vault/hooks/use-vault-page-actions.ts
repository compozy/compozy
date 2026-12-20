import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/vault";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useRef } from "react";

import { toast } from "@compozy/ui";

import { vaultSecretTitle } from "../lib/vault-secret-title";
import type { VaultRouteSearch } from "../lib/vault-route-search";
import type { VaultSecret } from "../types";
import { useDeleteVaultSecret, usePutVaultSecret } from "./use-vault-actions";
import { type VaultDraft, type VaultLastAction, vaultPageLogic } from "./vault-page-logic";
import {
  checkVaultEditor,
  emptyVaultDraft,
  normalizeVaultRef,
  vaultErrorMessage,
  vaultPutRequest,
} from "./vault-page-model";

type VaultSearchUpdater = (updater: (current: VaultRouteSearch) => VaultRouteSearch) => void;

function useVaultPageFlow() {
  const pageStore = useStore(vaultPageLogic);
  const flow = useSelector(pageStore, snapshot => snapshot.context);
  return { pageStore, flow };
}

type VaultPageFlowHandle = ReturnType<typeof useVaultPageFlow>;
type VaultPutMutation = ReturnType<typeof usePutVaultSecret>;

/** Announces a finished save/delete once, then clears it from the flow. */
function useVaultLastActionToast(
  lastAction: VaultLastAction | null,
  pageStore: VaultPageFlowHandle["pageStore"]
) {
  useEffect(() => {
    if (!lastAction) return;
    const title = vaultSecretTitle(lastAction.ref);
    if (lastAction.kind === "saved")
      toast.success(m.vault_saved_title({ title }, { locale: getLocale() }));
    else toast.message(m.vault_deleted_title({ title }, { locale: getLocale() }));
    pageStore.trigger.lastActionDismissed();
  }, [lastAction, pageStore]);
}

/** Opens the inspector for a deep-linked ref and closes it when the ref leaves the URL. */
function useVaultRouteSelection(routeRef: string | null, { pageStore, flow }: VaultPageFlowHandle) {
  const previousRouteRef = useRef<string | null | undefined>(undefined);
  useEffect(() => {
    const previous = previousRouteRef.current;
    previousRouteRef.current = routeRef;
    if (routeRef !== null) {
      if (flow.selectedRef !== routeRef) pageStore.trigger.inspectOpened({ ref: routeRef });
      return;
    }
    if (previous !== undefined && previous !== null && flow.selectedRef !== null) {
      pageStore.trigger.inspectClosed();
    }
  }, [flow.selectedRef, pageStore, routeRef]);
}

interface VaultInventoryQuery {
  data?: VaultSecret[];
  error: unknown;
  isFetching: boolean;
  isStale: boolean;
  isSuccess: boolean;
  refetch: () => unknown;
}

function useVaultEditor(
  { pageStore, flow }: VaultPageFlowHandle,
  putMutation: VaultPutMutation,
  inventory: VaultInventoryQuery,
  namespace: VaultRouteSearch["namespace"]
) {
  const locale = useLocale();

  const isCreating = flow.editor.mode === "create";
  const { editorRefExists, editorIsValid } = checkVaultEditor(
    flow.editor,
    inventory.data,
    inventory.isSuccess && !inventory.isStale,
    locale
  );
  // Collision protection needs a fresh inventory, and nothing else refreshes it
  // while the create editor sits open past the stale time: refetch here, or a
  // valid draft would stay unsavable.
  const inventoryNeedsRefresh =
    isCreating && inventory.isSuccess && inventory.isStale && !inventory.isFetching;
  const { refetch } = inventory;
  useEffect(() => {
    if (inventoryNeedsRefresh) void refetch();
  }, [inventoryNeedsRefresh, refetch]);

  const openCreate = () => {
    putMutation.reset();
    pageStore.trigger.createOpened({
      draft: { ...emptyVaultDraft(), ref: namespace ? namespace + "/" : "" },
    });
  };
  const closeEditor = () => {
    if (flow.pendingPutAttempt !== null) return;
    pageStore.trigger.editorDismissed();
    putMutation.reset();
  };
  const updateDraft = (updater: (draft: VaultDraft) => VaultDraft) => {
    if (flow.editor.mode === "create") {
      pageStore.trigger.draftChanged({ draft: updater(flow.editor.draft) });
    }
  };
  const saveEditor = () => {
    if (flow.editor.mode !== "create" || !editorIsValid) return;
    const { draft } = flow.editor;
    const request = vaultPutRequest(normalizeVaultRef(draft.ref), draft.secretValue, draft.kind);
    pageStore.trigger.putRequested({ execute: () => putMutation.mutateAsync(request) });
  };

  return {
    editor: flow.editor,
    editorError: isCreating
      ? (vaultErrorMessage(putMutation.error) ?? vaultErrorMessage(inventory.error))
      : null,
    editorIsSaving: isCreating && flow.pendingPutAttempt !== null,
    editorIsValid,
    editorRefExists,
    openCreate,
    closeEditor,
    updateDraft,
    saveEditor,
  };
}

interface VaultInspectOptions {
  putMutation: VaultPutMutation;
  selectedSecret: VaultSecret | null;
  deleteTargetOpen: boolean;
  updateSearch: VaultSearchUpdater;
}

/** Inspector open/close plus the in-place value replacement for the selected secret. */
function useVaultInspect(
  { pageStore, flow }: VaultPageFlowHandle,
  { putMutation, selectedSecret, deleteTargetOpen, updateSearch }: VaultInspectOptions
) {
  const idle = flow.pendingDeleteAttempt === null && flow.pendingPutAttempt === null;
  const replaceIsValid =
    selectedSecret !== null && flow.replaceValue.trim() !== "" && !deleteTargetOpen && idle;

  const openInspect = (secret: VaultSecret) => {
    putMutation.reset();
    pageStore.trigger.inspectOpened({ ref: secret.ref });
    updateSearch(current => ({ ...current, ref: secret.ref }));
  };
  const closeInspect = () => {
    if (flow.pendingPutAttempt !== null) return;
    pageStore.trigger.inspectClosed();
    putMutation.reset();
    updateSearch(current => ({ ...current, ref: undefined }));
  };
  const replaceSecret = () => {
    if (!selectedSecret || !replaceIsValid) return;
    const request = vaultPutRequest(selectedSecret.ref, flow.replaceValue, selectedSecret.kind);
    pageStore.trigger.putRequested({ execute: () => putMutation.mutateAsync(request) });
  };

  return {
    openInspect,
    closeInspect,
    replaceError: selectedSecret ? vaultErrorMessage(putMutation.error) : null,
    replaceIsPending:
      selectedSecret !== null && flow.pendingPutAttempt !== null && flow.editor.mode === "closed",
    replaceIsValid,
    replaceSecret,
    replaceValue: flow.replaceValue,
    setReplaceValue: (value: string) => pageStore.trigger.replaceValueChanged({ value }),
  };
}

function useVaultDelete(
  { pageStore, flow }: VaultPageFlowHandle,
  target: VaultSecret | null,
  updateSearch: VaultSearchUpdater
) {
  const deleteMutation = useDeleteVaultSecret();

  const openDelete = (secret: VaultSecret) => {
    if (flow.pendingPutAttempt !== null) return;
    deleteMutation.reset();
    pageStore.trigger.deleteOpened({ ref: secret.ref });
  };
  const closeDelete = () => {
    if (flow.pendingDeleteAttempt !== null) return;
    pageStore.trigger.deleteCancelled();
    deleteMutation.reset();
  };
  const confirmDelete = () => {
    if (!flow.deleteTargetRef) return;
    pageStore.trigger.deleteRequested({
      execute: async ref => {
        await deleteMutation.mutateAsync(ref);
        // A deep link to the secret just deleted would reopen it as "not found".
        updateSearch(current =>
          current.ref?.trim() === ref ? { ...current, ref: undefined } : current
        );
      },
    });
  };

  return {
    deleteError: vaultErrorMessage(deleteMutation.error),
    deleteIsPending: flow.pendingDeleteAttempt !== null,
    deleteTarget: target ? { mode: "open" as const, secret: target } : { mode: "closed" as const },
    openDelete,
    closeDelete,
    confirmDelete,
  };
}

export {
  useVaultDelete,
  useVaultEditor,
  useVaultInspect,
  useVaultLastActionToast,
  useVaultPageFlow,
  useVaultRouteSelection,
};
export type { VaultSearchUpdater };
