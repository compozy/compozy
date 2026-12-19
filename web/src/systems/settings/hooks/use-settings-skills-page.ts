import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { useSelector } from "@xstate/store-react";
import { useEffect, useRef } from "react";

import { useStoreBinding } from "@/hooks/use-store-binding";

import { useSettingsPage } from "./use-settings-page";

import { SettingsApiError } from "../adapters/settings-api";
import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
import { skillsDisabledConfig, skillsPolicyConfig } from "../lib/settings-skills-save";
import type { SettingsSkillsSection } from "../types";
import { useSettingsSkills } from "./use-settings-sections";
import { useUpdateSettingsSkills } from "./use-settings-mutations";

import {
  settingsSkillsDraftLogic,
  shouldRebindSkillsDraft,
  type SkillsDraftUpdate,
  type SkillsSaveKind,
} from "./settings-skills-draft-logic";
import { useSettingsSkillSources } from "./use-settings-skill-sources";
import { useSettingsSkillsScope } from "./use-settings-skills-scope";

type SkillsConfig = SettingsSkillsSection["config"];

export type { SkillsScopeSelection, SkillsScopeValue } from "./use-settings-skills-scope";

function sameDisabled(a: string[] | undefined, b: string[] | undefined): boolean {
  const left = a ?? [];
  const right = b ?? [];
  if (left.length !== right.length) return false;
  return left.every((value, index) => value === right[index]);
}

function samePolicy(a: SkillsConfig, b: SkillsConfig): boolean {
  if (a.enabled !== b.enabled) return false;
  if (a.poll_interval !== b.poll_interval) return false;
  return (
    JSON.stringify(a.allowed_marketplace_hooks ?? []) ===
    JSON.stringify(b.allowed_marketplace_hooks ?? [])
  );
}

function errorMessage(error: unknown): string | null {
  if (error instanceof SettingsApiError) return error.message;
  if (error instanceof Error) return error.message;
  return null;
}

function envelopeScopeKey(envelope: SettingsSkillsSection): string {
  return [
    envelope.scope,
    envelope.profile ?? "",
    envelope.workspace_id ?? "",
    envelope.agent_name ?? "",
  ].join(":");
}

export function useSettingsSkillsPage() {
  const locale = useLocale();

  const page = useSettingsPage({ currentSlug: "skills" });
  const scope = useSettingsSkillsScope();
  const disabledMutation = useUpdateSettingsSkills();
  const policyMutation = useUpdateSettingsSkills();
  const resetDisabledMutation = disabledMutation.reset;
  const resetPolicyMutation = policyMutation.reset;

  useEffect(() => {
    resetDisabledMutation();
    resetPolicyMutation();
  }, [scope.scopeKey, resetDisabledMutation, resetPolicyMutation]);

  const query = useSettingsSkills(scope.filter);
  const envelope = query.data ?? null;

  const envelopeKey = envelope ? envelopeScopeKey(envelope) : "pending";
  const baseline = envelope?.config ?? null;
  const sectionRevision = envelope?.revision;
  const { store: draftLogic } = useStoreBinding(
    envelopeKey,
    () => settingsSkillsDraftLogic.createStore({ baseline, sectionRevision, key: envelopeKey }),
    previous =>
      settingsSkillsDraftLogic.createStore({
        baseline,
        sectionRevision,
        key: envelopeKey,
        previous: previous.getSnapshot().context,
      }),
    current =>
      shouldRebindSkillsDraft(
        current.store.getSnapshot().context,
        baseline,
        envelopeKey,
        sectionRevision
      )
  );
  const draftLogicRef = useRef(draftLogic);
  useEffect(() => {
    draftLogicRef.current = draftLogic;
  }, [draftLogic]);
  const draftFlow = useSelector(draftLogic, snapshot => snapshot.context);
  const draft = draftFlow.draft;
  const baseRevisionFor = (kind: SkillsSaveKind) =>
    draftFlow.hasBaseRevision[kind] ? draftFlow.baseRevisions[kind] : envelope?.revision;
  const setDraft = (update: SkillsDraftUpdate) => {
    draftLogicRef.current.trigger.draftChanged({ update });
  };
  const labelFor = (kind: SkillsSaveKind) =>
    draftFlow.key === envelopeKey ? draftFlow.labels[kind] : null;

  const isUserLayer = scope.selection.scope === "user";
  const isRepositoryProfile =
    scope.filter.scope === "profile" && typeof scope.filter.workspace_id === "string";
  const isDisabledDirty =
    envelope && draft && !isRepositoryProfile
      ? !sameDisabled(envelope.config.disabled_skills, draft.disabled_skills)
      : false;
  const isPolicyDirty =
    envelope && draft && isUserLayer ? !samePolicy(envelope.config, draft) : false;

  const handleResetDisabled = () => {
    if (!envelope || !draft || isRepositoryProfile) return;
    draftLogicRef.current.trigger.kindTouched({ kind: "disabled" });
    setDraft(current =>
      current
        ? { ...current, disabled_skills: [...(envelope.config.disabled_skills ?? [])] }
        : current
    );
    disabledMutation.reset();
  };

  const handleResetPolicy = () => {
    if (!envelope || !draft || !isUserLayer) return;
    draftLogicRef.current.trigger.kindTouched({ kind: "policy" });
    setDraft(current => (current ? skillsPolicyConfig(current, envelope.config) : current));
    policyMutation.reset();
  };

  const submitSaveDisabled = (
    expectedRevision: string | undefined,
    baseConfig?: SkillsConfig,
    originKey = envelopeKey,
    originGeneration = draftFlow.scopeGeneration
  ) => {
    const currentStore = draftLogicRef.current;
    const snapshot = currentStore.getSnapshot().context;
    if (snapshot.key !== originKey || snapshot.scopeGeneration !== originGeneration) return;
    const activeDraft = snapshot.draft;
    const serverConfig = baseConfig ?? envelope?.config;
    if (!serverConfig || !activeDraft || isRepositoryProfile) return;
    const config = skillsDisabledConfig(serverConfig, activeDraft);
    currentStore.trigger.saveRequested({
      baseline: config,
      execute: () =>
        disabledMutation.mutateAsync({
          body: withExpectedRevision({ config }, expectedRevision),
          filter: scope.filter,
        }),
      kind: "disabled",
      label: m.settings_forms_saved_applied_immediately({}, { locale }),
      submittedRevision: expectedRevision,
    });
  };

  const handleSaveDisabled = () => {
    submitSaveDisabled(baseRevisionFor("disabled"));
  };

  const handleReloadDisabled = () => {
    disabledMutation.reset();
    draftLogicRef.current.trigger.kindTouched({ kind: "disabled" });
    const originKey = envelopeKey;
    const originGeneration = draftLogicRef.current.getSnapshot().context.scopeGeneration;
    void query.refetch().then(result => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      if (snapshot.key !== originKey || snapshot.scopeGeneration !== originGeneration) return;
      const latest = result.isError ? envelope?.config : (result.data?.config ?? envelope?.config);
      if (latest) {
        draftLogicRef.current.trigger.draftChanged({
          update: current =>
            current
              ? { ...current, disabled_skills: [...(latest.disabled_skills ?? [])] }
              : current,
        });
      }
    });
  };

  const handleReapplyDisabled = () => {
    if (!envelope || !draft || isRepositoryProfile) return;
    const originKey = envelopeKey;
    const originSnapshot = draftLogicRef.current.getSnapshot().context;
    const originGeneration = originSnapshot.scopeGeneration;
    const clickedVersion = originSnapshot.editVersions.disabled;
    void query.refetch().then(result => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      if (
        snapshot.key !== originKey ||
        snapshot.scopeGeneration !== originGeneration ||
        snapshot.editVersions.disabled !== clickedVersion
      ) {
        return;
      }
      if (result.isError || !result.data) return;
      submitSaveDisabled(
        result.data.revision?.trim() || undefined,
        result.data.config,
        originKey,
        originGeneration
      );
    });
  };

  const submitSavePolicy = (
    expectedRevision: string | undefined,
    baseConfig?: SkillsConfig,
    originKey = envelopeKey,
    originGeneration = draftFlow.scopeGeneration
  ) => {
    const currentStore = draftLogicRef.current;
    const snapshot = currentStore.getSnapshot().context;
    if (snapshot.key !== originKey || snapshot.scopeGeneration !== originGeneration) return;
    const activeDraft = snapshot.draft;
    const serverConfig = baseConfig ?? envelope?.config;
    if (!serverConfig || !activeDraft || !isUserLayer) return;
    const config = skillsPolicyConfig(serverConfig, activeDraft);
    currentStore.trigger.saveRequested({
      baseline: config,
      execute: () =>
        policyMutation.mutateAsync({
          body: withExpectedRevision({ config }, expectedRevision),
          filter: scope.filter,
        }),
      kind: "policy",
      label: m.settings_forms_saved_restart_required_to_apply({}, { locale }),
      submittedRevision: expectedRevision,
    });
  };

  const handleSavePolicy = () => {
    submitSavePolicy(baseRevisionFor("policy"));
  };

  const handleReloadPolicy = () => {
    policyMutation.reset();
    draftLogicRef.current.trigger.kindTouched({ kind: "policy" });
    const originKey = envelopeKey;
    const originGeneration = draftLogicRef.current.getSnapshot().context.scopeGeneration;
    void query.refetch().then(result => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      if (snapshot.key !== originKey || snapshot.scopeGeneration !== originGeneration) return;
      const latest = result.isError ? envelope?.config : (result.data?.config ?? envelope?.config);
      if (latest) {
        draftLogicRef.current.trigger.draftChanged({
          update: current => (current ? skillsPolicyConfig(current, latest) : current),
        });
      }
    });
  };

  const handleReapplyPolicy = () => {
    if (!envelope || !draft || !isUserLayer) return;
    const originKey = envelopeKey;
    const originSnapshot = draftLogicRef.current.getSnapshot().context;
    const originGeneration = originSnapshot.scopeGeneration;
    const clickedVersion = originSnapshot.editVersions.policy;
    void query.refetch().then(result => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      if (
        snapshot.key !== originKey ||
        snapshot.scopeGeneration !== originGeneration ||
        snapshot.editVersions.policy !== clickedVersion
      ) {
        return;
      }
      if (result.isError || !result.data) return;
      submitSavePolicy(
        result.data.revision?.trim() || undefined,
        result.data.config,
        originKey,
        originGeneration
      );
    });
  };

  const toggleDisabled = (name: string) => {
    if (!draft || isRepositoryProfile) return;
    setDraft(current => {
      if (!current) return current;
      const list = current.disabled_skills ?? [];
      const next = list.includes(name)
        ? list.filter(entry => entry !== name)
        : [...list, name].sort();
      return { ...current, disabled_skills: next };
    });
  };

  const currentScopeGeneration = draftFlow.scopeGeneration;
  const sources = useSettingsSkillSources({
    envelope,
    draft,
    readDraft: () => draftLogicRef.current.getSnapshot().context.draft,
    readSourcesVersion: () => draftLogicRef.current.getSnapshot().context.editVersions.sources,
    onSourcesTouched: () => draftLogicRef.current.trigger.kindTouched({ kind: "sources" }),
    isScopeActive: () => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      return snapshot.key === envelopeKey && snapshot.scopeGeneration === currentScopeGeneration;
    },
    expectedRevision: baseRevisionFor("sources"),
    filter: scope.filter,
    scopeKey: scope.scopeKey,
    isSaving: draftFlow.pending.sources !== null,
    lastLabel: labelFor("sources"),
    onDraftChange: setDraft,
    onRefetch: () => query.refetch(),
    onSaveRequested: request => {
      const snapshot = draftLogicRef.current.getSnapshot().context;
      if (snapshot.key !== envelopeKey || snapshot.scopeGeneration !== currentScopeGeneration) {
        return;
      }
      draftLogicRef.current.trigger.saveRequested({ ...request, kind: "sources" });
    },
  });

  return {
    isLoading: query.isLoading || scope.isLoading,
    error: query.error ?? scope.error,
    envelope,
    draft,
    setDraft,
    sources,
    toggleDisabled,
    isDisabledDirty,
    isPolicyDirty,
    handleResetDisabled,
    handleReloadDisabled,
    handleReapplyDisabled,
    handleResetPolicy,
    handleReloadPolicy,
    handleReapplyPolicy,
    handleSaveDisabled,
    handleSavePolicy,
    isSavingDisabled: draftFlow.pending.disabled !== null,
    isSavingPolicy: draftFlow.pending.policy !== null,
    isDisabledConflict: isSettingsStaleError(disabledMutation.error),
    isPolicyConflict: isSettingsStaleError(policyMutation.error),
    saveDisabledError: errorMessage(disabledMutation.error),
    savePolicyError: errorMessage(policyMutation.error),
    disabledWarnings: disabledMutation.data?.warnings,
    policyWarnings: policyMutation.data?.warnings,
    lastDisabledLabel: labelFor("disabled"),
    lastPolicyLabel: labelFor("policy"),
    handleRetry: () => {
      void query.refetch();
      scope.refetch();
    },
    restart: page.restart,
    availableScopes: envelope?.available_scopes ?? ["user"],
    selection: scope.selection,
    isRepositoryProfile,
    personalLabel: scope.personalLabel,
    actingProfile: scope.actingProfile,
    agents: scope.agents,
    workspaces: scope.workspaces,
    selectedAgent: scope.selectedAgent,
    selectedWorkspace: scope.selectedWorkspace,
    selectUser: scope.selectUser,
    selectWorkspaceScope: scope.selectWorkspaceScope,
    selectAgentScope: scope.selectAgentScope,
    selectAgent: scope.selectAgent,
    selectWorkspace: scope.selectWorkspace,
  };
}
