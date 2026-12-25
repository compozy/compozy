import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useEffect, useState } from "react";

import { SettingsApiError, type SettingsErrorDetail } from "../adapters/settings-api-error";
import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import {
  addSkillSourceEntry,
  removeSkillSourceEntry,
  toggleSkillSourcePreset,
  validateSkillSourceEntry,
  type SkillSourceEntryError,
} from "../lib/skill-source-draft";
import {
  sameSourcesConfig,
  sameStringList,
  skillsSourcesConfig,
} from "../lib/settings-skills-save";
import { groupSkillSources, type SkillSourceGroups } from "../lib/skill-sources-view";
import type {
  SettingsSkillsSection,
  SettingsSkillSourceInherits,
  SettingsUpdateSkillsRequest,
  SettingsUpdateSkillsFilter,
} from "../types";
import { useUpdateSettingsSkills } from "./use-settings-mutations";
import type { SkillsDraftUpdate } from "./settings-skills-draft-logic";

type SkillsConfig = SettingsSkillsSection["config"];
export type SkillSourceKey = "sources" | "custom_sources";

const SOURCE_KEYS = ["sources", "custom_sources"] as const;
const NO_INHERITANCE: SettingsSkillSourceInherits = { sources: false, custom_sources: false };
const NOTHING_ARMED: Record<SkillSourceKey, boolean> = { sources: false, custom_sources: false };

export interface SkillSourceKeyPosture {
  key: SkillSourceKey;
  inherited: boolean;
  /** True once this workspace owns the key — already saved, or about to be. */
  armed: boolean;
}

export interface SettingsSkillSourcesModel {
  groups: SkillSourceGroups;
  enabledPresets: readonly string[];
  customEntries: readonly string[];
  /** Agent and repository-profile projections read source policy but never write it. */
  readOnly: boolean;
  readOnlyReason: "agent" | "repository-profile" | null;
  /** Per-key inheritance, at workspace scope only. */
  postures: SkillSourceKeyPosture[] | null;
  isDirty: boolean;
  isSaving: boolean;
  isConflict?: boolean;
  saveError: string | null;
  saveErrorCode: string | null;
  lastLabel: string | null;
  togglePreset: (slug: string, enabled: boolean) => void;
  addCustom: (path: string) => void;
  removeCustom: (path: string) => void;
  validateEntry: (entry: string) => SkillSourceEntryError | null;
  customize: (key: SkillSourceKey) => void;
  restoreInherited: (key: SkillSourceKey) => void;
  inheritPendingKey: SkillSourceKey | null;
  inheritError: string | null;
  save: () => void;
  reset: () => void;
  reloadLatest?: () => void;
  reapply?: () => void;
}

interface SettingsSkillSourcesInput {
  envelope: SettingsSkillsSection | null;
  draft: SkillsConfig | null;
  readDraft?: () => SkillsConfig | null;
  readSourcesVersion?: () => number;
  onSourcesTouched?: () => void;
  isScopeActive?: () => boolean;
  expectedRevision?: string;
  filter: SettingsUpdateSkillsFilter;
  /** Identity of the scope being edited; arming resets when it changes. */
  scopeKey: string;
  isSaving: boolean;
  lastLabel: string | null;
  onDraftChange: (update: SkillsDraftUpdate) => void;
  onRefetch?: () => Promise<{ data?: SettingsSkillsSection; isError?: boolean }>;
  onSaveRequested: (input: {
    baseline: SkillsConfig;
    execute: () => Promise<unknown>;
    label: string;
    submittedRevision?: string;
  }) => void;
}

interface ArmState {
  scopeKey: string;
  keys: Record<SkillSourceKey, boolean>;
}

function errorMessage(error: unknown): string | null {
  return error instanceof Error ? error.message : null;
}

function errorDetail(error: unknown): SettingsErrorDetail | undefined {
  return error instanceof SettingsApiError ? error.detail : undefined;
}

function pendingInheritKey(override: unknown): SkillSourceKey | null {
  if (override == null || typeof override !== "object") return null;
  for (const key of SOURCE_KEYS) {
    if (Reflect.get(override, key) === null) return key;
  }
  return null;
}

/**
 * Source policy for one scope.
 *
 * At user and profile scope a save writes the full config. At workspace scope it
 * writes the presence-aware override: a key this workspace never claimed stays
 * absent from the body, so the daemon leaves it inheriting. Returning a key to
 * inheritance is its own immediate action rather than a drafted state, because a
 * drafted "inherit" would have to display a parent value nobody has reported yet.
 */
export function useSettingsSkillSources(
  input: SettingsSkillSourcesInput
): SettingsSkillSourcesModel {
  const locale = useLocale();

  const { envelope, draft, filter, scopeKey } = input;
  const workspaceScope = envelope?.scope === "workspace";
  const repositoryProfileScope =
    filter.scope === "profile" && typeof filter.workspace_id === "string";
  const readOnlyReason =
    envelope?.scope === "agent"
      ? ("agent" as const)
      : repositoryProfileScope
        ? ("repository-profile" as const)
        : null;
  const readOnly = readOnlyReason !== null;
  const sourcesMutation = useUpdateSettingsSkills();
  const inheritMutation = useUpdateSettingsSkills();
  const resetSourcesMutation = sourcesMutation.reset;
  const resetInheritMutation = inheritMutation.reset;
  const [armState, setArmState] = useState<ArmState>({ scopeKey, keys: NOTHING_ARMED });
  const armed = armState.scopeKey === scopeKey ? armState.keys : NOTHING_ARMED;

  useEffect(() => {
    resetSourcesMutation();
    resetInheritMutation();
  }, [scopeKey, resetSourcesMutation, resetInheritMutation]);

  const inherits = envelope?.inherits ?? NO_INHERITANCE;
  const baseline = envelope?.config ?? null;
  const isDirty = baseline !== null && draft !== null && !sameSourcesConfig(baseline, draft);

  const postures: SkillSourceKeyPosture[] | null =
    workspaceScope && baseline !== null && draft !== null
      ? SOURCE_KEYS.map(key => ({
          key,
          inherited: inherits[key],
          armed: !inherits[key] || armed[key] || !sameStringList(baseline[key], draft[key]),
        }))
      : null;

  const setArmed = (key: SkillSourceKey, value: boolean) => {
    setArmState(current => {
      const keys = current.scopeKey === scopeKey ? current.keys : NOTHING_ARMED;
      return { scopeKey, keys: { ...keys, [key]: value } };
    });
  };

  const editDraft = (key: SkillSourceKey, next: string[]) => {
    if (readOnly || draft === null) return;
    if (workspaceScope) setArmed(key, true);
    input.onDraftChange({ ...draft, [key]: next });
  };

  const submitFullConfig = (expectedRevision: string | undefined, latestConfig?: SkillsConfig) => {
    const activeDraft = input.readDraft ? input.readDraft() : draft;
    const serverConfig = latestConfig ?? baseline;
    if (serverConfig === null || activeDraft === null) return;
    const config = skillsSourcesConfig(serverConfig, activeDraft);
    input.onSaveRequested({
      baseline: config,
      execute: () =>
        sourcesMutation.mutateAsync({
          body: withExpectedRevision({ config }, expectedRevision),
          filter,
        }),
      label: m.settings_forms_saved_applied_immediately({}, { locale }),
      submittedRevision: expectedRevision,
    });
  };

  const submitWorkspaceOverride = (
    expectedRevision: string | undefined,
    latestConfig?: SkillsConfig
  ) => {
    const activeDraft = input.readDraft ? input.readDraft() : draft;
    const serverConfig = latestConfig ?? baseline;
    if (serverConfig === null || activeDraft === null) return;
    const override: NonNullable<SettingsUpdateSkillsRequest["override"]> = {};
    for (const posture of postures ?? []) {
      if (posture.armed) override[posture.key] = [...activeDraft[posture.key]];
    }
    if (Object.keys(override).length === 0) return;
    const savedBaseline: SkillsConfig = {
      ...serverConfig,
      sources: override.sources ? [...override.sources] : [...serverConfig.sources],
      custom_sources: override.custom_sources
        ? [...override.custom_sources]
        : [...serverConfig.custom_sources],
    };
    input.onSaveRequested({
      baseline: savedBaseline,
      execute: () =>
        sourcesMutation.mutateAsync({
          body: withExpectedRevision({ override }, expectedRevision),
          filter,
        }),
      label: m.settings_forms_saved_applied_immediately({}, { locale }),
      submittedRevision: expectedRevision,
    });
  };

  const submitSave = (expectedRevision: string | undefined, latestConfig?: SkillsConfig) => {
    if (workspaceScope) submitWorkspaceOverride(expectedRevision, latestConfig);
    else submitFullConfig(expectedRevision, latestConfig);
  };

  const restoreInherited = (key: SkillSourceKey) => {
    if (envelope === null || readOnly || !workspaceScope || inheritMutation.isPending) return;
    void inheritMutation
      .mutateAsync({
        body: withExpectedRevision({ override: { [key]: null } }, envelope.revision),
        filter,
      })
      .then(() => setArmed(key, false))
      .catch(() => {
        // The mutation's error state carries the failure; nothing was applied.
      });
  };

  const saveDetail = errorDetail(sourcesMutation.error);
  const measuredGroups = groupSkillSources(
    envelope?.sources ?? [],
    envelope?.runtime_available ?? false,
    locale
  );
  const enabledPresets = new Set(draft?.sources ?? []);
  const customEntries = new Set(draft?.custom_sources ?? []);
  const groups: SkillSourceGroups = {
    presets: measuredGroups.presets.map(source =>
      source.alwaysOn ? source : { ...source, enabled: enabledPresets.has(source.slug) }
    ),
    custom: measuredGroups.custom.filter(
      source => source.path !== null && customEntries.has(source.path)
    ),
  };
  return {
    groups,
    enabledPresets: draft?.sources ?? [],
    customEntries: draft?.custom_sources ?? [],
    readOnly,
    readOnlyReason,
    postures,
    isDirty,
    isSaving: input.isSaving,
    isConflict: isSettingsStaleError(sourcesMutation.error),
    saveError: saveDetail?.message ?? errorMessage(sourcesMutation.error),
    saveErrorCode: saveDetail?.code ?? null,
    lastLabel: input.lastLabel,
    togglePreset: (slug, enabled) =>
      editDraft("sources", toggleSkillSourcePreset(draft?.sources ?? [], slug, enabled)),
    addCustom: path =>
      editDraft("custom_sources", addSkillSourceEntry(draft?.custom_sources ?? [], path)),
    removeCustom: path =>
      editDraft("custom_sources", removeSkillSourceEntry(draft?.custom_sources ?? [], path)),
    validateEntry: entry =>
      validateSkillSourceEntry(
        entry,
        {
          customEntries: draft?.custom_sources ?? [],
          sources: envelope?.sources ?? [],
          workspaceScope,
        },
        locale
      ),
    customize: key => {
      if (envelope === null || readOnly) return;
      input.onSourcesTouched?.();
      setArmed(key, true);
    },
    restoreInherited,
    inheritPendingKey: inheritMutation.isPending
      ? pendingInheritKey(inheritMutation.variables?.body.override)
      : null,
    inheritError: errorMessage(inheritMutation.error),
    save: () => {
      if (envelope === null || draft === null || readOnly || !isDirty) return;
      submitSave(input.expectedRevision ?? envelope.revision);
    },
    reset: () => {
      if (baseline === null || draft === null || readOnly) return;
      input.onSourcesTouched?.();
      input.onDraftChange({
        ...draft,
        sources: [...baseline.sources],
        custom_sources: [...baseline.custom_sources],
      });
      setArmState({ scopeKey, keys: NOTHING_ARMED });
      sourcesMutation.reset();
    },
    reloadLatest: () => {
      sourcesMutation.reset();
      input.onSourcesTouched?.();
      setArmState({ scopeKey, keys: NOTHING_ARMED });
      if (!input.onRefetch) return;
      void input.onRefetch().then(result => {
        if (input.isScopeActive && !input.isScopeActive()) return;
        const latest = result.isError ? baseline : (result.data?.config ?? baseline);
        if (latest !== null) {
          input.onDraftChange(current =>
            current
              ? {
                  ...current,
                  sources: [...latest.sources],
                  custom_sources: [...latest.custom_sources],
                }
              : current
          );
        }
      });
    },
    reapply: () => {
      if (envelope === null || draft === null || readOnly || !isDirty) return;
      const clickedDraft = input.readDraft ? input.readDraft() : draft;
      if (clickedDraft === null) return;
      const clickedVersion = input.readSourcesVersion?.();
      const fallbackRevision = staleErrorCurrentRevision(sourcesMutation.error);
      if (!input.onRefetch) {
        submitSave(fallbackRevision ?? envelope.revision);
        return;
      }
      void input.onRefetch().then(result => {
        if (input.isScopeActive && !input.isScopeActive()) return;
        if (input.readSourcesVersion) {
          if (input.readSourcesVersion() !== clickedVersion) return;
        } else {
          const latestDraft = input.readDraft ? input.readDraft() : draft;
          if (latestDraft !== clickedDraft) return;
        }
        if (!workspaceScope) {
          if (result.isError || !result.data) return;
          submitFullConfig(result.data.revision?.trim() || undefined, result.data.config);
          return;
        }
        const nextRevision = resolveRefetchedRevision(result, fallbackRevision, envelope.revision);
        const latestConfig = result.isError ? undefined : result.data?.config;
        submitWorkspaceOverride(nextRevision, latestConfig);
      });
    },
  };
}
