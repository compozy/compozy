import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useCallback, useContext, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { QueryClientContext } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { useOptionalUpgradeSheetActions } from "@/systems/account";
import {
  isAutoComputerId,
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import {
  computerRegistryKeys,
  findComputerById,
  patchComputer,
  placementCandidateViews,
  placementExclusionViews,
  resolveEffectiveRunOnTarget,
  useCandidateProjects,
  useComputerPlacement,
  useComputers,
  type ComputerPlacementInput,
  type RunOnTarget,
} from "@/systems/computers";
import { useProfileReadScope } from "@/systems/profiles";

import type { SessionCreateDialogDraft } from "../lib/session-create-draft";
import type { resolveSessionCreateDestination } from "../lib/session-create-destination";
import type { SessionCreateStore } from "../stores/session-create-store";

type ComputerCatalog = ReturnType<typeof useComputers>;
type SessionDestination = ReturnType<typeof resolveSessionCreateDestination>;

function sessionProjectComputer({
  computerId,
  lastConcreteComputerId,
  hasLocalProject,
  computers,
}: {
  computerId: ComputerId;
  lastConcreteComputerId: ComputerId;
  hasLocalProject: boolean;
  computers: ComputerCatalog;
}): ComputerId {
  if (!isAutoComputerId(computerId)) return computerId;
  if (isRemoteComputerId(lastConcreteComputerId)) return lastConcreteComputerId;
  if (computers.localView.localRunAgents || hasLocalProject) return LOCAL_COMPUTER_ID;
  const firstConnectedRemote = computers.computerViews.find(
    item => item.enabled && (item.status === "connected" || item.status === "needs_attention")
  );
  return firstConnectedRemote?.id ?? LOCAL_COMPUTER_ID;
}

function resolveRemoteCreateAvailability(
  computerId: RunOnTarget,
  computers: ComputerCatalog["computers"]
) {
  const isRemote = isRemoteComputerId(computerId);
  const selectedComputer = isRemote ? findComputerById(computers, computerId) : undefined;
  const offlineComputer =
    selectedComputer?.status === "offline"
      ? { id: selectedComputer.id, name: selectedComputer.name }
      : null;
  return {
    isRemote,
    offlineComputer,
    submitDisabled:
      selectedComputer !== undefined &&
      selectedComputer.status !== "connected" &&
      selectedComputer.status !== "needs_attention",
  };
}

export function useSessionCreateComputerTarget({
  hasLocalProject,
  open,
  requested,
  fixedComputer = false,
  store,
}: {
  hasLocalProject: boolean;
  open: boolean;
  requested: ComputerId;
  fixedComputer?: boolean;
  store: SessionCreateStore;
}) {
  const [lastConcreteComputerId, setLastConcreteComputerId] =
    useState<ComputerId>(LOCAL_COMPUTER_ID);
  const computers = useComputers({ enabled: open, withHostResources: open });
  const requestedComputerId = normalizeComputerId(requested);
  const computerId =
    fixedComputer && isRemoteComputerId(requestedComputerId)
      ? requestedComputerId
      : resolveEffectiveRunOnTarget({
          requested: requestedComputerId,
          local: computers.localView,
          computers: computers.computerViews,
          loadBalancingEnabled: computers.loadBalancingEnabled,
          allowAuto: !fixedComputer,
        });
  const projectSourceComputerId = sessionProjectComputer({
    computerId,
    lastConcreteComputerId,
    hasLocalProject,
    computers,
  });
  const onComputerChange = useCallback(
    (next: RunOnTarget) => {
      if (next !== "auto") setLastConcreteComputerId(normalizeComputerId(next));
      store.trigger.computerSelected({ computerId: next });
    },
    [store]
  );
  return {
    computerId,
    computers,
    isAuto: isAutoComputerId(computerId),
    localExecutionBlocked: computerId === LOCAL_COMPUTER_ID && !computers.localView.localRunAgents,
    onComputerChange,
    projectSourceComputerId,
    remoteState: resolveRemoteCreateAvailability(computerId, computers.computers),
  };
}

/**
 * Where a draft asks to run. Worktrees and folders of this computer do not exist on another one, so
 * they count only while this computer owns the project.
 */
function draftPlacementInput(
  draft: SessionCreateDialogDraft,
  workspace: string,
  projectComputerId: ComputerId,
  profile: string
): ComputerPlacementInput {
  const input = { workspace, projectComputerId, profile, agentName: draft.agentName };
  if (isRemoteComputerId(projectComputerId)) return input;
  const { environment } = draft;
  return {
    ...input,
    folderId: draft.folderId,
    ...(environment.kind === "worktree" ? { worktree: environment.worktreeId } : {}),
    ...(environment.kind === "new" ? { newWorktree: { name: environment.name } } : {}),
  };
}

/** Previews Auto for the draft. The create sends `input`, so both ask the daemon the same. */
export function useSessionCreatePlacement({
  isAuto,
  open,
  computers,
  projectComputerId,
  destination,
  draft,
  profile,
}: {
  isAuto: boolean;
  open: boolean;
  computers: ComputerCatalog;
  projectComputerId: ComputerId;
  destination: SessionDestination;
  draft: SessionCreateDialogDraft;
  profile: string;
}) {
  const locale = useLocale();
  // A project of another computer names no profile. The create then uses the acting profile.
  const { destination: actingProfile } = useProfileReadScope();

  const input = draftPlacementInput(
    draft,
    destination.scope === "project" ? (destination.runtimeWorkspaceId ?? "") : "",
    projectComputerId,
    profile.trim() || actingProfile
  );
  const placement = useComputerPlacement({
    ...input,
    enabled: open && isAuto && computers.loadBalancingEnabled,
  });
  const candidates = placement.placement
    ? placementCandidateViews(placement.placement, locale)
    : placementExclusionViews(placement.reasons, computers.computers, locale);
  const projects = useCandidateProjects(
    candidates,
    computers.computers,
    isRemoteComputerId(projectComputerId) ? null : input.workspace || null
  );
  return {
    input,
    autoResolution: placement.resolution,
    autoLoading: placement.isLoading,
    autoCandidates: projects.candidates,
    onAddProject: projects.onAddProject,
    autoNoEligible: placement.noEligible,
    autoError: placement.error,
    submitBlocked: isAuto && !placement.resolution && !placement.error,
  };
}

export function useSessionCreateComputerActions(
  store: SessionCreateStore,
  onOpenChange: (open: boolean) => void
) {
  const locale = useLocale();

  const navigate = useNavigate();
  const queryClient = useContext(QueryClientContext);
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const [reconnectingComputerIds, setReconnectingComputerIds] = useState<string[]>([]);

  const handleReconnectComputer = useCallback(
    (targetId: string) => {
      setReconnectingComputerIds(prev => (prev.includes(targetId) ? prev : [...prev, targetId]));
      void patchComputer(targetId, { enabled: true })
        .then(() => {
          void queryClient?.invalidateQueries({ queryKey: computerRegistryKeys.all });
        })
        .catch(err => {
          toast.error(
            err instanceof Error
              ? err.message
              : m.session_actions_failed_to_reconnect_computer({}, { locale })
          );
        })
        .finally(() => {
          setReconnectingComputerIds(prev => prev.filter(item => item !== targetId));
        });
    },
    [queryClient, locale]
  );

  const handleOpenChange = useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen && upgradeSheet?.open) return;
      onOpenChange(nextOpen);
    },
    [onOpenChange, upgradeSheet?.open]
  );

  const handleUpgradeComputer = useCallback(() => {
    if (upgradeSheet) {
      upgradeSheet.openUpgradeSheet();
      return;
    }
    store.trigger.dialogOpenChanged({ open: false });
    void navigate({ to: "/settings/account" });
  }, [navigate, store, upgradeSheet]);

  const handleAddComputer = useCallback(() => {
    store.trigger.dialogOpenChanged({ open: false });
    void navigate({ to: "/settings/computers" });
  }, [navigate, store]);

  return {
    reconnectingComputerIds,
    onReconnectComputer: handleReconnectComputer,
    onUpgradeComputer: handleUpgradeComputer,
    onAddComputer: handleAddComputer,
    onOpenChange: handleOpenChange,
  };
}
