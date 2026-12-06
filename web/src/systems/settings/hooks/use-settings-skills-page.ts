import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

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
  const draftFlow = useSelector(draftLogic, snapshot => snapshot.context);
  const draft = draftFlow.draft;
  const draftBaseRevision = draftFlow.hasDraftBaseRevision
    ? draftFlow.draftBaseRevision
    : envelope?.revision;
  const setDraft = (update: SkillsDraftUpdate) => {
    draftLogic.trigger.draftChanged({ update });
  };
  const labelFor = (kind: "disabled" | "policy" | "sources") =>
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
    setDraft({ ...draft, disabled_skills: [...(envelope.config.disabled_skills ?? [])] });
    disabledMutation.reset();
  };

  const handleResetPolicy = () => {
    if (!envelope || !draft || !isUserLayer) return;
    setDraft(skillsPolicyConfig(draft, envelope.config));
    policyMutation.reset();
  };

  const submitSaveDisabled = (expectedRevision: string | undefined) => {
    if (!envelope || !draft || isRepositoryProfile) return;
    const config = skillsDisabledConfig(envelope.config, draft);
    draftLogic.trigger.saveRequested({
      baseline: config,
      execute: () =>
        disabledMutation.mutateAsync({
          body: withExpectedRevision({ config }, expectedRevision),
          filter: scope.filter,
        }),
      kind: "disabled",
      label: "Saved · applied immediately",
    });
  };

  const handleSaveDisabled = () => {
    submitSaveDisabled(draftBaseRevision);
  };

  const handleReloadDisabled = () => {
    disabledMutation.reset();
    void query.refetch().then(result => {
      const latest = result.data?.config ?? envelope?.config;
      if (latest && draft) {
        setDraft({ ...draft, disabled_skills: [...(latest.disabled_skills ?? [])] });
      }
    });
  };

  const handleReapplyDisabled = () => {
    if (!envelope || !draft || isRepositoryProfile) return;
    const fallbackRevision = isSettingsStaleError(disabledMutation.error)
      ? disabledMutation.error.currentRevision
      : undefined;
    void query.refetch().then(result => {
      submitSaveDisabled(result.data?.revision ?? fallbackRevision ?? envelope.revision);
    });
  };

  const submitSavePolicy = (expectedRevision: string | undefined) => {
    if (!envelope || !draft || !isUserLayer) return;
    const config = skillsPolicyConfig(envelope.config, draft);
    draftLogic.trigger.saveRequested({
      baseline: config,
      execute: () =>
        policyMutation.mutateAsync({
          body: withExpectedRevision({ config }, expectedRevision),
          filter: scope.filter,
        }),
      kind: "policy",
      label: "Saved · restart required to apply",
    });
  };

  const handleSavePolicy = () => {
    submitSavePolicy(draftBaseRevision);
  };

  const handleReloadPolicy = () => {
    policyMutation.reset();
    void query.refetch().then(result => {
      const latest = result.data?.config ?? envelope?.config;
      if (latest && draft) {
        setDraft(skillsPolicyConfig(draft, latest));
      }
    });
  };

  const handleReapplyPolicy = () => {
    if (!envelope || !draft || !isUserLayer) return;
    const fallbackRevision = isSettingsStaleError(policyMutation.error)
      ? policyMutation.error.currentRevision
      : undefined;
    void query.refetch().then(result => {
      submitSavePolicy(result.data?.revision ?? fallbackRevision ?? envelope.revision);
    });
  };

  const toggleDisabled = (name: string) => {
    if (!draft || isRepositoryProfile) return;
    const current = draft.disabled_skills ?? [];
    const next = current.includes(name)
      ? current.filter(entry => entry !== name)
      : [...current, name].sort();
    setDraft({ ...draft, disabled_skills: next });
  };

  const sources = useSettingsSkillSources({
    envelope,
    draft,
    expectedRevision: draftBaseRevision,
    filter: scope.filter,
    scopeKey: scope.scopeKey,
    isSaving: draftFlow.pending.sources !== null,
    lastLabel: labelFor("sources"),
    onDraftChange: setDraft,
    onRefetch: () => query.refetch(),
    onSaveRequested: request => draftLogic.trigger.saveRequested({ ...request, kind: "sources" }),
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
