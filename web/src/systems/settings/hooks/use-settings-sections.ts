import { useWindowQuery } from "@/hooks/use-window-query";
import { hashKey, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { useWorkspaces, workspaceKeys, type WorkspacePayload } from "@/systems/workspace";

import {
  settingsAttentionOptions,
  settingsAutomationOptions,
  settingsApplyRecordsOptions,
  settingsGeneralOptions,
  settingsPersonaOptions,
  settingsHooksExtensionsOptions,
  settingsObservabilityOptions,
  settingsRolesOptions,
  settingsRolesStatusOptions,
  settingsShellOptions,
  settingsSkillsOptions,
  settingsUpdateOptions,
} from "../lib/query-options";
import type {
  SettingsApplyRecordsFilter,
  SettingsAttentionFilter,
  SettingsPersonaFilter,
  SettingsSkillsFilter,
} from "../types";

export function useSettingsGeneral() {
  return useWindowQuery(settingsGeneralOptions());
}

export function useSettingsPersona(filter: SettingsPersonaFilter) {
  return useWindowQuery(settingsPersonaOptions(filter));
}

export function useSettingsUpdate(restingInterval?: number) {
  return useWindowQuery(settingsUpdateOptions(restingInterval));
}

export function useSettingsApplyRecords(filter: SettingsApplyRecordsFilter = {}) {
  return useWindowQuery(settingsApplyRecordsOptions(filter));
}

export function useRolesStatus(workspace?: string, enabled = true) {
  return useWindowQuery({ ...settingsRolesStatusOptions(workspace), enabled });
}

export function useSettingsRoles() {
  return useWindowQuery(settingsRolesOptions());
}

export function useSettingsSkills(filter: SettingsSkillsFilter = {}) {
  return useWindowQuery(settingsSkillsOptions(filter));
}

export function useSettingsAutomation(computerId?: string) {
  return useWindowQuery(settingsAutomationOptions(computerId));
}

export function useSettingsAttention(filter: SettingsAttentionFilter) {
  const queryClient = useQueryClient();
  const query = useWindowQuery(settingsAttentionOptions(filter));
  const { scope, profile } = filter;
  // Keeps the catalog observed for the reconcile subscription below; the render
  // reads none of it, so no catalog refresh re-renders the attention surfaces.
  useWorkspaces({ notifyOnChangeProps: [] });

  useEffect(() => {
    const workspaceKey = workspaceKeys.list();
    const workspaceHash = hashKey(workspaceKey);
    const attentionKey = settingsAttentionOptions({ scope, profile }).queryKey;
    const reconcile = () => {
      const workspaces = queryClient.getQueryData<WorkspacePayload[]>(workspaceKey);
      const mutes = queryClient.getQueryData(attentionKey)?.config.muted_workspaces;
      if (!workspaces || !mutes?.length) return;
      const registered = new Set(workspaces.map(workspace => workspace.id));
      if (mutes.some(id => !registered.has(id))) {
        void queryClient.invalidateQueries(
          { queryKey: attentionKey, exact: true },
          { cancelRefetch: false }
        );
      }
    };
    const unsubscribe = queryClient.getQueryCache().subscribe(event => {
      if (
        event.type === "updated" &&
        event.action.type === "success" &&
        event.query.queryHash === workspaceHash
      ) {
        reconcile();
      }
    });
    reconcile();
    return unsubscribe;
  }, [queryClient, scope, profile]);

  return query;
}

export function useSettingsShell() {
  return useWindowQuery(settingsShellOptions());
}

export function useSettingsObservability() {
  return useWindowQuery(settingsObservabilityOptions());
}

export function useSettingsHooksExtensions() {
  return useWindowQuery(settingsHooksExtensionsOptions());
}
