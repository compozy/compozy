import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useEffect } from "react";
import { useNavigate } from "@tanstack/react-router";
import { useStore } from "@xstate/store-react";
import { toast } from "@compozy/ui";

import { automationEditIntentLogic } from "./automation-edit-intent-store";
import {
  AutomationApiError,
  automationListingSearch,
  automationWorkspaceAccessError,
  isRetiredAutomationTarget,
  projectAutomationTarget,
  type AutomationDetailRouteSearch,
  type AutomationDetailStatus,
  type AutomationEditorSection,
  type AutomationEntity,
  type AutomationEntityKind,
  type AutomationRun,
  useAutomationJob,
  useAutomationJobRuns,
  useAutomationTrigger,
  useAutomationTriggerRuns,
  useDeleteAutomationJob,
  useDeleteAutomationTrigger,
  useTriggerAutomationJob,
  useUpdateAutomationJob,
  useUpdateAutomationTrigger,
} from "@/systems/automation";
import type { ProfileScopeParams } from "@/systems/profiles";
import { LoopsApiError, useLoop } from "@/systems/loops";

export const RUN_LIMIT = { limit: 10 } as const;

function isNotFound(error: unknown): boolean {
  return error instanceof AutomationApiError && error.status === 404;
}

export function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message.trim() ? error.message : fallback;
}

interface DetailStatusInput {
  accessError: Error | null;
  entity: AutomationEntity | undefined;
  loading: boolean;
  error: unknown;
}

/** Which page renders: ready, still loading, another project's, missing (404) or failed. */
export function automationDetailStatus(input: DetailStatusInput): AutomationDetailStatus {
  if (input.accessError) return "elsewhere";
  if (input.entity) return "ready";
  if (input.loading) return "loading";
  return input.error && !isNotFound(input.error) ? "error" : "missing";
}

export function automationDetailStatusMessage(
  status: AutomationDetailStatus,
  accessError: Error | null,
  error: unknown,
  locale: Locale = getLocale()
): string {
  if (status === "elsewhere") return accessError?.message ?? "";
  if (status === "error")
    return errorMessage(error, m.shell_apps_failed_to_load_this_automation({}, { locale }));
  return m.shell_apps_this_automation_is_no_longer_available({}, { locale });
}

/** A queued Run now row leads the persisted list until the refetch includes it. */
export function withQueuedRun(
  persisted: AutomationRun[],
  queued: AutomationRun | null
): AutomationRun[] {
  if (!queued || persisted.some(run => run.id === queued.id)) return persisted;
  return [queued, ...persisted].slice(0, RUN_LIMIT.limit);
}

/** The routed entity, unless it belongs to another project than the selected one. */
export function useAutomationDetailEntity(
  kind: AutomationEntityKind,
  id: string,
  liveDataEnabled: boolean,
  activeWorkspaceId: string | null | undefined,
  workspaceLoading: boolean,
  profileScope?: ProfileScopeParams
) {
  const locale = useLocale();
  const isJob = kind === "job";
  const scope = profileScope ? { profileScope } : {};
  const jobQuery = useAutomationJob(id, {
    enabled: liveDataEnabled && isJob && Boolean(id),
    ...scope,
  });
  const triggerQuery = useAutomationTrigger(id, {
    enabled: liveDataEnabled && !isJob && Boolean(id),
    ...scope,
  });
  const detailQuery = isJob ? jobQuery : triggerQuery;
  const accessError = automationWorkspaceAccessError(
    detailQuery.data,
    activeWorkspaceId,
    workspaceLoading,
    locale
  );
  const entity: AutomationEntity | undefined =
    workspaceLoading || accessError ? undefined : detailQuery.data;
  return { accessError, detailQuery, entity };
}

/** The last runs of the routed entity; read only once the entity is visible. */
export function useAutomationDetailRuns(
  kind: AutomationEntityKind,
  id: string,
  enabled: boolean,
  profileScope?: ProfileScopeParams
) {
  const scope = profileScope ? { profileScope } : {};
  const isJob = kind === "job";
  const jobRunsQuery = useAutomationJobRuns(id, RUN_LIMIT, { enabled: enabled && isJob, ...scope });
  const triggerRunsQuery = useAutomationTriggerRuns(id, RUN_LIMIT, {
    enabled: enabled && !isJob,
    ...scope,
  });
  return isJob ? jobRunsQuery : triggerRunsQuery;
}

/** A Loop target and whether that Loop is gone from its project. */
export function useLoopTargetPresence(entity: AutomationEntity | undefined, enabled: boolean) {
  const target = entity ? projectAutomationTarget(entity) : null;
  const loopTarget = target?.kind === "loop" ? target : null;
  const loopQuery = useLoop(
    loopTarget?.workspaceId ?? "",
    loopTarget?.loopName ?? "",
    enabled && loopTarget !== null,
    entity ? { profile: entity.profile_name } : undefined
  );
  const loopMissing = loopQuery.error instanceof LoopsApiError && loopQuery.error.status === 404;
  return { loopTarget, loopMissing };
}

/** The mutations of the routed entity's kind (Run now is jobs-only). */
export function useAutomationDetailMutations(kind: AutomationEntityKind) {
  const updateJob = useUpdateAutomationJob();
  const updateTrigger = useUpdateAutomationTrigger();
  const deleteJob = useDeleteAutomationJob();
  const deleteTrigger = useDeleteAutomationTrigger();
  const runNow = useTriggerAutomationJob();
  const isJob = kind === "job";
  return {
    update: isJob ? updateJob : updateTrigger,
    remove: isJob ? deleteJob : deleteTrigger,
    runNow,
  };
}

interface EditIntentInput {
  kind: AutomationEntityKind;
  id: string;
  search: AutomationDetailRouteSearch;
  ready: boolean;
  openEdit: (section?: AutomationEditorSection) => void;
}

/** `?edit=options` ("Set up retries") opens the editor once, then leaves the URL. */
export function useAutomationEditIntent({ kind, id, search, ready, openEdit }: EditIntentInput) {
  const navigate = useNavigate();
  const editIntent = useStore(automationEditIntentLogic);
  const editKey = search.edit ? `${id}:${search.edit}` : null;

  // Drops the consumed deep link without adding a history entry.
  const clearEditParam = () => {
    const next = { ...search, edit: undefined };
    void (kind === "job"
      ? navigate({
          to: "/automations/jobs/$jobId",
          params: { jobId: id },
          search: next,
          replace: true,
        })
      : navigate({
          to: "/automations/triggers/$triggerId",
          params: { triggerId: id },
          search: next,
          replace: true,
        }));
  };

  useEffect(() => {
    editIntent.trigger.intentObserved({
      key: editKey,
      ready,
      consume: () => {
        openEdit(search.edit === "options" ? "options" : undefined);
        clearEditParam();
      },
    });
  });
}

interface DetailActionsInput {
  entity: AutomationEntity | undefined;
  kind: AutomationEntityKind;
  search: AutomationDetailRouteSearch;
  runtimeUnavailable: boolean;
  mutations: ReturnType<typeof useAutomationDetailMutations>;
  onQueued: (run: AutomationRun) => void;
}

/** On/Off, Run now and Delete — non-optimistic, each reporting through a toast. */
export function useAutomationDetailActions({
  entity,
  kind,
  search,
  runtimeUnavailable,
  mutations,
  onQueued,
}: DetailActionsInput) {
  const locale = useLocale();
  const navigate = useNavigate();
  const { update, remove, runNow } = mutations;

  const toggleEnabled = async (enabled: boolean) => {
    if (!entity || isRetiredAutomationTarget(entity) || update.isPending) return;
    try {
      await update.mutateAsync({ data: { enabled }, id: entity.id, profile: entity.profile_name });
      toast.success(
        enabled
          ? m.shell_apps_turned_on({ name: entity.name }, { locale })
          : m.shell_apps_turned_off({ name: entity.name }, { locale })
      );
    } catch {
      toast.error(
        enabled
          ? m.shell_apps_couldnt_turn_on_try_again({ name: entity.name }, { locale })
          : m.shell_apps_couldnt_turn_off_try_again({ name: entity.name }, { locale })
      );
    }
  };

  const startNow = async () => {
    if (
      !entity ||
      kind !== "job" ||
      isRetiredAutomationTarget(entity) ||
      runtimeUnavailable ||
      runNow.isPending
    ) {
      return;
    }
    try {
      const run = await runNow.mutateAsync({ id: entity.id, profile: entity.profile_name });
      onQueued(run);
      toast.success(m.shell_apps_queued_run({ id: run.id }, { locale }));
    } catch (error) {
      toast.error(errorMessage(error, m.shell_apps_couldnt_start_this_automation({}, { locale })));
    }
  };

  const deleteEntity = async () => {
    if (!entity)
      throw new Error(m.shell_apps_this_automation_is_no_longer_available({}, { locale }));
    try {
      await remove.mutateAsync({ id: entity.id, profile: entity.profile_name });
    } catch (error) {
      // Deleted elsewhere already: the user's intent is satisfied.
      if (!isNotFound(error)) throw error;
    }
    toast.success(m.shell_apps_deleted({ name: entity.name }, { locale }));
    void navigate({ to: "/automations", search: automationListingSearch(search), replace: true });
  };

  return { deleteEntity, startNow, toggleEnabled };
}
