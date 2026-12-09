import type { ComputerId } from "@/lib/computer-scope";
import { useQuery } from "@tanstack/react-query";

import {
  settingsHookCatalogOptions,
  settingsHooksListOptions,
  settingsMCPServersListOptions,
  settingsMCPServerDetailOptions,
  settingsProviderDetailOptions,
  settingsProvidersListOptions,
  settingsRuntimeMCPInventoryOptions,
} from "../lib/query-options";
import type {
  HookCatalogFilter,
  SettingsHookListFilter,
  SettingsMCPServerListFilter,
  SettingsMCPServerGetFilter,
  RuntimeMCPInventoryFilter,
} from "../types";

interface QueryEnabledOptions {
  enabled?: boolean;
}

interface MCPQueryOptions extends QueryEnabledOptions {
  computerId?: ComputerId;
  refetchInterval?: number;
}

export function useSettingsProviders(options: QueryEnabledOptions = {}) {
  return useQuery(settingsProvidersListOptions(options.enabled ?? true));
}

export function useSettingsProvider(name: string, options: QueryEnabledOptions = {}) {
  return useQuery(settingsProviderDetailOptions(name, options.enabled ?? true));
}

export function useSettingsHooks(filter: SettingsHookListFilter = {}) {
  return useQuery(settingsHooksListOptions(filter));
}

export function useHookCatalog(filter: HookCatalogFilter = {}) {
  return useQuery(settingsHookCatalogOptions(filter));
}

export function useSettingsMCPServer(
  name: string,
  filter: SettingsMCPServerGetFilter = {},
  options: MCPQueryOptions = {}
) {
  return useQuery(
    settingsMCPServerDetailOptions(
      name,
      filter,
      options.enabled ?? true,
      options.refetchInterval,
      options.computerId
    )
  );
}

export function useSettingsMCPServers(
  filter: SettingsMCPServerListFilter = {},
  options: MCPQueryOptions = {}
) {
  return useQuery(
    settingsMCPServersListOptions(
      filter,
      options.enabled ?? true,
      options.refetchInterval,
      options.computerId
    )
  );
}

export function useRuntimeMCPInventory(
  filter: RuntimeMCPInventoryFilter = {},
  options: QueryEnabledOptions = {}
) {
  return useQuery(settingsRuntimeMCPInventoryOptions(filter, options.enabled ?? true));
}
