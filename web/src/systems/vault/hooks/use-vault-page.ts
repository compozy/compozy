import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import type { ListingViewMode } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { normalizeListingSearchValue } from "@/lib/listing-search";
import { useCredentialSupport } from "@/systems/credentials";
import {
  normalizeVaultPrefixForNamespace,
  type VaultNamespaceFilter,
  type VaultRouteSearch,
  type VaultTab,
} from "../lib/vault-route-search";
import type { VaultSecret } from "../types";
import { useVaultSecrets } from "./use-vault";
import { usePutVaultSecret } from "./use-vault-actions";
import {
  useVaultDelete,
  useVaultEditor,
  useVaultInspect,
  useVaultLastActionToast,
  useVaultPageFlow,
  useVaultRouteSelection,
  type VaultSearchUpdater,
} from "./use-vault-page-actions";
import {
  findVaultSecret,
  vaultErrorMessage,
  vaultFilterFor,
  vaultSelectionError,
} from "./vault-page-model";

export type { VaultDraft, VaultEditorState, VaultLastAction } from "./vault-page-logic";
export { normalizeVaultRef } from "./vault-page-model";

export type VaultDeleteState = { mode: "closed" } | { mode: "open"; secret: VaultSecret };

function vaultSearchSetters(updateSearch: VaultSearchUpdater) {
  return {
    setNamespace: (next: VaultNamespaceFilter) => {
      const namespace = next === "all" ? undefined : next;
      updateSearch(current => ({
        ...current,
        q: normalizeVaultPrefixForNamespace(current.q, namespace),
        namespace,
      }));
    },
    setPrefix: (next: string) =>
      updateSearch(current => ({ ...current, q: normalizeListingSearchValue(next) })),
    setTab: (next: VaultTab) =>
      updateSearch(current => ({
        ...current,
        ref: undefined,
        tab: next === "secrets" ? undefined : next,
      })),
    setView: (next: ListingViewMode) =>
      updateSearch(current => ({ ...current, view: next === "rows" ? undefined : next })),
  };
}

/** Vault is only the secrets on a computer without credential approval. */
function useVaultTab(requested: VaultTab = "secrets") {
  const hasOnePassword = useCredentialSupport(LOCAL_COMPUTER_ID);
  const tab: VaultTab = hasOnePassword ? requested : "secrets";
  return { hasOnePassword, tab };
}

export function useVaultPage(search: VaultRouteSearch = {}) {
  const locale = useLocale();

  const navigate = useNavigate({ from: "/vault" });
  const prefix = search.q ?? "";
  const namespace: VaultNamespaceFilter = search.namespace ?? "all";
  const routeRef = search.ref?.trim() || null;
  const view: ListingViewMode = search.view ?? "rows";
  const vaultTab = useVaultTab(search.tab);
  const pageFlow = useVaultPageFlow();
  const { flow } = pageFlow;

  const filter = vaultFilterFor(namespace, prefix);
  const query = useVaultSecrets(filter);
  // Collision detection and identity resolution must see the whole vault, not
  // only the active namespace/prefix projection. Keep that unbounded read cold
  // until an action actually needs cross-filter truth.
  const inventoryRequired =
    routeRef !== null ||
    flow.editor.mode === "create" ||
    flow.selectedRef !== null ||
    flow.deleteTargetRef !== null;
  const allSecretsQuery = useVaultSecrets({}, { enabled: inventoryRequired });
  const putMutation = usePutVaultSecret();

  const secrets = query.data ?? [];
  const secretInventory = allSecretsQuery.data ?? secrets;
  const selectedSecret = findVaultSecret(secretInventory, flow.selectedRef);
  const deleteTargetSecret = findVaultSecret(secretInventory, flow.deleteTargetRef);
  useVaultLastActionToast(flow.lastAction, pageFlow.pageStore);
  useVaultRouteSelection(routeRef, pageFlow);

  const updateSearch: VaultSearchUpdater = updater => {
    void navigate({
      search: current => updater((current as VaultRouteSearch | undefined) ?? {}),
      to: "/vault",
    });
  };

  const editor = useVaultEditor(pageFlow, putMutation, allSecretsQuery, search.namespace);
  const inspect = useVaultInspect(pageFlow, {
    putMutation,
    selectedSecret,
    deleteTargetOpen: deleteTargetSecret !== null,
    updateSearch,
  });
  const deletion = useVaultDelete(pageFlow, deleteTargetSecret, updateSearch);

  return {
    counts: { total: secrets.length },
    ...deletion,
    ...editor,
    ...inspect,
    ...vaultSearchSetters(updateSearch),
    filter,
    // Typing a prefix keeps the previous rows on screen; a placeholder with none is no answer.
    isLoading: query.isLoading || (query.isPlaceholderData && secrets.length === 0),
    isRefetching: query.isFetching && !query.isLoading && !query.isPlaceholderData,
    namespace,
    prefix,
    queryError: vaultErrorMessage(query.error),
    refetch: query.refetch,
    selectionError: vaultSelectionError(routeRef, allSecretsQuery, selectedSecret, locale),
    secrets,
    selectedSecret,
    ...vaultTab,
    view,
  };
}
