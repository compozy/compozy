import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useState } from "react";
import { useSelector, useStore } from "@xstate/store-react";

import { SettingsApiError } from "../adapters/settings-api";
import type { ProviderDraft, SettingsProviderEntry } from "../types";
import {
  applyProviderFilters,
  DEFAULT_PROVIDER_FILTERS,
  type ProviderFilterState,
} from "../lib/providers-list-filters";
import {
  emptyProviderDraft,
  providerDraftFromEntry,
  providerDraftIsValid,
  providerDraftToRequest,
} from "../lib/provider-draft";
import { useSettingsProviders } from "./use-settings-collections";
import { useUsageClock } from "@/systems/provider-usage";
import { isProviderEnabled } from "@/systems/providers";
import { useDeleteSettingsProvider, usePutSettingsProvider } from "./use-settings-mutations";
import {
  deriveProviderStateLabel,
  type ProviderStateLabel,
} from "@/systems/settings/lib/provider-state";

import {
  settingsProvidersInspectorLogic,
  type ProviderInspectorState,
} from "./settings-providers-inspector-logic";
import { useSettingsPage } from "./use-settings-page";
import { useSettingsProviderProxy } from "./use-settings-provider-proxy";
import { providerProxyRouteView } from "../lib/provider-proxy-view";

function errorMessage(error: unknown): string | null {
  if (error instanceof SettingsApiError) return error.message;
  if (error instanceof Error) return error.message;
  return null;
}

export type {
  ProviderInspectorState,
  ProviderLastAction,
} from "./settings-providers-inspector-logic";
export type { ProviderDraft };

function isProviderInspectorValid(
  inspector: ProviderInspectorState,
  providers: readonly SettingsProviderEntry[]
): boolean {
  if (inspector.mode !== "edit" && inspector.mode !== "create") return false;
  return providerDraftIsValid(inspector.draft, {
    mode: inspector.mode,
    existingNames: providers.map(provider => provider.name),
  });
}

export function useSettingsProvidersPage() {
  const locale = useLocale();
  const query = useSettingsProviders();
  const proxy = useSettingsProviderProxy();
  const now = useUsageClock();
  const putMutation = usePutSettingsProvider();
  const deleteMutation = useDeleteSettingsProvider();
  const page = useSettingsPage({ currentSlug: "providers" });
  const inspectorStore = useStore(settingsProvidersInspectorLogic);
  const inspectorFlow = useSelector(inspectorStore, snapshot => snapshot.context);
  const [filters, setFilters] = useState<ProviderFilterState>(DEFAULT_PROVIDER_FILTERS);

  const envelope = query.data ?? null;
  const providers = envelope?.providers ?? [];
  const proxyRouteOf = (provider: SettingsProviderEntry) =>
    providerProxyRouteView(proxy.data, provider, now, locale);
  // The counts and the filter agree with the cards, where a route replaces the sign-in state.
  const stateOf = (provider: SettingsProviderEntry) =>
    proxyRouteOf(provider)?.state.label ?? deriveProviderStateLabel(provider);
  const providerStates = providers.map(stateOf);
  const counts = {
    total: providers.length,
    installed: providerStates.filter(state => state === "installed").length,
    binaryMissing: providerStates.filter(state => state === "binary-missing").length,
    needsSetup: providerStates.filter(
      state => state !== "installed" && state !== "binary-missing" && state !== "disabled"
    ).length,
    disabled: providerStates.filter(state => state === "disabled").length,
  };
  const { filteredProviders, disabledProviders } = partitionProviders(
    applyProviderFilters(providers, filters, stateOf),
    filters.statusFilter
  );

  const setStatusFilter = (next: ProviderStateLabel | null) => {
    setFilters(current => ({ ...current, statusFilter: next }));
  };
  const setNameQuery = (next: string) => {
    setFilters(current => ({ ...current, nameQuery: next }));
  };

  const openInspect = (entry: SettingsProviderEntry) => {
    putMutation.reset();
    inspectorStore.trigger.inspectOpened({ entry });
  };
  const openCreate = () => {
    putMutation.reset();
    inspectorStore.trigger.createOpened({ draft: emptyProviderDraft() });
  };
  const switchToEdit = () => {
    const inspector = withLiveInspectedEntry(inspectorFlow.inspector, providers);
    if (inspector.mode === "inspect") {
      inspectorStore.trigger.switchToEdit({
        draft: providerDraftFromEntry(inspector.entry),
        entry: inspector.entry,
      });
    }
  };
  const cancelEdit = () => {
    if (inspectorFlow.pendingSave !== null) return;
    putMutation.reset();
    inspectorStore.trigger.editCancelled();
  };
  const closeInspector = () => {
    if (inspectorFlow.pendingSave !== null) return;
    inspectorStore.trigger.editorDismissed();
    putMutation.reset();
  };
  const updateDraft = (updater: (draft: ProviderDraft) => ProviderDraft) => {
    const inspector = inspectorFlow.inspector;
    if (inspector.mode === "edit" || inspector.mode === "create") {
      inspectorStore.trigger.draftChanged({ draft: updater(inspector.draft) });
    }
  };

  const inspectorIsValid = isProviderInspectorValid(inspectorFlow.inspector, providers);
  const saveInspector = () => {
    const inspector = inspectorFlow.inspector;
    if ((inspector.mode !== "edit" && inspector.mode !== "create") || !inspectorIsValid) return;
    const name = inspector.draft.name.trim();
    const baselineMethod =
      inspector.mode === "edit" ? (inspector.entry.settings.auth_acp_method ?? "") : "";
    const body = providerDraftToRequest(inspector.draft, baselineMethod);
    inspectorStore.trigger.saveRequested({
      execute: () => putMutation.mutateAsync({ name, body }),
      name,
    });
  };
  const openDelete = (entry: SettingsProviderEntry) => {
    deleteMutation.reset();
    inspectorStore.trigger.deleteOpened({ entry });
  };
  const closeDelete = () => {
    if (inspectorFlow.pendingDeleteAttempt !== null) return;
    inspectorStore.trigger.deleteCancelled();
    deleteMutation.reset();
  };
  const confirmDelete = () => {
    if (!inspectorFlow.deleteTarget) return;
    inspectorStore.trigger.deleteRequested({ execute: name => deleteMutation.mutateAsync(name) });
  };

  return {
    isLoading: query.isLoading,
    error: query.error,
    retry: () => void query.refetch(),
    envelope,
    providers,
    filteredProviders,
    disabledProviders,
    proxyRouteOf,
    filters,
    setStatusFilter,
    setNameQuery,
    counts,
    restart: page.restart,
    inspector: withLiveInspectedEntry(inspectorFlow.inspector, providers),
    inspectorIsValid,
    inspectorError:
      inspectorFlow.saveError !== null && typeof inspectorFlow.saveError !== "string"
        ? m.settings_providers_failed_to_save_provider({}, { locale })
        : inspectorFlow.saveError,
    inspectorWarnings: putMutation.data?.warnings,
    inspectorIsSaving: inspectorFlow.pendingSave !== null,
    openInspect,
    openCreate,
    switchToEdit,
    cancelEdit,
    closeInspector,
    updateDraft,
    saveInspector,
    deleteTarget: inspectorFlow.deleteTarget
      ? { mode: "open" as const, entry: inspectorFlow.deleteTarget }
      : { mode: "closed" as const },
    deleteError: errorMessage(deleteMutation.error),
    deleteIsPending: inspectorFlow.pendingDeleteAttempt !== null,
    openDelete,
    closeDelete,
    confirmDelete,
    lastAction: inspectorFlow.lastAction,
    dismissLastAction: () => inspectorStore.trigger.lastActionDismissed(),
  };
}

/**
 * Enabled providers fill the grid; disabled ones go to their own group after it. The "Disabled"
 * status filter is the exception: the grid then holds the disabled set and the group is empty.
 */
function partitionProviders(
  providers: SettingsProviderEntry[],
  statusFilter: ProviderStateLabel | null
): { filteredProviders: SettingsProviderEntry[]; disabledProviders: SettingsProviderEntry[] } {
  if (statusFilter === "disabled") return { filteredProviders: providers, disabledProviders: [] };
  const disabled = (provider: SettingsProviderEntry) => !isProviderEnabled(provider.settings);
  return {
    filteredProviders: providers.filter(provider => !disabled(provider)),
    disabledProviders: providers.filter(disabled),
  };
}

/**
 * The overview reads the inspected provider from the current collection, so a refetch (for
 * example after "Check sign-in") updates the open dialog. The stored entry stays the fallback
 * while the provider is missing from the list.
 */
function withLiveInspectedEntry(
  inspector: ProviderInspectorState,
  providers: readonly SettingsProviderEntry[]
): ProviderInspectorState {
  if (inspector.mode !== "inspect") return inspector;
  const live = providers.find(provider => provider.name === inspector.entry.name);
  return live && live !== inspector.entry ? { ...inspector, entry: live } : inspector;
}
