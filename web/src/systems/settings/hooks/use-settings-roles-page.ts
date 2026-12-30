import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";
import { useSelector } from "@xstate/store-react";

import { useStoreBinding } from "@/hooks/use-store-binding";

import {
  addFallbackEntry,
  applyRoleFieldEdit,
  applyRoleRuntimeEdit,
  clearRoleRuntime,
  removeFallbackEntry,
  ROLE_ORDER,
  setFallbackRuntime,
  type RoleRuntimeValue,
} from "../lib/roles-config";
import { buildRolesViewModel, type RoleViewModel } from "../lib/roles-view-model";
import {
  collectRoleValidationErrors,
  firstRoleFieldError,
  toRoleErrorMap,
} from "../lib/roles-validation";
import type {
  RoleName,
  RolesStatusResponse,
  SettingsRolesConfig,
  SettingsUpdateRolesRequest,
} from "../types";
import { useRolesDisclosure, type RolesDisclosure } from "./use-roles-disclosure";
import { useRolesRuntimeOptions, type RolesRuntimeOptions } from "./use-roles-runtime-options";
import { settingsWarnings } from "./settings-mutation-helpers";
import { useSettingsPage } from "./use-settings-page";
import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { settingsRolesDraftLogic, shouldAdoptRolesBaseline } from "./settings-roles-draft-logic";
import {
  SettingsApiError,
  useRolesStatus,
  useSettingsRoles,
  useUpdateSettingsRoles,
} from "@/systems/settings";

type NumberErrors = Record<string, string | null>;

function filterActiveErrors(errors: NumberErrors): Record<string, string> {
  const active: Record<string, string> = {};
  for (const [id, message] of Object.entries(errors)) {
    if (message) {
      active[id] = message;
    }
  }
  return active;
}

function errorMessage(error: unknown): string | null {
  if (error instanceof SettingsApiError) {
    return error.message;
  }
  if (error instanceof Error) {
    return error.message;
  }
  return null;
}

function lastAppliedLabel(hasApplied: boolean, locale: Locale): string | null {
  return hasApplied ? m.settings_providers_saved_applied_immediately({}, { locale }) : null;
}

function hasCompleteRoleRoster(roles: readonly { role: string }[]): boolean {
  const received = new Set(roles.map(role => role.role));
  return roles.length === ROLE_ORDER.length && ROLE_ORDER.every(role => received.has(role));
}

function roleValidation(
  draft: SettingsRolesConfig | null,
  numberErrors: NumberErrors,
  locale: Locale
) {
  const errors = draft ? collectRoleValidationErrors(draft, locale) : [];
  const validationErrors = { ...toRoleErrorMap(errors), ...filterActiveErrors(numberErrors) };
  return { errors, validationErrors, isInvalid: Object.keys(validationErrors).length > 0 };
}

function roleProjection(
  status: RolesStatusResponse | null,
  draft: SettingsRolesConfig | null,
  locale: Locale
): { projectionUnavailable: boolean; roles: RoleViewModel[] } {
  if (!status) return { projectionUnavailable: false, roles: [] };
  if (
    !hasCompleteRoleRoster(status.roles ?? []) ||
    (draft !== null && ROLE_ORDER.some(role => !draft[role]))
  ) {
    return { projectionUnavailable: true, roles: [] };
  }
  return {
    projectionUnavailable: false,
    roles: draft ? buildRolesViewModel(status.roles, draft, locale) : [],
  };
}

/**
 * Roles Settings page view-model. Two reads gate the editor — the effective
 * projection (`useRolesStatus`) and the editable section (`useSettingsRoles`).
 * `handleRetry` refetches both. Save submits the full section through the
 * config-apply plane; validation covers every fallback entry and, on a save
 * attempt with an invalid entry, the draft is retained and the first invalid
 * field is focused instead of submitting.
 */
export function useSettingsRolesPage() {
  const locale = useLocale();

  const statusQuery = useRolesStatus();
  const configQuery = useSettingsRoles();
  const mutation = useUpdateSettingsRoles();
  const page = useSettingsPage({ currentSlug: "roles" });

  const status = statusQuery.data ?? null;
  const envelope = configQuery.data ?? null;

  const baseline = envelope?.config ?? null;
  const baselineRevision = envelope?.revision;
  const { store: draftLogic } = useStoreBinding(
    "settings-roles",
    () =>
      settingsRolesDraftLogic.createStore({
        baseline,
        baselineRevision,
        hasApplied: false,
      }),
    previous =>
      settingsRolesDraftLogic.createStore({
        baseline,
        baselineRevision,
        hasApplied: previous.getSnapshot().context.hasApplied,
      }),
    current =>
      shouldAdoptRolesBaseline(current.store.getSnapshot().context, baseline, baselineRevision)
  );
  const draftLogicRef = useRef(draftLogic);
  useEffect(() => {
    draftLogicRef.current = draftLogic;
  }, [draftLogic]);
  const draftFlow = useSelector(draftLogic, snapshot => snapshot.context);
  const [numberErrors, setNumberErrors] = useState<NumberErrors>({});
  const [draftRevision, setDraftRevision] = useState(0);
  const fieldRefs = useRef<Map<string, HTMLElement> | null>(null);
  if (fieldRefs.current === null) fieldRefs.current = new Map();
  const registeredFields = fieldRefs.current;

  const draft = draftFlow.draft;
  const setDraft = (
    update: (current: SettingsRolesConfig | null) => SettingsRolesConfig | null
  ) => {
    draftLogic.trigger.draftChanged({ draft: update(draft) });
  };

  const isDirty =
    envelope && draft ? JSON.stringify(envelope.config) !== JSON.stringify(draft) : false;

  const { validationErrors, isInvalid } = roleValidation(draft, numberErrors, locale);
  const { projectionUnavailable, roles } = roleProjection(status, draft, locale);

  const runtimeOptions = useRolesRuntimeOptions();
  const disclosure = useRolesDisclosure({ roles, validationErrors });

  const registerFieldRef = (id: string) => (element: HTMLElement | null) => {
    if (element) {
      registeredFields.set(id, element);
    } else {
      registeredFields.delete(id);
    }
  };

  // Defer focus to the next microtask so the invalid field is mounted (the
  // advanced fold opens from derived validationErrors) without a setState-in-effect.
  const focusField = (id: string | null) => {
    if (!id) {
      return;
    }
    queueMicrotask(() => {
      registeredFields.get(id)?.focus();
    });
  };

  const setRoleField = (role: RoleName, field: string, value: string | number | boolean) =>
    setDraft(prev => (prev ? applyRoleFieldEdit(prev, role, field, value) : prev));
  const setRoleEnabled = (role: RoleName, enabled: boolean) =>
    setRoleField(role, "enabled", enabled);
  const setRoleAgent = (role: RoleName, agent: string) => setRoleField(role, "agent", agent);
  const setRoleRuntime = (role: RoleName, value: RoleRuntimeValue) =>
    setDraft(prev => (prev ? applyRoleRuntimeEdit(prev, role, value) : prev));
  const clearRuntime = (role: RoleName) =>
    setDraft(prev => (prev ? clearRoleRuntime(prev, role) : prev));
  const addFallback = (role: RoleName) =>
    setDraft(prev => (prev ? addFallbackEntry(prev, role) : prev));
  const removeFallback = (role: RoleName, index: number) =>
    setDraft(prev => (prev ? removeFallbackEntry(prev, role, index) : prev));
  const updateFallback = (role: RoleName, index: number, value: RoleRuntimeValue) =>
    setDraft(prev => (prev ? setFallbackRuntime(prev, role, index, value) : prev));

  const setNumberFieldValidity = (id: string) => (message: string | null) =>
    setNumberErrors(prev => (prev[id] === message ? prev : { ...prev, [id]: message }));

  const handleReset = () => {
    if (envelope) {
      draftLogic.trigger.draftReset({
        baseline: envelope.config,
        baselineRevision: envelope.revision,
      });
    }
    setNumberErrors({});
    setDraftRevision(current => current + 1);
    mutation.reset();
  };

  const submitSave = (expectedRevision: string | undefined) => {
    const activeDraft = draftLogicRef.current.getSnapshot().context.draft;
    if (!activeDraft) {
      return;
    }
    const {
      errors,
      validationErrors: combined,
      isInvalid: invalid,
    } = roleValidation(activeDraft, numberErrors, locale);
    if (invalid) {
      focusField(firstRoleFieldError(errors)?.id ?? Object.keys(combined)[0] ?? null);
      return;
    }
    const body: SettingsUpdateRolesRequest = withExpectedRevision(
      { config: activeDraft },
      expectedRevision
    );
    draftLogicRef.current.trigger.saveRequested({
      execute: () => mutation.mutateAsync(body),
    });
  };

  const handleSave = () => {
    submitSave(draftFlow.hasDraftBaseRevision ? draftFlow.draftBaseRevision : envelope?.revision);
  };

  const handleReloadLatest = () => {
    mutation.reset();
    setNumberErrors({});
    void Promise.all([statusQuery.refetch(), configQuery.refetch()]).then(([, latestConfig]) => {
      const nextBaseline = latestConfig.data?.config ?? envelope?.config;
      if (nextBaseline) {
        draftLogicRef.current.trigger.draftReset({
          baseline: nextBaseline,
          baselineRevision: resolveRefetchedRevision(latestConfig, undefined, envelope?.revision),
        });
      }
      setDraftRevision(current => current + 1);
    });
  };

  const handleReapply = () => {
    const clickedSnapshot = draftLogicRef.current.getSnapshot().context;
    const clickedDraft = clickedSnapshot.draft;
    if (!clickedDraft || !clickedSnapshot.hasDraftBaseRevision) return;
    const fallbackRevision = staleErrorCurrentRevision(mutation.error);
    void configQuery.refetch().then(result => {
      const current = draftLogicRef.current.getSnapshot().context;
      if (!current.hasDraftBaseRevision || current.draft !== clickedDraft) return;
      submitSave(resolveRefetchedRevision(result, fallbackRevision, envelope?.revision));
    });
  };

  const handleRetry = () => {
    void statusQuery.refetch();
    void configQuery.refetch();
  };

  return {
    isLoading: statusQuery.isLoading || configQuery.isLoading,
    isEmpty: projectionUnavailable,
    error: (statusQuery.error ?? configQuery.error) as Error | null,
    roles,
    runtimeOptions,
    disclosure,
    isDirty,
    isInvalid,
    draftRevision,
    validationErrors,
    isSaving: draftFlow.pendingSaveAttempt !== null,
    isSaveConflict: isSettingsStaleError(mutation.error),
    saveError: errorMessage(mutation.error),
    warnings: settingsWarnings(mutation.data, locale),
    lastAppliedLabel: lastAppliedLabel(draftFlow.hasApplied, locale),
    restart: page.restart,
    setRoleEnabled,
    setRoleAgent,
    setRoleField,
    setRoleRuntime,
    clearRuntime,
    addFallback,
    removeFallback,
    updateFallback,
    setNumberFieldValidity,
    registerFieldRef,
    handleSave,
    handleReset,
    handleReloadLatest,
    handleReapply,
    handleRetry,
  };
}

export type SettingsRolesPage = ReturnType<typeof useSettingsRolesPage>;
export type { RolesDisclosure, RolesRuntimeOptions };
