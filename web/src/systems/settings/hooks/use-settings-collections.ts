import { useWindowQuery } from "@/hooks/use-window-query";
import type { ComputerId } from "@/lib/computer-scope";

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
  return useWindowQuery(settingsProvidersListOptions(options.enabled ?? true));
}

export function useSettingsProvider(name: string, options: QueryEnabledOptions = {}) {
  return useWindowQuery(settingsProviderDetailOptions(name, options.enabled ?? true));
}

export function useSettingsHooks(filter: SettingsHookListFilter = {}) {
  return useWindowQuery(settingsHooksListOptions(filter));
}

export function useHookCatalog(filter: HookCatalogFilter = {}) {
  return useWindowQuery(settingsHookCatalogOptions(filter));
}

export function useSettingsMCPServer(
  name: string,
  filter: SettingsMCPServerGetFilter = {},
  options: MCPQueryOptions = {}
) {
  return useWindowQuery(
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
  return useWindowQuery(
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
  return useWindowQuery(settingsRuntimeMCPInventoryOptions(filter, options.enabled ?? true));
}
