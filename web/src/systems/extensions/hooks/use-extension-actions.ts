import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/extensions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import {
  clearMarketplaceEnableFailures,
  reconcileInstalledExtensionCaches,
} from "@/integrations/tanstack-query/reconcile-installed-extension";

import {
  removeExtension,
  restoreBuiltinExtension,
  setExtensionEnablement,
  setExtensionInputs,
  updateExtension,
} from "../adapters/extensions-api";
import { extensionKeys } from "../lib/query-keys";
import type {
  ExtensionEnablement,
  ExtensionEntry,
  ExtensionInputsState,
  ExtensionInstanceScope,
  ExtensionRestoreResult,
  ExtensionSetInputsRequest,
  ExtensionUpdateRequest,
} from "../types";
import { useExtensionInstanceScope } from "./use-extensions";

export interface ToggleExtensionVariables extends Pick<ExtensionInstanceScope, "workspaceId"> {
  profileName?: string;
  name: string;
  enabled: boolean;
}

export interface UpdateExtensionVariables extends ExtensionInstanceScope {
  scope?: ExtensionUpdateRequest["scope"];
  inputs?: ExtensionUpdateRequest["inputs"];
  name: string;
  allowUnverified?: boolean;
  version?: string;
}

export interface RemoveExtensionVariables extends ExtensionInstanceScope {
  dev: boolean;
  name: string;
  /** Permanent removal of a bundled built-in. It is global, so the scope is not sent with it. */
  permanent?: boolean;
}

export interface ToggleExtensionOptions {
  /**
   * False when the caller reports a failed toggle itself (for example with the daemon's error
   * code), so one attempt never shows two toasts for the same error.
   */
  reportErrors?: boolean;
}

export function useToggleExtension({ reportErrors = true }: ToggleExtensionOptions = {}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const { profileName, workspaceId } = useExtensionInstanceScope();
  return useMutation<
    ExtensionEnablement,
    Error,
    ToggleExtensionVariables,
    { previous?: ExtensionEntry[]; listKey: ReturnType<typeof extensionKeys.list> }
  >({
    mutationFn: ({ name, enabled, profileName: selectedProfile = profileName }) =>
      setExtensionEnablement(name, selectedProfile, enabled),
    onMutate: async ({
      name,
      enabled,
      profileName: selectedProfile = profileName,
      workspaceId: selectedWorkspace = workspaceId,
    }) => {
      const listKey = extensionKeys.list(selectedWorkspace, selectedProfile);
      await queryClient.cancelQueries({ queryKey: listKey });
      const previous = queryClient.getQueryData<ExtensionEntry[]>(listKey);
      queryClient.setQueryData<ExtensionEntry[]>(listKey, current =>
        current?.map(item => (item.name === name ? { ...item, enabled } : item))
      );
      return { previous, listKey };
    },
    onSuccess: (
      _data,
      {
        enabled,
        name,
        profileName: selectedProfile = profileName,
        workspaceId: selectedWorkspace = workspaceId,
      }
    ) => {
      if (enabled) {
        clearMarketplaceEnableFailures(queryClient, {
          name,
          profileName: selectedProfile,
          workspaceId: selectedWorkspace ?? null,
        });
      }
      toast.success(
        enabled
          ? m.extensions_name_enabled_in_selectedprofile({ name, selectedProfile }, { locale })
          : m.extensions_name_disabled_in_selectedprofile({ name, selectedProfile }, { locale })
      );
    },
    onError: (error, _variables, context) => {
      if (context?.previous) queryClient.setQueryData(context.listKey, context.previous);
      if (reportErrors) toast.error(error.message);
    },
    /**
     * Enabling and disabling change which kit resources are live, so the whole extension cache —
     * inventory included — is reconciled, not just the list.
     */
    onSettled: () => reconcileInstalledExtensionCaches(queryClient),
  });
}

/** The selected published installation owns update inputs; dev overlays keep their own lifecycle. */
export function useUpdateExtension() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      name,
      allowUnverified,
      version,
      scope,
      workspaceId,
      profileName,
      inputs,
    }: UpdateExtensionVariables) =>
      updateExtension(name, {
        allow_unverified: allowUnverified === true,
        ...(scope ? { scope } : {}),
        ...(workspaceId ? { workspace_id: workspaceId } : {}),
        ...(profileName ? { profile: profileName } : {}),
        ...(inputs ? { inputs } : {}),
        ...(version ? { version } : {}),
      }),
    onSuccess: (_data, { name, version }) =>
      toast.success(
        version
          ? m.extensions_name_updated_to_v_version({ name, version }, { locale })
          : m.extensions_name_updated({ name }, { locale })
      ),
    onError: error => toast.error(error.message),
    onSettled: () => reconcileInstalledExtensionCaches(queryClient),
  });
}

/** Removes the selected attachment or unlinks its dev overlay using the same instance axes. */
export function useRemoveExtension() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ name, workspaceId, profileName, permanent }: RemoveExtensionVariables) =>
      removeExtension(name, permanent ? { permanent: true } : { workspaceId, profileName }),
    onSuccess: (_data, { dev, name, permanent }) => {
      if (dev) toast.success(m.extensions_name_local_copy_unlinked({ name }, { locale }));
      else if (permanent)
        toast.success(m.extensions_name_removed_permanently({ name }, { locale }));
      else toast.success(m.extensions_name_removed({ name }, { locale }));
    },
    onError: (error: Error) => toast.error(error.message),
    onSettled: () => reconcileInstalledExtensionCaches(queryClient),
  });
}

/**
 * Restores one removed built-in at its bundled version, enabled. A success reconciles the installed
 * and removed lists through the caches a removal reconciles, so the built-in appears in the installed
 * list without a reload. A failure is not toasted: the row that asked shows the daemon's reason.
 */
export function useRestoreBuiltinExtension() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation<ExtensionRestoreResult, Error, string>({
    mutationFn: name => restoreBuiltinExtension(name),
    onSuccess: async result => {
      await reconcileInstalledExtensionCaches(queryClient);
      toast.success(m.extensions_name_restored({ name: result.name }, { locale }));
    },
  });
}

export interface SetExtensionInputsVariables {
  name: string;
  scope: ExtensionInstanceScope;
  inputs: ExtensionSetInputsRequest["inputs"];
}

/**
 * Setup writes one instance. The caller reports the outcome (restart, still missing, field error),
 * so this hook only seeds the fresh setup state and reconciles the installed caches.
 */
export function useSetExtensionInputs() {
  const queryClient = useQueryClient();
  return useMutation<ExtensionInputsState, Error, SetExtensionInputsVariables>({
    mutationFn: ({ name, scope, inputs }) => setExtensionInputs(name, scope, { inputs }),
    onSuccess: async (state, { name, scope }) => {
      await reconcileInstalledExtensionCaches(queryClient);
      queryClient.setQueryData(
        extensionKeys.inputs(name, scope.workspaceId, scope.profileName),
        state
      );
    },
  });
}
