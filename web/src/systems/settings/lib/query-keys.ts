import {
  computerQueryKey,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";

import type {
  HookCatalogFilter,
  RestartScope,
  SettingsApplyRecordsFilter,
  SettingsAttentionFilter,
  SettingsCmdPaletteFilter,
  SettingsHookListFilter,
  SettingsMCPServerListFilter,
  SettingsMCPServerGetFilter,
  RuntimeMCPInventoryFilter,
  SettingsPersonaFilter,
  SettingsSectionName,
  SettingsSectionSlug,
  SettingsSkillsFilter,
} from "../types";

function normalizeText(value?: string | null): string {
  if (value == null) {
    return "";
  }

  const trimmed = value.trim();
  return trimmed;
}

export type SettingsSectionKey = SettingsSectionName | SettingsSectionSlug;

export function settingsKeysFor(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const all = computerQueryKey(normalizeComputerId(computerId), "settings");
  const collections = () => [...all, "collection"] as const;
  const projectDeclarationsRoot = () => [...collections(), "project-declarations"] as const;
  const mcpRoot = () => [...collections(), "mcp-servers"] as const;
  const mcpLists = () => [...mcpRoot(), "list"] as const;
  const sections = () => [...all, "section"] as const;
  const section = (name: SettingsSectionKey) => [...sections(), name] as const;
  const restartScheduleRoot = () => [...all, "restart-schedule"] as const;
  const restartReportsRoot = () => [...all, "restart-reports"] as const;

  return {
    all,
    collections,
    hooksRoot: () => [...collections(), "hooks"] as const,
    projectDeclarationsRoot,
    projectDeclarations: (workspaceId: string | null, profile: string) =>
      [...projectDeclarationsRoot(), workspaceId, profile] as const,
    mcpRoot,
    mcpLists,
    sections,
    section,
    restartImpact: (scope: RestartScope) =>
      [...all, "restart-impact", scope.profile ?? "", scope.all_profiles ?? false] as const,
    restartScheduleRoot,
    restartSchedule: (scope: RestartScope) =>
      [...restartScheduleRoot(), scope.profile ?? "", scope.all_profiles ?? false] as const,
    restartReportsRoot,
    restartHistory: (scope: RestartScope) =>
      [
        ...restartReportsRoot(),
        "history",
        scope.profile ?? "",
        scope.all_profiles ?? false,
      ] as const,
    restartReport: (scope: RestartScope, id: string) =>
      [
        ...restartReportsRoot(),
        "report",
        scope.profile ?? "",
        scope.all_profiles ?? false,
        id,
      ] as const,
  };
}

export const settingsKeys = {
  forComputer: settingsKeysFor,
  all: computerQueryKey(LOCAL_COMPUTER_ID, "settings"),

  sections: () => [...settingsKeys.all, "section"] as const,
  section: (section: SettingsSectionKey) => [...settingsKeys.sections(), section] as const,
  personaSection: (filter: SettingsPersonaFilter) =>
    [
      ...settingsKeys.section("persona"),
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
    ] as const,
  windowManagerLayoutsRoot: () => [...settingsKeys.section("window-manager"), "layouts"] as const,
  windowManagerLayoutProfiles: (workspaceId: string, profile: string) =>
    [
      ...settingsKeys.windowManagerLayoutsRoot(),
      "profiles",
      normalizeText(workspaceId),
      normalizeText(profile),
    ] as const,
  windowManagerLayoutReview: (
    workspaceId: string,
    profile: string,
    revision: number,
    fingerprint: string
  ) =>
    [
      ...settingsKeys.windowManagerLayoutsRoot(),
      "review",
      normalizeText(workspaceId),
      normalizeText(profile),
      revision,
      fingerprint,
    ] as const,
  // Scope AND profile are part of the key: one entry serving every profile would
  // show another profile's source list after a lens switch.
  skillsSection: (filter: SettingsSkillsFilter = {}) =>
    [
      ...settingsKeys.section("skills"),
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
      normalizeText(filter.agent_name),
    ] as const,
  // Scope is part of the key: user, profile, and workspace answer differently,
  // so one entry serving all of them would show another scope's setting.
  cmdPaletteSection: (filter: SettingsCmdPaletteFilter = {}) =>
    [
      ...settingsKeys.section("cmd-palette"),
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
    ] as const,
  attentionSection: (filter: SettingsAttentionFilter) =>
    [
      ...settingsKeys.section("attention"),
      filter.scope ?? "",
      normalizeText(filter.profile),
    ] as const,

  rolesStatus: (workspace?: string) =>
    [...settingsKeys.all, "roles-status", ...(workspace ? [workspace] : [])] as const,

  collections: settingsKeysFor().collections,

  providersRoot: () => [...settingsKeys.collections(), "providers"] as const,
  providersList: () => [...settingsKeys.providersRoot(), "list"] as const,
  providerDetail: (name: string) => [...settingsKeys.providersRoot(), "detail", name] as const,

  projectDeclarationsRoot: settingsKeysFor().projectDeclarationsRoot,
  hooksRoot: settingsKeysFor().hooksRoot,
  hooksList: (filter: SettingsHookListFilter = {}) =>
    [
      ...settingsKeys.hooksRoot(),
      "list",
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
    ] as const,
  hooksCatalog: (filter: HookCatalogFilter = {}) =>
    [
      ...settingsKeys.hooksRoot(),
      "catalog",
      normalizeText(filter.workspace),
      normalizeText(filter.agent),
      filter.event ?? "",
      filter.source ?? "",
      filter.mode ?? "",
    ] as const,

  mcpRoot: settingsKeysFor().mcpRoot,
  mcpLists: settingsKeysFor().mcpLists,
  mcpDetail: (name: string, filter: SettingsMCPServerGetFilter = {}, computerId?: ComputerId) =>
    [
      ...settingsKeysFor(computerId).mcpRoot(),
      "detail",
      normalizeText(name),
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
      normalizeText(filter.owner),
    ] as const,
  mcpList: (filter: SettingsMCPServerListFilter = {}, computerId?: ComputerId) =>
    [
      ...settingsKeysFor(computerId).mcpLists(),
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
      ...(filter.status === "live" ? ["live"] : []),
    ] as const,

  // Under `mcpRoot` on purpose: every MCP mutation (approval, copy, runtime switch, manual edits)
  // invalidates the root, so the runtime groups and the CompozyOS list reread together.
  mcpRuntimeInventory: (filter: RuntimeMCPInventoryFilter = {}) =>
    [
      ...settingsKeys.mcpRoot(),
      "runtime-inventory",
      filter.scope ?? "",
      normalizeText(filter.workspace_id),
      normalizeText(filter.profile),
      normalizeText(filter.runtime),
    ] as const,

  restartRoot: () => [...settingsKeys.all, "restart"] as const,
  restartStatus: (operationId: string) => [...settingsKeys.restartRoot(), operationId] as const,
  restartTrigger: () => [...settingsKeys.restartRoot(), "trigger"] as const,

  applyRoot: () => [...settingsKeys.all, "apply"] as const,
  applyRecords: (filter: SettingsApplyRecordsFilter = {}) =>
    [
      ...settingsKeys.applyRoot(),
      "records",
      filter.status ?? "",
      normalizeText(filter.actor),
      filter.limit ?? "",
    ] as const,

  updateStatus: () => [...settingsKeys.all, "update"] as const,
  updateApply: () => [...settingsKeys.all, "update", "apply"] as const,
};
