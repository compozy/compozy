import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { useNavigate } from "@tanstack/react-router";

import {
  automationDetailStatus,
  automationDetailStatusMessage,
  useAutomationDetailActions,
  useAutomationDetailEntity,
  useAutomationDetailMutations,
  useAutomationDetailRuns,
  useAutomationEditIntent,
  useLoopTargetPresence,
  withQueuedRun,
} from "./use-automation-detail-parts";
import { automationUnavailableMessage } from "./use-automation-page-base";
import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import {
  automationEditorWorkspaceId,
  automationLastRanAt,
  automationListingSearch,
  type AutomationDetailRouteSearch,
  type AutomationEditorSection,
  type AutomationEntity,
  type AutomationEntityKind,
  type AutomationRun,
  automationRunProject,
  automationTimeZoneOf,
  toAutomationView,
  useAutomationCheckTest,
  useAutomationDiscarded,
  useAutomationEditor,
  useAutomationLinkedAction,
} from "@/systems/automation";
import { useSettingsAutomation } from "@/systems/settings";
import {
  toWorkspaceCommandSelectOptions,
  useActiveWorkspace,
  useWindowDataWorkspace,
} from "@/systems/workspace";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

/**
 * One detail view-model for both daemon entities. The route keeps the entity
 * (`/automations/jobs/:id` | `/automations/triggers/:id`) so every read and
 * mutation goes to one resource; the page itself renders one `AutomationView`.
 */
export function useAutomationDetailPage(
  kind: AutomationEntityKind,
  id: string,
  search: AutomationDetailRouteSearch = {}
) {
  const locale = useLocale();

  const navigate = useNavigate();
  const liveDataEnabled = useCurrentWindowLiveDataEnabled();
  const {
    activeWorkspaceId,
    breadthMode,
    isLoading: workspaceLoading,
    workspaces,
  } = useActiveWorkspace();
  // The window's own scope decides readability: its binding, else its desktop.
  const windowScope = useWindowDataWorkspace();
  const readableWorkspaceId = readableProjectWorkspaceId(windowScope);
  const [queuedRun, setQueuedRun] = useState<AutomationRun | null>(null);

  const bellScope = search.from_bell ? ({ all_profiles: true } as const) : undefined;
  const { accessError, detailQuery, entity } = useAutomationDetailEntity(
    kind,
    id,
    liveDataEnabled,
    readableWorkspaceId,
    workspaceLoading || windowScope === null,
    bellScope
  );
  const runsQuery = useAutomationDetailRuns(
    kind,
    id,
    liveDataEnabled && Boolean(entity),
    bellScope
  );

  const { runtimeUnavailable, workspaceNameById, sentenceContext, view } =
    useAutomationDetailPresentation(entity, workspaces, detailQuery.error);
  const { loopTarget, loopMissing } = useLoopTargetPresence(entity, liveDataEnabled);

  const mutations = useAutomationDetailMutations(kind);
  const actions = useAutomationDetailActions({
    entity,
    kind,
    search,
    runtimeUnavailable: runtimeUnavailable !== null,
    mutations,
    onQueued: setQueuedRun,
  });

  const editor = useAutomationEditor({
    activeWorkspaceId: automationEditorWorkspaceId(entity, activeWorkspaceId),
    workspaces: toWorkspaceCommandSelectOptions(workspaces),
  });
  const openEdit = (section?: AutomationEditorSection) => {
    if (entity && view?.canEdit) editor.openEdit(entity, { section });
  };
  useAutomationEditIntent({ kind, id, search, ready: view?.canEdit === true, openEdit });

  const runs = withQueuedRun(
    entity ? (runsQuery.data ?? []) : [],
    kind === "job" ? queuedRun : null
  );
  const check = useAutomationCheckTest({
    id,
    profile: entity?.profile_name ?? "",
    check: savedCheckOf(entity),
  });
  const linkedAction = useAutomationLinkedAction(entity, liveDataEnabled);
  const discarded = useAutomationDiscarded(entity, runs, {
    enabled: liveDataEnabled,
    profileScope: bellScope,
  });
  const status = automationDetailStatus({
    accessError,
    entity,
    loading: detailQuery.isPending || workspaceLoading,
    error: detailQuery.error,
  });

  return {
    editorDialogProps: editor.editorDialogProps,
    isJob: kind === "job",
    panel: {
      status,
      kind,
      statusMessage: automationDetailStatusMessage(status, accessError, detailQuery.error, locale),
      entity,
      view,
      sentenceContext,
      loopWorkspaceName: loopTarget ? workspaceNameById(loopTarget.workspaceId) : null,
      loopMissing,
      lastRanAt: automationLastRanAt(runs) ?? view?.lastRun?.startedAt ?? null,
      runs,
      ...automationRunsState(entity !== undefined && entity !== null, runsQuery),
      // All projects: a run keeps the project it was recorded in, even after a retarget.
      runProject: breadthMode === "all" ? automationRunProjectResolver(workspaces) : undefined,
      check,
      linkedAction,
      discarded,
      state: {
        isDeleting: mutations.remove.isPending,
        isTogglePending: mutations.update.isPending,
        isRunNowPending: mutations.runNow.isPending,
        isRunNowDisabled: runtimeUnavailable !== null || view?.canRunNow === false,
      },
      onBack: () => void navigate({ to: "/automations", search: automationListingSearch(search) }),
      onDelete: actions.deleteEntity,
      onEdit: () => openEdit(),
      onRetryRuns: () => void runsQuery.refetch(),
      onRunNow: () => void actions.startNow(),
      // Opens in place: the `?edit=options` deep link is for arrivals, not a history entry.
      onSetUpRetries: () => openEdit("options"),
      onToggleEnabled: (enabled: boolean) => void actions.toggleEnabled(enabled),
    },
  };
}

/** Only a schedule has a check. */
function savedCheckOf(entity: AutomationEntity | undefined) {
  return entity && "schedule" in entity ? (entity.precheck ?? null) : null;
}

function readableProjectWorkspaceId(windowScope: ReturnType<typeof useWindowDataWorkspace>) {
  return windowScope?.kind === "project" ? windowScope.workspaceId : null;
}

function workspaceNameResolver(workspaces: readonly { id: string; name: string }[]) {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return (workspaceId: string | undefined): string | null =>
    workspaceId ? (names.get(workspaceId) ?? workspaceId) : null;
}

function automationSentenceContext(
  timeZone: string | undefined,
  workspaceName: (workspaceId: string | undefined) => string | null
) {
  return { ...(timeZone ? { timeZone } : {}), workspaceName };
}

function automationRunsState(
  hasEntity: boolean,
  runsQuery: { error: Error | null; isLoading: boolean }
) {
  return hasEntity
    ? { runsError: runsQuery.error, runsLoading: runsQuery.isLoading }
    : { runsError: null, runsLoading: false };
}

function automationRunProjectResolver(workspaces: readonly { id: string; name: string }[]) {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return (run: AutomationRun) => automationRunProject(run, names);
}

function useAutomationDetailPresentation(
  entity: AutomationEntity | undefined,
  workspaces: readonly { id: string; name: string }[],
  detailError: Error | null
) {
  const locale = useLocale();
  const settingsQuery = useSettingsAutomation();
  const identityOf = useAgentIdentityResolverView({
    workspace: entity?.workspace_id || null,
    profile: entity?.profile_name,
    enabled: Boolean(entity),
  });
  const timeZone = automationTimeZoneOf(settingsQuery.data);
  const runtimeUnavailable = automationUnavailableMessage(
    locale,
    settingsQuery.data?.runtime ?? null,
    detailError
  );

  const workspaceNameById = workspaceNameResolver(workspaces);
  const sentenceContext = {
    ...automationSentenceContext(timeZone, workspaceNameById),
    agentLabel: (name: string) => identityOf(name).label,
  };
  const view = entity ? toAutomationView(entity, sentenceContext, locale) : undefined;
  return { runtimeUnavailable, workspaceNameById, sentenceContext, view };
}
